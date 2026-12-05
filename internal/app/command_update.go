package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Denxuan/sdk/internal/catalog"
	"github.com/Denxuan/sdk/internal/model"
	"github.com/Denxuan/sdk/internal/rustup"
	"github.com/Denxuan/sdk/internal/service"
	"github.com/Denxuan/sdk/internal/store"
)

type updateOptions struct {
	tools      []string
	checkOnly  bool
	includePre bool
	choice     defaultChoice
	prune      bool
}

func update(ctx context.Context, stateStore *store.Store, args []string, out io.Writer) error {
	options, err := parseUpdateArgs(args)
	if err != nil {
		return err
	}

	targets, err := updateTargets(stateStore, options.tools)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		_, _ = fmt.Fprintln(out, "no managed tools to update")
		return nil
	}

	for _, tool := range targets {
		if options.checkOnly {
			if err := checkUpdateTool(ctx, stateStore, tool, options.includePre, out); err != nil {
				return err
			}
			continue
		}
		if err := updateTool(ctx, stateStore, tool, options, out); err != nil {
			return err
		}
	}
	return nil
}

func parseUpdateArgs(args []string) (updateOptions, error) {
	var options updateOptions
	usage := "usage: sdk update [tool] [--check] [--pre] [--default|--no-default] [--prune]"
	for _, arg := range args {
		switch arg {
		case "--check":
			if options.checkOnly {
				return updateOptions{}, errors.New(usage)
			}
			options.checkOnly = true
		case "--pre":
			options.includePre = true
		case "--prune":
			options.prune = true
		case "--default":
			if options.choice == defaultNo {
				return updateOptions{}, errors.New("--default and --no-default cannot be used together")
			}
			options.choice = defaultYes
		case "--no-default":
			if options.choice == defaultYes {
				return updateOptions{}, errors.New("--default and --no-default cannot be used together")
			}
			options.choice = defaultNo
		default:
			if strings.HasPrefix(arg, "-") || len(options.tools) == 1 {
				return updateOptions{}, errors.New(usage)
			}
			options.tools = append(options.tools, arg)
		}
	}
	return options, nil
}

func updateTargets(stateStore *store.Store, args []string) ([]model.Tool, error) {
	if len(args) == 1 {
		tool, err := parseTool(args[0])
		if err != nil {
			return nil, err
		}
		return []model.Tool{tool}, nil
	}

	state, err := stateStore.Load()
	if err != nil {
		return nil, err
	}
	targets := make([]model.Tool, 0, len(model.Tools()))
	for _, tool := range model.Tools() {
		if len(state.Installed[tool]) > 0 {
			targets = append(targets, tool)
		}
	}
	return targets, nil
}

func updateTool(ctx context.Context, stateStore *store.Store, tool model.Tool, options updateOptions, out io.Writer) error {
	if tool == model.Rust {
		if err := rustup.Update(ctx, out); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(out, "updated rust toolchains")
		return nil
	}
	ops := service.NewOps(stateStore.Home, out)
	version, err := ops.Recommended(ctx, tool, options.includePre)
	if err != nil {
		return err
	}
	state, err := stateStore.Load()
	if err != nil {
		return err
	}
	if hasVersion(state.Installed[tool], version) {
		_, _ = fmt.Fprintf(out, "%s is already up to date (%s)\n", tool, version)
		return nil
	}
	previousVersions := state.Installed[tool]
	_, _ = fmt.Fprintf(out, "updating %s to %s\n", tool, version)
	if _, err := installWith(ctx, stateStore, installRequest{tool: tool, version: version, includePrerelease: options.includePre, choice: options.choice}, out, os.Stdin); err != nil {
		return err
	}
	if options.prune {
		return removeOldVersions(stateStore, tool, version, previousVersions, out)
	}
	if options.choice != defaultPrompt {
		return nil
	}
	return offerOldVersionCleanup(stateStore, tool, version, previousVersions, out, os.Stdin)
}

func checkUpdateTool(ctx context.Context, stateStore *store.Store, tool model.Tool, includePre bool, out io.Writer) error {
	latest, err := service.NewOps(stateStore.Home, out).Recommended(ctx, tool, includePre)
	if err != nil {
		return err
	}
	state, err := stateStore.Load()
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(out, describeUpdateCheck(tool, state.Installed[tool], state.Defaults[tool], latest))
	return nil
}

func describeUpdateCheck(tool model.Tool, installed []model.InstalledVersion, currentVersion, latestVersion string) string {
	if currentVersion == "" {
		if hasVersion(installed, latestVersion) {
			return fmt.Sprintf("%s: %s is installed, but no default version is set", tool, latestVersion)
		}
		return fmt.Sprintf("%s: %s is available (no default version is set)", tool, latestVersion)
	}
	comparison := catalog.CompareVersions(latestVersion, currentVersion)
	if comparison <= 0 {
		if comparison == 0 {
			return fmt.Sprintf("%s: up to date (%s)", tool, currentVersion)
		}
		return fmt.Sprintf("%s: current version %s is newer than the recommended version %s", tool, currentVersion, latestVersion)
	}
	if hasVersion(installed, latestVersion) {
		return fmt.Sprintf("%s: update to %s is already installed; run sdk default %s %s to use it", tool, latestVersion, tool, latestVersion)
	}
	return fmt.Sprintf("%s: update available %s -> %s", tool, currentVersion, latestVersion)
}

func offerOldVersionCleanup(stateStore *store.Store, tool model.Tool, newVersion string, previous []model.InstalledVersion, out io.Writer, in io.Reader) error {
	state, err := stateStore.Load()
	if err != nil {
		return err
	}
	candidates := oldManagedVersions(previous, newVersion, state.Defaults[tool])
	if len(candidates) == 0 {
		return nil
	}
	reader := bufio.NewReader(in)
	for _, item := range candidates {
		_, _ = fmt.Fprintf(out, "Remove old %s %s? [y/N]: ", tool, item.Version)
		answer, err := reader.ReadString('\n')
		if err != nil && len(answer) == 0 {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if !isAffirmative(answer) {
			continue
		}
		if err := removeManagedFiles(stateStore, item.Path); err != nil {
			return err
		}
		_, remaining, _ := removeVersion(state.Installed[tool], item.Version)
		state.Installed[tool] = remaining
		if err := stateStore.Save(state); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "removed old %s version: %s\n", tool, item.Version)
	}
	return nil
}

func removeOldVersions(stateStore *store.Store, tool model.Tool, newVersion string, previous []model.InstalledVersion, out io.Writer) error {
	state, err := stateStore.Load()
	if err != nil {
		return err
	}
	for _, item := range oldManagedVersions(previous, newVersion, state.Defaults[tool]) {
		if err := removeManagedFiles(stateStore, item.Path); err != nil {
			return err
		}
		_, remaining, _ := removeVersion(state.Installed[tool], item.Version)
		state.Installed[tool] = remaining
		if err := stateStore.Save(state); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "removed old %s version: %s\n", tool, item.Version)
	}
	return nil
}

func oldManagedVersions(installed []model.InstalledVersion, newVersion, defaultVersion string) []model.InstalledVersion {
	candidates := make([]model.InstalledVersion, 0, len(installed))
	for _, item := range installed {
		if item.Managed && item.Version != newVersion && item.Version != defaultVersion {
			candidates = append(candidates, item)
		}
	}
	return candidates
}
