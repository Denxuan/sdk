package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Denxuan/sdk/internal/catalog"
	"github.com/Denxuan/sdk/internal/model"
	"github.com/Denxuan/sdk/internal/project"
	"github.com/Denxuan/sdk/internal/service"
	"github.com/Denxuan/sdk/internal/store"
)

const projectVersionFile = project.FileName

func projectCommand(ctx context.Context, stateStore *store.Store, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: sdk project <init|set|unset|env|remove|list|install|status|import|lock|local>")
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
		return setProjectVersion(stateStore, project.FileName, args[1], args[2], out)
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
		return unsetProjectVersion(project.FileName, args[1], out)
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
		asJSON, err := parseStatusArgs(args[1:])
		if err != nil {
			return err
		}
		return projectStatus(stateStore, asJSON, out)
	case "import":
		replace := false
		if len(args) == 2 && args[1] == "--replace" {
			replace = true
		} else if len(args) != 1 {
			return errors.New("usage: sdk project import [--replace]")
		}
		return importProject(replace, out)
	case "lock":
		if len(args) != 1 {
			return errors.New("usage: sdk project lock")
		}
		return lockProject(ctx, stateStore, out)
	case "local":
		return projectLocal(stateStore, args[1:], out)
	default:
		return fmt.Errorf("unknown project command %q (use init, set, unset, env, remove, list, install, status, import, lock, or local)", args[0])
	}
}

func parseStatusArgs(args []string) (bool, error) {
	asJSON := false
	for _, arg := range args {
		if arg == "--json" && !asJSON {
			asJSON = true
			continue
		}
		return false, errors.New("usage: sdk project status [--json]")
	}
	return asJSON, nil
}

func projectLocal(stateStore *store.Store, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: sdk project local <set|unset|remove>")
	}
	switch args[0] {
	case "set":
		if len(args) != 3 {
			return errors.New("usage: sdk project local set <tool> <version>")
		}
		if err := setProjectVersion(stateStore, project.LocalFileName, args[1], args[2], out); err != nil {
			return err
		}
		return ignoreLocalProjectFile(out)
	case "unset":
		if len(args) != 2 {
			return errors.New("usage: sdk project local unset <tool>")
		}
		return unsetProjectVersion(project.LocalFileName, args[1], out)
	case "remove":
		if len(args) != 1 {
			return errors.New("usage: sdk project local remove")
		}
		directory, err := currentWorkingDirectory()
		if err != nil {
			return err
		}
		path := filepath.Join(directory, project.LocalFileName)
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("remove project file %s: %w", path, err)
		}
		_, _ = fmt.Fprintf(out, "removed %s\n", path)
		return nil
	default:
		return errors.New("usage: sdk project local <set|unset|remove>")
	}
}

func ignoreLocalProjectFile(out io.Writer) error {
	directory, err := currentWorkingDirectory()
	if err != nil {
		return err
	}
	path := filepath.Join(directory, ".gitignore")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == project.LocalFileName {
			return nil
		}
	}
	updated := strings.TrimRight(string(data), "\n")
	if updated != "" {
		updated += "\n"
	}
	updated += project.LocalFileName + "\n"
	if err := os.WriteFile(path, []byte(updated), 0644); err != nil {
		return fmt.Errorf("update .gitignore: %w", err)
	}
	_, _ = fmt.Fprintf(out, "added %s to %s\n", project.LocalFileName, path)
	return nil
}

func removeProjectFile(out io.Writer) error {
	resolved, err := loadResolved()
	if err != nil {
		return err
	}
	path := resolved.Primary()
	if !resolved.Found || filepath.Base(path) != project.FileName {
		return fmt.Errorf("no %s found in this directory or its parents", projectVersionFile)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove project file %s: %w", path, err)
	}
	_, _ = fmt.Fprintf(out, "removed %s\n", path)
	return nil
}

