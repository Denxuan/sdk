package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Denxuan/sdk/internal/model"
	"github.com/Denxuan/sdk/internal/rustup"
	"github.com/Denxuan/sdk/internal/store"
)

// ExitError carries a child process status so the CLI can exit with the same code.
type ExitError struct{ Code int }

func (e *ExitError) Error() string { return fmt.Sprintf("exit status %d", e.Code) }

func execCommand(ctx context.Context, stateStore *store.Store, args []string, out io.Writer) error {
	global, command, err := parseExecArgs(args)
	if err != nil {
		return err
	}
	environment, err := processEnvironment(stateStore, !global)
	if err != nil {
		return err
	}
	for _, warning := range environment.warnings {
		_, _ = fmt.Fprintf(os.Stderr, "warning: %s\n", warning)
	}
	name, err := lookupExecutable(command[0], environment.path)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, name, command[1:]...)
	cmd.Env = environment.values
	cmd.Stdin = os.Stdin
	cmd.Stdout = out
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return &ExitError{Code: exitErr.ExitCode()}
		}
		return err
	}
	return nil
}

func parseExecArgs(args []string) (bool, []string, error) {
	global := false
	var command []string
	for index := 0; index < len(args); index++ {
		switch args[index] {
		case "--global":
			if len(command) > 0 {
				return false, nil, errors.New("usage: sdk exec [--global] -- <command> [args...]")
			}
			global = true
		case "--":
			command = append(command, args[index+1:]...)
			index = len(args)
		default:
			if strings.HasPrefix(args[index], "-") && len(command) == 0 {
				return false, nil, errors.New("usage: sdk exec [--global] -- <command> [args...]")
			}
			command = append(command, args[index:]...)
			index = len(args)
		}
	}
	if len(command) == 0 {
		return false, nil, errors.New("usage: sdk exec [--global] -- <command> [args...]")
	}
	return global, command, nil
}

type processEnv struct {
	values   []string
	path     string
	warnings []string
}

func processEnvironment(stateStore *store.Store, useProject bool) (processEnv, error) {
	state, err := stateStore.Load()
	if err != nil {
		return processEnv{}, err
	}
	targets, warnings, err := environmentTargets(stateStore, state, useProject)
	if err != nil {
		return processEnv{}, err
	}
	projectEnvironment := map[string]string{}
	if useProject {
		_, projectEnvironment, _, err = findProjectEnvironment()
		if err != nil {
			return processEnv{}, err
		}
	}
	values := map[string]string{}
	order := make([]string, 0)
	for _, entry := range os.Environ() {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if _, exists := values[key]; exists {
			continue
		}
		values[key] = value
		order = append(order, key)
	}
	unset := map[string]bool{}
	if useProject || os.Getenv("SDK_PROJECT_ENV_VARS") != "" {
		for _, name := range strings.Split(os.Getenv("SDK_PROJECT_ENV_VARS"), ",") {
			if validProjectEnvironmentName(name) {
				if _, stillSet := projectEnvironment[name]; !stillSet {
					unset[name] = true
				}
			}
		}
	}
	active := map[model.Tool]bool{}
	pathEntries := make([]string, 0)
	for _, tool := range model.Tools() {
		target, found := targets[tool]
		if !found {
			continue
		}
		active[tool] = true
		for _, variable := range environmentVariables(tool, target.Path) {
			setEnv(values, &order, variable.name, variable.value)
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
		if active[tool] {
			continue
		}
		for _, variable := range environmentVariables(tool, "") {
			unset[variable.name] = true
		}
	}
	for name, value := range projectEnvironment {
		setEnv(values, &order, name, value)
	}
	if useProject || os.Getenv("SDK_PROJECT_ENV_VARS") != "" {
		setEnv(values, &order, "SDK_PROJECT_ENV_VARS", strings.Join(sortedEnvironmentNames(projectEnvironment), ","))
	}
	pathKey := "PATH"
	for _, key := range order {
		if strings.EqualFold(key, "PATH") {
			pathKey = key
			break
		}
	}
	currentPath := values[pathKey]
	if len(pathEntries) > 0 {
		setEnv(values, &order, pathKey, joinPath(pathEntries, currentPath))
	}
	result := make([]string, 0, len(order))
	seen := map[string]bool{}
	for _, key := range order {
		if seen[key] || unset[key] {
			continue
		}
		value, ok := values[key]
		if !ok {
			continue
		}
		seen[key] = true
		result = append(result, key+"="+value)
	}
	return processEnv{values: result, path: values[pathKey], warnings: warnings}, nil
}

func setEnv(values map[string]string, order *[]string, key, value string) {
	if _, exists := values[key]; !exists {
		*order = append(*order, key)
	}
	values[key] = value
}

func joinPath(prefix []string, current string) string {
	separator := string(os.PathListSeparator)
	seen := map[string]bool{}
	parts := make([]string, 0, len(prefix)+4)
	for _, entry := range append(prefix, filepath.SplitList(current)...) {
		if entry == "" || seen[entry] {
			continue
		}
		seen[entry] = true
		parts = append(parts, entry)
	}
	return strings.Join(parts, separator)
}

func lookupExecutable(name, pathValue string) (string, error) {
	if strings.ContainsRune(name, '/') || runtime.GOOS == "windows" && strings.ContainsRune(name, '\\') {
		return name, nil
	}
	extensions := []string{""}
	if runtime.GOOS == "windows" {
		extensions = []string{".exe", ".cmd", ".bat", ""}
		if pathext := os.Getenv("PATHEXT"); pathext != "" {
			extensions = append(strings.Split(strings.ToLower(pathext), ";"), "")
		}
	}
	for _, dir := range filepath.SplitList(pathValue) {
		for _, extension := range extensions {
			candidate := filepath.Join(dir, name)
			if extension != "" && !strings.HasSuffix(strings.ToLower(candidate), extension) {
				candidate += extension
			}
			info, err := os.Stat(candidate)
			if err != nil || info.IsDir() {
				continue
			}
			if runtime.GOOS == "windows" || info.Mode()&0111 != 0 {
				return candidate, nil
			}
		}
	}
	return "", fmt.Errorf("executable %q not found", name)
}
