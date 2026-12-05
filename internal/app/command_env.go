package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Denxuan/sdk/internal/model"
	"github.com/Denxuan/sdk/internal/rustup"
	"github.com/Denxuan/sdk/internal/store"
)

func printEnvironment(stateStore *store.Store, args []string, out io.Writer) error {
	syntax, useProject, err := parseEnvArgs(args)
	if err != nil {
		return err
	}
	state, err := stateStore.Load()
	if err != nil {
		return err
	}
	targets, warnings, err := environmentTargets(stateStore, state, useProject)
	if err != nil {
		return err
	}
	for _, warning := range warnings {
		_, _ = fmt.Fprintf(os.Stderr, "warning: %s\n", warning)
	}
	projectEnvironment := make(map[string]string)
	if useProject {
		_, projectEnvironment, _, err = findProjectEnvironment()
		if err != nil {
			return err
		}
	}
	previousProjectVariables := strings.Split(os.Getenv("SDK_PROJECT_ENV_VARS"), ",")
	for _, name := range previousProjectVariables {
		if validProjectEnvironmentName(name) {
			if _, stillSet := projectEnvironment[name]; !stillSet {
				writeUnset(out, name, syntax)
			}
		}
	}
	pathEntries := make([]string, 0, len(model.Tools()))
	activeTools := make(map[model.Tool]bool, len(targets))
	for _, tool := range model.Tools() {
		target, found := targets[tool]
		if !found {
			continue
		}
		activeTools[tool] = true
		for _, variable := range environmentVariables(tool, target.Path) {
			writeEnvironmentVariable(out, variable, syntax)
		}
		if tool == model.Rust {
			pathEntries = append(pathEntries, rustup.CargoBin())
			continue
		}
		pathEntries = append(pathEntries, installationBinPath(tool, target.Path))
		if tool == model.Go {
			pathEntries = append(pathEntries, goToolPaths()...)
		}
	}
	for _, tool := range model.Tools() {
		if activeTools[tool] {
			continue
		}
		for _, variable := range environmentVariables(tool, "") {
			writeUnset(out, variable.name, syntax)
		}
	}
	if len(pathEntries) > 0 {
		writePath(out, pathEntries, syntax)
	}
	for _, name := range sortedEnvironmentNames(projectEnvironment) {
		writeProjectEnvironmentVariable(out, name, projectEnvironment[name], syntax)
	}
	if useProject || os.Getenv("SDK_PROJECT_ENV_VARS") != "" {
		writeEnvironmentVariable(out, environmentVariable{name: "SDK_PROJECT_ENV_VARS", value: strings.Join(sortedEnvironmentNames(projectEnvironment), ",")}, syntax)
	}
	return nil
}

func writeUnset(out io.Writer, name string, syntax envSyntax) {
	switch syntax {
	case envPowerShell:
		_, _ = fmt.Fprintf(out, "Remove-Item Env:%s -ErrorAction SilentlyContinue\n", name)
	case envFish:
		_, _ = fmt.Fprintf(out, "set -e %s\n", name)
	default:
		_, _ = fmt.Fprintf(out, "unset %s\n", name)
	}
}

func writePath(out io.Writer, entries []string, syntax envSyntax) {
	switch syntax {
	case envPowerShell:
		quoted := make([]string, len(entries))
		for index, path := range entries {
			quoted[index] = powershellQuote(path)
		}
		_, _ = fmt.Fprintf(out, "$env:Path = ((@(%s) + @($env:Path -split ';' | Where-Object { $_ })) | Select-Object -Unique) -join ';'\n", strings.Join(quoted, ", "))
	case envFish:
		quoted := make([]string, len(entries))
		for index, path := range entries {
			quoted[index] = fishQuote(path)
		}
		_, _ = fmt.Fprintf(out, "set -gx PATH %s $PATH\n", strings.Join(quoted, " "))
	default:
		_, _ = fmt.Fprintf(out, "export PATH=%q:$PATH\n", strings.Join(entries, ":"))
	}
}

func writeEnvironmentVariable(out io.Writer, variable environmentVariable, syntax envSyntax) {
	switch syntax {
	case envPowerShell:
		_, _ = fmt.Fprintf(out, "$env:%s = %s\n", variable.name, powershellQuote(variable.value))
	case envFish:
		_, _ = fmt.Fprintf(out, "set -gx %s %s\n", variable.name, fishQuote(variable.value))
	default:
		_, _ = fmt.Fprintf(out, "export %s=%q\n", variable.name, variable.value)
	}
}