func unsetProjectVersion(fileName, toolName string, out io.Writer) error {
	tool, err := parseTool(toolName)
	if err != nil {
		return err
	}
	directory, err := currentWorkingDirectory()
	if err != nil {
		return err
	}
	path := filepath.Join(directory, fileName)
	config, err := project.Read(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("no %s in current directory", fileName)
		}
		return err
	}
	if _, found := config.Versions[tool]; !found {
		return fmt.Errorf("%s is not set in %s", tool, path)
	}
	delete(config.Versions, tool)
	delete(config.Checksums, tool)
	if err := project.Write(path, config); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "unset %s in %s\n", tool, path)
	return nil
}

func projectEnvironment(args []string, out io.Writer) error {
	if len(args) == 0 || len(args) == 1 && args[0] == "list" {
		resolved, err := loadResolved()
		if err != nil {
			return err
		}
		if !resolved.Found {
			return fmt.Errorf("no %s found in this directory or its parents", projectVersionFile)
		}
		for _, name := range sortedEnvironmentNames(resolved.Config.Environment) {
			_, _ = fmt.Fprintf(out, "%s=%s\n", name, resolved.Config.Environment[name])
		}
		return nil
	}
	if len(args) == 3 && args[0] == "set" {
		name, value := args[1], args[2]
		if !project.ValidEnvironmentName(name) || strings.ContainsAny(value, "\r\n\x00") {
			return errors.New("usage: sdk project env set <name> <single-line-value>")
		}
		return updateCurrentProject(out, func(config project.Config) project.Config {
			config.Environment[name] = value
			return config
		}, "set project environment "+name+" in %s\n")
	}
	if len(args) == 2 && args[0] == "unset" {
		name := args[1]
		if !project.ValidEnvironmentName(name) {
			return errors.New("usage: sdk project env unset <name>")
		}
		directory, err := currentWorkingDirectory()
		if err != nil {
			return err
		}
		path := filepath.Join(directory, project.FileName)
		config, err := project.Read(path)
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("no %s in current directory", projectVersionFile)
		}
		if err != nil {
			return err
		}
		if _, found := config.Environment[name]; !found {
			return fmt.Errorf("%s is not set in %s", name, path)
		}
		delete(config.Environment, name)
		if err := project.Write(path, config); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "unset project environment %s in %s\n", name, path)
		return nil
	}
	return errors.New("usage: sdk project env [list|set <name> <value>|unset <name>]")
}

func installProject(ctx context.Context, stateStore *store.Store, out io.Writer) error {
	resolved, err := loadResolved()
	if err != nil {
		return err
	}
	if !resolved.Found {
		return fmt.Errorf("no %s found in this directory or its parents", projectVersionFile)
	}
	if len(resolved.Config.Versions) == 0 {
		return fmt.Errorf("no tool versions are set in %s", resolved.Primary())
	}
	state, err := stateStore.Load()
	if err != nil {
		return err
	}
	ops := service.NewOps(stateStore.Home, out)
	for _, tool := range model.Tools() {
		version, found := resolved.Config.Versions[tool]
		if !found {
			continue
		}
		exact := version
		if catalog.PartialVersionQuery(tool, version) {
			exact, err = ops.ResolveVersion(ctx, tool, version, false)
			if err != nil {
				return err
			}
		} else {
			exact = catalog.NormalizeVersion(tool, version)
		}
		if hasVersion(state.Installed[tool], exact) {
			_, _ = fmt.Fprintf(out, "%s %s is already installed\n", tool, exact)
		} else if _, err := installWith(ctx, stateStore, installRequest{tool: tool, version: exact, checksum: resolved.Config.Checksums[tool], choice: defaultNo}, out, nil); err != nil {
			return fmt.Errorf("install project %s %s: %w", tool, exact, err)
		}
		if exact != version {
			if err := rewriteProjectVersion(resolved.Origins[tool], tool, exact); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(out, "updated %s to %s in %s\n", tool, exact, resolved.Origins[tool])
		}
		state, err = stateStore.Load()
		if err != nil {
			return err
		}
	}
	return nil
}

