package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"sort"

	"github.com/Denxuan/sdk/internal/model"
	"github.com/Denxuan/sdk/internal/service"
	"github.com/Denxuan/sdk/internal/store"
)

func list(stateStore *store.Store, args []string, out io.Writer) error {
	toolName, asJSON, err := parseToolFlag(args, "--json", "usage: sdk list [tool] [--json]")
	if err != nil {
		return err
	}
	state, err := stateStore.Load()
	if err != nil {
		return err
	}
	tools := model.Tools()
	if toolName != "" {
		tool, err := parseTool(toolName)
		if err != nil {
			return err
		}
		tools = []model.Tool{tool}
	}
	if asJSON {
		return writeJSON(out, installedJSON(state, tools))
	}
	for _, tool := range tools {
		if toolName == "" && len(state.Installed[tool]) == 0 {
			continue
		}
		printInstalledVersions(out, tool, state.Installed[tool], state.Defaults[tool])
	}
	return nil
}

func printInstalledVersions(out io.Writer, tool model.Tool, installed []model.InstalledVersion, defaultVersion string) {
	_, _ = fmt.Fprintf(out, "%s", tool)
	if len(installed) == 0 {
		_, _ = fmt.Fprintln(out, ": no installed versions")
		return
	}
	_, _ = fmt.Fprintln(out, ":")
	sort.Slice(installed, func(i, j int) bool { return installed[i].Version > installed[j].Version })
	for _, item := range installed {
		marker := " "
		if item.Version == defaultVersion {
			marker = "*"
		}
		size := ""
		if bytes, err := directorySize(item.Path); err == nil && bytes > 0 {
			size = "  " + formatSize(bytes)
		}
		_, _ = fmt.Fprintf(out, "  %s %s  %s%s\n", marker, item.Version, item.Path, size)
	}
}

func current(stateStore *store.Store, args []string, out io.Writer) error {
	toolName, asJSON, err := parseToolFlag(args, "--json", "usage: sdk current [tool] [--json]")
	if err != nil {
		return err
	}
	state, err := stateStore.Load()
	if err != nil {
		return err
	}
	if asJSON {
		return writeJSON(out, currentJSON(state, toolName))
	}
	if toolName == "" {
		printCurrentVersions(out, state)
		return nil
	}
	tool, err := parseTool(toolName)
	if err != nil {
		return err
	}
	if version := state.Defaults[tool]; version != "" {
		_, _ = fmt.Fprintln(out, version)
		return nil
	}
	return fmt.Errorf("no default %s version is set", tool)
}

func printCurrentVersions(out io.Writer, state model.State) {
	found := false
	for _, tool := range model.Tools() {
		if len(state.Installed[tool]) == 0 {
			continue
		}
		version := state.Defaults[tool]
		if version == "" {
			version = "not set"
		}
		_, _ = fmt.Fprintf(out, "%s: %s\n", tool, version)
		found = true
	}
	if !found {
		_, _ = fmt.Fprintln(out, "no tools are installed")
	}
}

func setDefault(ctx context.Context, stateStore *store.Store, args []string, out io.Writer, in io.Reader) error {
	if len(args) != 2 {
		return errors.New("usage: sdk default <tool> <version>")
	}
	tool, err := parseTool(args[0])
	if err != nil {
		return err
	}
	ops := service.NewOps(stateStore.Home, out)
	change, err := ops.SetDefault(ctx, tool, args[1])
	if err != nil || !change.PreviousFound || !supportsConfigurationMigration(tool) {
		return err
	}
	migrate, err := askToMigrateConfiguration(out, in, tool, change.PreviousVersion, change.Version)
	if err != nil || !migrate {
		return err
	}
	return service.MigrateToolConfiguration(ctx, tool, change.PreviousPath, change.Path, out)
}

func supportsConfigurationMigration(tool model.Tool) bool {
	return tool == model.NodeJS || tool == model.Maven
}

func askToMigrateConfiguration(out io.Writer, in io.Reader, tool model.Tool, fromVersion, toVersion string) (bool, error) {
	_, _ = fmt.Fprintf(out, "Migrate %s configuration from %s to %s? [y/N]: ", tool, fromVersion, toVersion)
	answer, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && len(answer) == 0 {
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		return false, err
	}
	return isAffirmative(answer), nil
}

func uninstall(stateStore *store.Store, args []string, out io.Writer) error {
	if len(args) != 2 {
		return errors.New("usage: sdk uninstall <tool> <version>")
	}
	tool, err := parseTool(args[0])
	if err != nil {
		return err
	}
	return service.NewOps(stateStore.Home, out).Uninstall(context.Background(), tool, args[1])
}

func removeVersion(installed []model.InstalledVersion, version string) (model.InstalledVersion, []model.InstalledVersion, bool) {
	remaining := make([]model.InstalledVersion, 0, len(installed))
	for index, item := range installed {
		if item.Version == version {
			remaining = append(remaining, installed[index+1:]...)
			return item, remaining, true
		}
		remaining = append(remaining, item)
	}
	return model.InstalledVersion{}, installed, false
}

func removeManagedFiles(stateStore *store.Store, path string) error {
	return service.RemoveManagedFiles(stateStore, path)
}

func hasVersion(installed []model.InstalledVersion, version string) bool {
	for _, item := range installed {
		if item.Version == version {
			return true
		}
	}
	return false
}

func findInstallation(installed []model.InstalledVersion, version string) (model.InstalledVersion, bool) {
	for _, item := range installed {
		if item.Version == version {
			return item, true
		}
	}
	return model.InstalledVersion{}, false
}
