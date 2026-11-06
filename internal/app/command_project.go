package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Denxuan/sdk/internal/model"
	"github.com/Denxuan/sdk/internal/store"
)

const projectVersionFile = ".sdk-version"

func project(ctx context.Context, stateStore *store.Store, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: sdk project <init|set|unset|env|remove|list|install|status>")
	}
	switch args[0] {
	case "init":
		if len(args) != 1 {
			return errors.New("usage: sdk project init")
		}
		return initializeProject(stateStore, out)
	case "set":
		if len(args) != 3 {
			return errors.New("usage: sdk project set <tool> <version>")
		}
		return setProjectVersion(stateStore, args[1], args[2], out)
	case "install":
		if len(args) != 1 {
			return errors.New("usage: sdk project install")
		}
		return installProject(ctx, stateStore, out)
	case "env":
		return projectEnvironment(args[1:], out)
	case "unset":
		if len(args) != 2 {
			return errors.New("usage: sdk project unset <tool>")
		}
		return unsetProjectVersion(args[1], out)
	case "remove":
		if len(args) != 1 {
			return errors.New("usage: sdk project remove")
		}
		return removeProjectFile(out)
	case "list":
		if len(args) != 1 {
			return errors.New("usage: sdk project list")
		}
		return listProjectVersions(out)
	case "status":
		if len(args) != 1 {
			return errors.New("usage: sdk project status")
		}
		return projectStatus(stateStore, out)
	default:
		return fmt.Errorf("unknown project command %q (use init, set, unset, env, remove, list, install, or status)", args[0])
	}
}

func removeProjectFile(out io.Writer) error {
	path, found, err := findProjectFile()
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("no %s found in this directory or its parents", projectVersionFile)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove project file %s: %w", path, err)
	}
	_, _ = fmt.Fprintf(out, "removed %s\n", path)
	return nil
}

func unsetProjectVersion(toolName string, out io.Writer) error {
	tool, err := parseTool(toolName)
	if err != nil {
		return err
	}
	directory, err := currentWorkingDirectory()
	if err != nil {
		return err
	}
	path := filepath.Join(directory, projectVersionFile)
	config, err := readProjectConfig(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("no %s in current directory", projectVersionFile)
		}
		return err
	}
	if _, found := config.versions[tool]; !found {
		return fmt.Errorf("%s is not set in %s", tool, path)
	}
	delete(config.versions, tool)
	if err := writeProjectConfig(path, config); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "unset %s in %s\n", tool, path)
	return nil
}

func projectEnvironment(args []string, out io.Writer) error {
	if len(args) == 0 || len(args) == 1 && args[0] == "list" {
		_, values, found, err := findProjectEnvironment()
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("no %s found in this directory or its parents", projectVersionFile)
		}
		for _, name := range sortedEnvironmentNames(values) {
			_, _ = fmt.Fprintf(out, "%s=%s\n", name, values[name])
		}
		return nil
	}
	if len(args) == 3 && args[0] == "set" {
		name, value := args[1], args[2]
		if !validProjectEnvironmentName(name) || strings.ContainsAny(value, "\r\n\x00") {
			return errors.New("usage: sdk project env set <name> <single-line-value>")
		}
		directory, err := currentWorkingDirectory()
		if err != nil {
			return err
		}
		path := filepath.Join(directory, projectVersionFile)
		config, err := readProjectConfig(path)
		if errors.Is(err, os.ErrNotExist) {
			config = projectConfig{versions: make(map[model.Tool]string), environment: make(map[string]string)}
		} else if err != nil {
			return err
		}
		config.environment[name] = value
		if err := writeProjectConfig(path, config); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "set project environment %s in %s\n", name, path)
		return nil
	}
	if len(args) == 2 && args[0] == "unset" {
		name := args[1]
		if !validProjectEnvironmentName(name) {
			return errors.New("usage: sdk project env unset <name>")
		}
		directory, err := currentWorkingDirectory()
		if err != nil {
			return err
		}
		path := filepath.Join(directory, projectVersionFile)
		config, err := readProjectConfig(path)
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("no %s in current directory", projectVersionFile)
		}
		if err != nil {
			return err
		}
		if _, found := config.environment[name]; !found {
			return fmt.Errorf("%s is not set in %s", name, path)
		}
		delete(config.environment, name)
		if err := writeProjectConfig(path, config); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "unset project environment %s in %s\n", name, path)
		return nil
	}
	return errors.New("usage: sdk project env [list|set <name> <value>|unset <name>]")
}