func rewriteProjectVersion(path string, tool model.Tool, version string) error {
	if path == "" {
		return nil
	}
	config, err := project.Read(path)
	if err != nil {
		return err
	}
	config.Versions[tool] = version
	delete(config.Checksums, tool)
	return project.Write(path, config)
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
	config := project.Empty()
	for _, tool := range model.Tools() {
		if version := state.Defaults[tool]; version != "" {
			config.Versions[tool] = version
		}
	}
	if len(config.Versions) == 0 {
		return errors.New("no default versions are set; use sdk default before sdk project init")
	}
	if err := project.Write(path, config); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "created %s\n", path)
	return nil
}

func setProjectVersion(stateStore *store.Store, fileName, toolName, version string, out io.Writer) error {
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
	path := filepath.Join(directory, fileName)
	config, err := project.Read(path)
	if errors.Is(err, os.ErrNotExist) {
		config = project.Empty()
	} else if err != nil {
		return err
	}
	config.Versions[tool] = version
	delete(config.Checksums, tool)
	if err := project.Write(path, config); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "set %s %s in %s\n", tool, version, path)
	return nil
}

func updateCurrentProject(out io.Writer, update func(project.Config) project.Config, format string) error {
	directory, err := currentWorkingDirectory()
	if err != nil {
		return err
	}
	path := filepath.Join(directory, project.FileName)
	config, err := project.Read(path)
	if errors.Is(err, os.ErrNotExist) {
		config = project.Empty()
	} else if err != nil {
		return err
	}
	if err := project.Write(path, update(config)); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, format, path)
	return nil
}

func listProjectVersions(out io.Writer) error {
	resolved, err := loadResolved()
	if err != nil {
		return err
	}
	if !resolved.Found {
		return fmt.Errorf("no %s found in this directory or its parents", projectVersionFile)
	}
	for _, file := range resolved.Files {
		_, _ = fmt.Fprintln(out, file)
	}
	for _, tool := range model.Tools() {
		if version := resolved.Config.Versions[tool]; version != "" {
			_, _ = fmt.Fprintf(out, "%s=%s\n", tool, version)
		}
	}
	for _, tool := range model.Tools() {
		if checksum := resolved.Config.Checksums[tool]; checksum != "" {
			_, _ = fmt.Fprintf(out, "checksum.%s=%s\n", tool, checksum)
		}
	}
	for _, name := range sortedEnvironmentNames(resolved.Config.Environment) {
		_, _ = fmt.Fprintf(out, "env.%s=%s\n", name, resolved.Config.Environment[name])
	}
	return nil
}