func writeProjectEnvironmentVariable(out io.Writer, name, value string, syntax envSyntax) {
	if syntax == envPOSIX {
		_, _ = fmt.Fprintf(out, "export %s='%s'\n", name, strings.ReplaceAll(value, "'", "'\\''"))
		return
	}
	writeEnvironmentVariable(out, environmentVariable{name: name, value: value}, syntax)
}

func fishQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func powershellQuote(value string) string { return "'" + strings.ReplaceAll(value, "'", "''") + "'" }

func goToolPaths() []string {
	if gobin := os.Getenv("GOBIN"); gobin != "" {
		return []string{gobin}
	}
	gopath := os.Getenv("GOPATH")
	if gopath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		gopath = filepath.Join(home, "go")
	}
	paths := filepath.SplitList(gopath)
	for index := range paths {
		paths[index] = filepath.Join(paths[index], "bin")
	}
	return paths
}

type environmentTarget struct {
	Version string
	Path    string
}

func environmentTargets(stateStore *store.Store, state model.State, useProject bool) (map[model.Tool]environmentTarget, []string, error) {
	targets := make(map[model.Tool]environmentTarget, len(model.Tools()))
	for _, tool := range model.Tools() {
		version := state.Defaults[tool]
		if version == "" {
			continue
		}
		path := stateStore.CurrentPath(tool)
		if runtime.GOOS == "windows" {
			installation, found := findInstallation(state.Installed[tool], version)
			if !found {
				return nil, nil, fmt.Errorf("default %s version %s is not installed", tool, version)
			}
			path = installation.Path
		}
		targets[tool] = environmentTarget{Version: version, Path: path}
	}
	if !useProject {
		return targets, nil, nil
	}
	resolved, err := loadResolved()
	if err != nil {
		return nil, nil, err
	}
	if !resolved.Found {
		return targets, nil, nil
	}
	var warnings []string
	for _, tool := range model.Tools() {
		version, pinned := resolved.Config.Versions[tool]
		if !pinned {
			continue
		}
		normalized := normalizeToolVersion(tool, version)
		installation, installed := findInstallation(state.Installed[tool], normalized)
		if !installed {
			installation, installed = findInstallation(state.Installed[tool], version)
		}
		if !installed {
			warnings = append(warnings, fmt.Sprintf("%s %s is pinned but not installed; run sdk project install", tool, version))
			continue
		}
		targets[tool] = environmentTarget{Version: installation.Version, Path: installation.Path}
	}
	return targets, warnings, nil
}

type envSyntax int

const (
	envPOSIX envSyntax = iota
	envPowerShell
	envFish
)

func parseEnvArgs(args []string) (envSyntax, bool, error) {
	var syntax envSyntax
	var project bool
	for _, arg := range args {
		switch arg {
		case "--project":
			project = true
		case "--powershell":
			if syntax == envFish {
				return 0, false, errors.New("usage: sdk env [--project] [--powershell|--fish]")
			}
			syntax = envPowerShell
		case "--fish":
			if syntax == envPowerShell {
				return 0, false, errors.New("usage: sdk env [--project] [--powershell|--fish]")
			}
			syntax = envFish
		default:
			return 0, false, errors.New("usage: sdk env [--project] [--powershell|--fish]")
		}
	}
	if syntax == envPOSIX && runtime.GOOS == "windows" {
		syntax = envPowerShell
	}
	return syntax, project, nil
}

func currentWorkingDirectory() (string, error) {
	directory, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("find current directory: %w", err)
	}
	return directory, nil
}

type environmentVariable struct {
	name  string
	value string
}

func environmentVariables(tool model.Tool, currentPath string) []environmentVariable {
	switch tool {
	case model.Java:
		return []environmentVariable{{name: "JAVA_HOME", value: currentPath}}
	case model.Maven:
		return []environmentVariable{{name: "MAVEN_HOME", value: currentPath}, {name: "M2_HOME", value: currentPath}}
	case model.MVND:
		return []environmentVariable{{name: "MVND_HOME", value: currentPath}}
	case model.Gradle:
		return []environmentVariable{{name: "GRADLE_HOME", value: currentPath}}
	case model.Go:
		return []environmentVariable{{name: "GOROOT", value: currentPath}}
	case model.NodeJS:
		return []environmentVariable{{name: "NODE_HOME", value: currentPath}}
	default:
		return nil
	}
}