func installProject(ctx context.Context, stateStore *store.Store, out io.Writer) error {
	path, versions, found, err := findProjectVersions()
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("no %s found in this directory or its parents", projectVersionFile)
	}
	if len(versions) == 0 {
		return fmt.Errorf("no tool versions are set in %s", path)
	}
	state, err := stateStore.Load()
	if err != nil {
		return err
	}
	for _, tool := range model.Tools() {
		version, found := versions[tool]
		if !found {
			continue
		}
		version = normalizeToolVersion(tool, version)
		if hasVersion(state.Installed[tool], version) {
			_, _ = fmt.Fprintf(out, "%s %s is already installed\n", tool, version)
			continue
		}
		if err := install(ctx, stateStore, []string{string(tool), version}, out, false); err != nil {
			return fmt.Errorf("install project %s %s: %w", tool, version, err)
		}
	}
	return nil
}

func initializeProject(stateStore *store.Store, out io.Writer) error {
	directory, err := currentWorkingDirectory()
	if err != nil {
		return err
	}
	path := filepath.Join(directory, projectVersionFile)
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("project file already exists: %s", path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect project file: %w", err)
	}
	state, err := stateStore.Load()
	if err != nil {
		return err
	}
	config := projectConfig{versions: make(map[model.Tool]string), environment: make(map[string]string)}
	for _, tool := range model.Tools() {
		if version := state.Defaults[tool]; version != "" {
			config.versions[tool] = version
		}
	}
	if len(config.versions) == 0 {
		return errors.New("no default versions are set; use sdk default before sdk project init")
	}
	if err := writeProjectConfig(path, config); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "created %s\n", path)
	return nil
}

func setProjectVersion(stateStore *store.Store, toolName, version string, out io.Writer) error {
	tool, err := parseTool(toolName)
	if err != nil {
		return err
	}
	state, err := stateStore.Load()
	if err != nil {
		return err
	}
	if !hasVersion(state.Installed[tool], version) {
		version = normalizeToolVersion(tool, version)
	}
	if !hasVersion(state.Installed[tool], version) {
		return fmt.Errorf("%s %s is not installed", tool, version)
	}
	directory, err := currentWorkingDirectory()
	if err != nil {
		return err
	}
	path := filepath.Join(directory, projectVersionFile)
	config, err := readProjectConfig(path)
	if errors.Is(err, os.ErrNotExist) {
		config = projectConfig{versions: make(map[model.Tool]string), environment: make(map[string]string)}
	} else if err != nil {
		return err
	}
	config.versions[tool] = version
	if err := writeProjectConfig(path, config); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "set %s %s in %s\n", tool, version, path)
	return nil
}

func listProjectVersions(out io.Writer) error {
	path, found, err := findProjectFile()
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("no %s found in this directory or its parents", projectVersionFile)
	}
	config, err := readProjectConfig(path)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(out, path)
	for _, tool := range model.Tools() {
		if version := config.versions[tool]; version != "" {
			_, _ = fmt.Fprintf(out, "%s=%s\n", tool, version)
		}
	}
	for _, name := range sortedEnvironmentNames(config.environment) {
		_, _ = fmt.Fprintf(out, "env.%s=%s\n", name, config.environment[name])
	}
	return nil
}

func projectStatus(stateStore *store.Store, out io.Writer) error {
	path, versions, found, err := findProjectVersions()
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("no %s found in this directory or its parents", projectVersionFile)
	}
	_, _ = fmt.Fprintf(out, "Project file: %s\n", path)
	if len(versions) == 0 {
		_, _ = fmt.Fprintln(out, "No tool versions are pinned.")
		return nil
	}
	state, err := stateStore.Load()
	if err != nil {
		return err
	}
	issues := 0
	for _, tool := range model.Tools() {
		version, pinned := versions[tool]
		if !pinned {
			continue
		}
		version = normalizeToolVersion(tool, version)
		installation, installed := findInstallation(state.Installed[tool], version)
		if !installed {
			_, _ = fmt.Fprintf(out, "[MISSING] %s %s: run sdk project install\n", tool, version)
			issues++
			continue
		}
		if err := validateInstallation(tool, installation.Path); err != nil {
			_, _ = fmt.Fprintf(out, "[BROKEN] %s %s: %v\n", tool, version, err)
			issues++
			continue
		}
		_, _ = fmt.Fprintf(out, "[OK] %s %s: %s\n", tool, version, installation.Path)
	}
	if issues > 0 {
		return fmt.Errorf("project status found %d issue(s)", issues)
	}
	return nil
}