func projectStatus(stateStore *store.Store, asJSON bool, out io.Writer) error {
	resolved, err := loadResolved()
	if err != nil {
		return err
	}
	if !resolved.Found {
		return fmt.Errorf("no %s found in this directory or its parents", projectVersionFile)
	}
	state, err := stateStore.Load()
	if err != nil {
		return err
	}
	type toolStatus struct {
		Tool    model.Tool `json:"tool"`
		Version string     `json:"version"`
		Status  string     `json:"status"`
		Path    string     `json:"path,omitempty"`
		Detail  string     `json:"detail,omitempty"`
	}
	var tools []toolStatus
	issues := 0
	for _, tool := range model.Tools() {
		version, pinned := resolved.Config.Versions[tool]
		if !pinned {
			continue
		}
		version = normalizeToolVersion(tool, version)
		installation, installed := findInstallation(state.Installed[tool], version)
		item := toolStatus{Tool: tool, Version: version}
		if !installed {
			item.Status = "missing"
			item.Detail = "run sdk project install"
			issues++
		} else if err := validateInstallation(tool, installation.Path); err != nil {
			item.Status = "broken"
			item.Detail = err.Error()
			issues++
		} else {
			item.Status = "ok"
			item.Path = installation.Path
		}
		tools = append(tools, item)
	}
	if asJSON {
		payload := map[string]any{"files": resolved.Files, "ok": issues == 0, "tools": tools}
		if err := writeJSON(out, payload); err != nil {
			return err
		}
	} else {
		_, _ = fmt.Fprintf(out, "Project file: %s\n", resolved.Primary())
		if len(tools) == 0 {
			_, _ = fmt.Fprintln(out, "No tool versions are pinned.")
		}
		for _, item := range tools {
			switch item.Status {
			case "missing":
				_, _ = fmt.Fprintf(out, "[MISSING] %s %s: run sdk project install\n", item.Tool, item.Version)
			case "broken":
				_, _ = fmt.Fprintf(out, "[BROKEN] %s %s: %s\n", item.Tool, item.Version, item.Detail)
			default:
				_, _ = fmt.Fprintf(out, "[OK] %s %s: %s\n", item.Tool, item.Version, item.Path)
			}
		}
	}
	if issues > 0 {
		return fmt.Errorf("project status found %d issue(s)", issues)
	}
	return nil
}

func loadResolved() (project.Resolved, error) {
	directory, err := currentWorkingDirectory()
	if err != nil {
		return project.Resolved{}, err
	}
	return project.Resolve(directory)
}

func findProjectVersions() (string, map[model.Tool]string, bool, error) {
	resolved, err := loadResolved()
	if err != nil || !resolved.Found {
		return "", nil, false, err
	}
	return resolved.Primary(), resolved.Config.Versions, true, nil
}

func findProjectEnvironment() (string, map[string]string, bool, error) {
	resolved, err := loadResolved()
	if err != nil || !resolved.Found {
		return "", nil, false, err
	}
	return resolved.Primary(), resolved.Config.Environment, true, nil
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
	return project.ValidEnvironmentName(name)
}

func importProject(replace bool, out io.Writer) error {
	directory, err := currentWorkingDirectory()
	if err != nil {
		return err
	}
	imported := discoverProjectVersions(directory)
	if len(imported) == 0 {
		return errors.New("no .sdkmanrc, .java-version, .nvmrc, .node-version, go.mod toolchain, Gradle wrapper, or Maven wrapper found")
	}
	path := filepath.Join(directory, project.FileName)
	config, err := project.Read(path)
	if errors.Is(err, os.ErrNotExist) {
		config = project.Empty()
	} else if err != nil {
		return err
	}
	for _, tool := range model.Tools() {
		version, found := imported[tool]
		if !found {
			continue
		}
		if current, exists := config.Versions[tool]; exists && !replace {
			_, _ = fmt.Fprintf(out, "kept %s=%s (import has %s)\n", tool, current, version)
			continue
		}
		config.Versions[tool] = version
		delete(config.Checksums, tool)
		_, _ = fmt.Fprintf(out, "imported %s=%s\n", tool, version)
	}
	if err := project.Write(path, config); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "wrote %s\n", path)
	return nil
}

func discoverProjectVersions(directory string) map[model.Tool]string {
	found := map[model.Tool]string{}
	read := func(name string) (string, bool) {
		data, err := os.ReadFile(filepath.Join(directory, name))
		if err != nil {
			return "", false
		}
		return string(data), true
	}
	if text, ok := read(".sdkmanrc"); ok {
		for tool, version := range sdkmanVersions(text) {
			found[tool] = version
		}
	}
	if text, ok := read(".java-version"); ok {
		if version := firstVersionToken(text); version != "" {
			found[model.Java] = mapSDKMANJava(version)
		}
	}
	if text, ok := read(".nvmrc"); ok {
		if version := nodeVersionToken(firstVersionToken(text)); version != "" {
			found[model.NodeJS] = version
		}
	}
	if text, ok := read(".node-version"); ok {
		if version := nodeVersionToken(firstVersionToken(text)); version != "" {
			found[model.NodeJS] = version
		}
	}
	if text, ok := read("go.mod"); ok {
		if version := goToolchain(text); version != "" {
			found[model.Go] = version
		}
	}
	if text, ok := read(filepath.Join("gradle", "wrapper", "gradle-wrapper.properties")); ok {
		if version := firstMatch(text, regexp.MustCompile(`gradle-(\d+(?:\.\d+)+)-`)); version != "" {
			found[model.Gradle] = version
		}
	}
	if text, ok := read(filepath.Join(".mvn", "wrapper", "maven-wrapper.properties")); ok {
		if version := firstMatch(text, regexp.MustCompile(`apache-maven-(\d+(?:\.\d+)+)`)); version != "" {
			found[model.Maven] = version
		}
	}
	return found
}