func findProjectVersions() (string, map[model.Tool]string, bool, error) {
	path, found, err := findProjectFile()
	if err != nil || !found {
		return "", nil, false, err
	}
	versions, err := readProjectVersions(path)
	if err != nil {
		return "", nil, false, err
	}
	return path, versions, true, nil
}

func findProjectFile() (string, bool, error) {
	directory, err := currentWorkingDirectory()
	if err != nil {
		return "", false, err
	}
	for {
		path := filepath.Join(directory, projectVersionFile)
		if _, err := os.Stat(path); err == nil {
			return path, true, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", false, err
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", false, nil
		}
		directory = parent
	}
}

type projectConfig struct {
	versions    map[model.Tool]string
	environment map[string]string
}

func readProjectConfig(path string) (projectConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return projectConfig{}, err
	}
	config := projectConfig{versions: make(map[model.Tool]string), environment: make(map[string]string)}
	for lineNumber, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		parts := strings.SplitN(trimmed, "=", 2)
		if len(parts) != 2 {
			return projectConfig{}, fmt.Errorf("parse %s line %d: expected tool=version or env.NAME=value", path, lineNumber+1)
		}
		key := strings.TrimSpace(parts[0])
		if strings.HasPrefix(key, "env.") {
			name := strings.TrimPrefix(key, "env.")
			if !validProjectEnvironmentName(name) {
				return projectConfig{}, fmt.Errorf("parse %s line %d: invalid environment variable name %q", path, lineNumber+1, name)
			}
			if _, duplicate := config.environment[name]; duplicate {
				return projectConfig{}, fmt.Errorf("parse %s line %d: duplicate environment variable %s", path, lineNumber+1, name)
			}
			valueIndex := strings.Index(line, "=")
			value := line[valueIndex+1:]
			if strings.ContainsAny(value, "\r\n\x00") {
				return projectConfig{}, fmt.Errorf("parse %s line %d: environment values must be single-line text", path, lineNumber+1)
			}
			config.environment[name] = value
			continue
		}
		if strings.TrimSpace(parts[1]) == "" {
			return projectConfig{}, fmt.Errorf("parse %s line %d: expected tool=version", path, lineNumber+1)
		}
		tool, err := parseTool(key)
		if err != nil {
			return projectConfig{}, fmt.Errorf("parse %s line %d: %w", path, lineNumber+1, err)
		}
		if _, duplicate := config.versions[tool]; duplicate {
			return projectConfig{}, fmt.Errorf("parse %s line %d: duplicate %s", path, lineNumber+1, tool)
		}
		config.versions[tool] = strings.TrimSpace(parts[1])
	}
	return config, nil
}

func readProjectVersions(path string) (map[model.Tool]string, error) {
	config, err := readProjectConfig(path)
	return config.versions, err
}

func writeProjectConfig(path string, config projectConfig) error {
	tools := make([]string, 0, len(config.versions))
	for tool := range config.versions {
		tools = append(tools, string(tool))
	}
	sort.Strings(tools)
	lines := make([]string, 0, len(tools))
	for _, name := range tools {
		lines = append(lines, fmt.Sprintf("%s=%s", name, config.versions[model.Tool(name)]))
	}
	for _, name := range sortedEnvironmentNames(config.environment) {
		lines = append(lines, fmt.Sprintf("env.%s=%s", name, config.environment[name]))
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0644); err != nil {
		return fmt.Errorf("write project file: %w", err)
	}
	return nil
}

func sortedEnvironmentNames(values map[string]string) []string {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func validProjectEnvironmentName(name string) bool {
	if name == "" || strings.EqualFold(name, "SDK_HOME") || strings.EqualFold(name, "SDK_PROJECT_ENV_VARS") {
		return false
	}
	for index, char := range name {
		if char == '_' || char >= 'A' && char <= 'Z' || char >= 'a' && char <= 'z' || index > 0 && char >= '0' && char <= '9' {
			continue
		}
		return false
	}
	return true
}

func findProjectEnvironment() (string, map[string]string, bool, error) {
	path, found, err := findProjectFile()
	if err != nil || !found {
		return path, nil, found, err
	}
	config, err := readProjectConfig(path)
	return path, config.environment, true, err
}