func sdkmanVersions(text string) map[model.Tool]string {
	found := map[model.Tool]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		tool := model.Tool(strings.ToLower(strings.TrimSpace(key)))
		value = strings.TrimSpace(value)
		if tool == model.Java {
			value = mapSDKMANJava(value)
		}
		if tool.Valid() && value != "" {
			found[tool] = value
		}
	}
	return found
}

func mapSDKMANJava(version string) string {
	numeric, suffix, ok := strings.Cut(version, "-")
	if !ok {
		return version
	}
	mapped := map[string]string{
		"tem": "tem", "zulu": "zulu", "amzn": "corretto", "corretto": "corretto",
		"graal": "graal", "graalce": "graal", "librca": "liberica", "liberica": "liberica",
		"ms": "ms", "sem": "semeru", "semeru": "semeru",
	}[suffix]
	if mapped == "" {
		return version
	}
	return numeric + "-" + mapped
}

func firstVersionToken(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) > 0 {
			return fields[0]
		}
	}
	return ""
}

func nodeVersionToken(token string) string {
	token = strings.TrimPrefix(token, "v")
	if token == "lts" || token == "lts/*" || strings.HasPrefix(token, "lts/") {
		return "lts"
	}
	return token
}

func goToolchain(text string) string {
	return firstMatch(text, regexp.MustCompile(`(?m)^toolchain\s+go(\d+\.\d+(?:\.\d+)?)`))
}

func firstMatch(text string, pattern *regexp.Regexp) string {
	match := pattern.FindStringSubmatch(text)
	if len(match) < 2 {
		return ""
	}
	return match[1]
}

func lockProject(ctx context.Context, stateStore *store.Store, out io.Writer) error {
	directory, err := currentWorkingDirectory()
	if err != nil {
		return err
	}
	ops := service.NewOps(stateStore.Home, out)
	locked := 0
	for _, name := range []string{project.FileName, project.LocalFileName} {
		path := filepath.Join(directory, name)
		config, err := project.Read(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		client, err := catalog.NewConfigured(stateStore.Home, false)
		if err != nil {
			return err
		}
		for _, tool := range model.Tools() {
			version, found := config.Versions[tool]
			if !found || tool == model.Rust {
				continue
			}
			exact := version
			if catalog.PartialVersionQuery(tool, version) {
				exact, err = ops.ResolveVersion(ctx, tool, version, false)
				if err != nil {
					return err
				}
				config.Versions[tool] = exact
			}
			artifact, err := client.Artifact(ctx, tool, catalog.NormalizeVersion(tool, exact))
			if err != nil {
				return err
			}
			config.Checksums[tool] = strings.ToLower(artifact.Checksum.Algorithm) + ":" + strings.ToLower(artifact.Checksum.Value)
			_, _ = fmt.Fprintf(out, "locked %s %s\n", tool, exact)
			locked++
		}
		if err := project.Write(path, config); err != nil {
			return err
		}
	}
	if locked == 0 {
		return fmt.Errorf("no %s in the current directory", project.FileName)
	}
	return nil
}
