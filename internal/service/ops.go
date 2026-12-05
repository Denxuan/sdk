package service

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Denxuan/sdk/internal/catalog"
	"github.com/Denxuan/sdk/internal/installer"
	"github.com/Denxuan/sdk/internal/model"
	"github.com/Denxuan/sdk/internal/rustup"
	"github.com/Denxuan/sdk/internal/store"
)

// Ops performs SDK changes shared by the CLI and MCP server.
type Ops struct {
	Store *store.Store
	Out   io.Writer
}

func NewOps(home string, out io.Writer) *Ops {
	if out == nil {
		out = io.Discard
	}
	return &Ops{Store: store.New(home), Out: out}
}

type InstallRequest struct {
	Tool              model.Tool
	Version           string
	ExistingPath      string
	IncludePrerelease bool
	Checksum          string
}

type InstallResult struct {
	Tool         model.Tool
	Version      string
	Path         string
	Managed      bool
	OfferDefault bool
}

type DefaultChange struct {
	Tool            model.Tool
	Version         string
	Path            string
	PreviousVersion string
	PreviousPath    string
	PreviousFound   bool
}

type Plan struct {
	Action  string     `json:"action"`
	Tool    model.Tool `json:"tool"`
	Version string     `json:"version,omitempty"`
	Path    string     `json:"path,omitempty"`
	DryRun  bool       `json:"dryRun"`
}

func (o *Ops) client(includePrerelease bool) (*catalog.Client, error) {
	return catalog.NewConfigured(o.Store.Home, includePrerelease)
}

func (o *Ops) ResolveVersion(ctx context.Context, tool model.Tool, version string, includePrerelease bool) (string, error) {
	version = strings.TrimSpace(version)
	if version == "" {
		selected, err := o.Recommended(ctx, tool, includePrerelease)
		if err != nil {
			return "", err
		}
		_, _ = fmt.Fprintf(o.Out, "selected %s %s\n", tool, selected)
		return selected, nil
	}
	version = catalog.NormalizeVersion(tool, version)
	if !catalog.PartialVersionQuery(tool, version) {
		return version, nil
	}
	client, err := o.client(includePrerelease)
	if err != nil {
		return "", err
	}
	versions, err := client.Versions(ctx, tool)
	if err != nil {
		return "", err
	}
	selected, ok := catalog.MatchVersion(tool, version, versions)
	if !ok {
		return "", fmt.Errorf("no %s release matches %q", tool, version)
	}
	_, _ = fmt.Fprintf(o.Out, "selected %s %s\n", tool, selected)
	return selected, nil
}

func (o *Ops) Recommended(ctx context.Context, tool model.Tool, includePrerelease bool) (string, error) {
	if tool == model.Rust {
		return "stable", nil
	}
	client, err := o.client(includePrerelease)
	if err != nil {
		return "", err
	}
	versions, err := client.Versions(ctx, tool)
	if err != nil {
		return "", err
	}
	if version := catalog.PreferredVersion(versions); version != "" {
		return version, nil
	}
	return "", fmt.Errorf("no stable %s versions are available", tool)
}

func (o *Ops) PlanInstall(ctx context.Context, req InstallRequest) (Plan, error) {
	if req.ExistingPath != "" && strings.TrimSpace(req.Version) == "" {
		return Plan{}, fmt.Errorf("usage: sdk install %s <version> --path <directory>", req.Tool)
	}
	version := catalog.NormalizeVersion(req.Tool, req.Version)
	var err error
	if req.ExistingPath == "" {
		version, err = o.ResolveVersion(ctx, req.Tool, req.Version, req.IncludePrerelease)
		if err != nil {
			return Plan{}, err
		}
	}
	path := req.ExistingPath
	if path == "" && req.Tool != model.Rust {
		path = filepath.Join(o.Store.ToolsDir(), string(req.Tool), version)
	}
	return Plan{Action: "install", Tool: req.Tool, Version: version, Path: path, DryRun: true}, nil
}

func (o *Ops) Install(ctx context.Context, req InstallRequest) (InstallResult, error) {
	if req.ExistingPath != "" {
		return o.installExisting(req)
	}
	version, err := o.ResolveVersion(ctx, req.Tool, req.Version, req.IncludePrerelease)
	if err != nil {
		return InstallResult{}, err
	}
	if req.Tool == model.Rust {
		return o.installRust(ctx, version)
	}
	state, err := o.Store.Load()
	if err != nil {
		return InstallResult{}, err
	}
	if hasVersion(state.Installed[req.Tool], version) {
		return InstallResult{}, fmt.Errorf("%s %s is already registered", req.Tool, version)
	}
	client, err := o.client(req.IncludePrerelease)
	if err != nil {
		return InstallResult{}, err
	}
	artifact, err := client.Artifact(ctx, req.Tool, version)
	if err != nil {
		return InstallResult{}, err
	}
	if err := checksumMatches(artifact.Checksum, req.Checksum); err != nil {
		return InstallResult{}, fmt.Errorf("%s %s: %w", req.Tool, version, err)
	}
	installPath := filepath.Join(o.Store.ToolsDir(), string(req.Tool), version)
	progress := newDownloadProgress(o.Out, req.Tool, version)
	err = installer.New().WithProgress(progress.Update).WithRetry(progress.Retry).WithVerification(progress.Verify).Install(ctx, artifact.URL, installPath, artifact.Checksum)
	progress.Finish()
	if err != nil {
		return InstallResult{}, err
	}
	if req.Tool == model.Java {
		if err := installer.NormalizeJavaHome(installPath); err != nil {
			_ = os.RemoveAll(installPath)
			return InstallResult{}, err
		}
	}
	if err := ValidateInstallation(req.Tool, installPath); err != nil {
		_ = os.RemoveAll(installPath)
		return InstallResult{}, err
	}
	state, err = o.Store.Load()
	if err != nil {
		_ = os.RemoveAll(installPath)
		return InstallResult{}, err
	}
	state.Installed[req.Tool] = append(state.Installed[req.Tool], model.InstalledVersion{Version: version, Path: installPath, Managed: true, InstalledAt: time.Now().UTC()})
	if err := o.Store.Save(state); err != nil {
		_ = os.RemoveAll(installPath)
		return InstallResult{}, err
	}
	_, _ = fmt.Fprintf(o.Out, "installed %s %s at %s\n", req.Tool, version, installPath)
	return InstallResult{Tool: req.Tool, Version: version, Path: installPath, Managed: true, OfferDefault: true}, nil
}

func (o *Ops) installExisting(req InstallRequest) (InstallResult, error) {
	version := catalog.NormalizeVersion(req.Tool, req.Version)
	if version == "" {
		return InstallResult{}, fmt.Errorf("usage: sdk install %s <version> --path <directory>", req.Tool)
	}
	info, err := os.Stat(req.ExistingPath)
	if err != nil || !info.IsDir() {
		return InstallResult{}, fmt.Errorf("installation path must be a directory: %s", req.ExistingPath)
	}
	if err := ValidateInstallation(req.Tool, req.ExistingPath); err != nil {
		return InstallResult{}, err
	}
	state, err := o.Store.Load()
	if err != nil {
		return InstallResult{}, err
	}
	if hasVersion(state.Installed[req.Tool], version) {
		return InstallResult{}, fmt.Errorf("%s %s is already registered", req.Tool, version)
	}
	state.Installed[req.Tool] = append(state.Installed[req.Tool], model.InstalledVersion{Version: version, Path: req.ExistingPath, Managed: false, InstalledAt: time.Now().UTC()})
	if err := o.Store.Save(state); err != nil {
		return InstallResult{}, err
	}
	_, _ = fmt.Fprintf(o.Out, "installed %s %s at %s\n", req.Tool, version, req.ExistingPath)
	return InstallResult{Tool: req.Tool, Version: version, Path: req.ExistingPath, Managed: false}, nil
}

func (o *Ops) installRust(ctx context.Context, version string) (InstallResult, error) {
	state, err := o.Store.Load()
	if err != nil {
		return InstallResult{}, err
	}
	if hasVersion(state.Installed[model.Rust], version) {
		return InstallResult{}, fmt.Errorf("rust %s is already registered", version)
	}
	toolchainPath, err := rustup.Install(ctx, o.Out, version)
	if err != nil {
		return InstallResult{}, err
	}
	if err := ValidateInstallation(model.Rust, toolchainPath); err != nil {
		return InstallResult{}, err
	}
	state, err = o.Store.Load()
	if err != nil {
		return InstallResult{}, err
	}
	state.Installed[model.Rust] = append(state.Installed[model.Rust], model.InstalledVersion{Version: version, Path: toolchainPath, Managed: false, InstalledAt: time.Now().UTC()})
	if err := o.Store.Save(state); err != nil {
		return InstallResult{}, err
	}
	_, _ = fmt.Fprintf(o.Out, "installed rust %s at %s\n", version, toolchainPath)
	return InstallResult{Tool: model.Rust, Version: version, Path: toolchainPath, OfferDefault: true}, nil
}

func (o *Ops) SetDefault(ctx context.Context, tool model.Tool, version string) (DefaultChange, error) {
	state, err := o.Store.Load()
	if err != nil {
		return DefaultChange{}, err
	}
	if !hasVersion(state.Installed[tool], version) {
		version = catalog.NormalizeVersion(tool, version)
	}
	if !hasVersion(state.Installed[tool], version) {
		return DefaultChange{}, fmt.Errorf("%s %s is not installed", tool, version)
	}
	if tool == model.Rust {
		if err := rustup.Default(ctx, o.Out, version); err != nil {
			return DefaultChange{}, err
		}
	}
	previousVersion := state.Defaults[tool]
	previous, previousFound := findVersion(state.Installed[tool], previousVersion)
	state.Defaults[tool] = version
	if err := o.Store.Save(state); err != nil {
		return DefaultChange{}, err
	}
	installation, _ := findVersion(state.Installed[tool], version)
	if tool == model.Java && installation.Managed {
		if err := installer.NormalizeJavaHome(installation.Path); err != nil {
			return DefaultChange{}, fmt.Errorf("normalize Java installation: %w", err)
		}
	}
	if err := o.Store.SetCurrent(tool, installation.Path); err != nil {
		return DefaultChange{}, fmt.Errorf("update current %s link: %w", tool, err)
	}
	_, _ = fmt.Fprintf(o.Out, "default %s set to %s\n", tool, version)
	return DefaultChange{Tool: tool, Version: version, Path: installation.Path, PreviousVersion: previousVersion, PreviousPath: previous.Path, PreviousFound: previousFound && previousVersion != version}, nil
}

func (o *Ops) PlanDefault(tool model.Tool, version string) (Plan, error) {
	state, err := o.Store.Load()
	if err != nil {
		return Plan{}, err
	}
	if !hasVersion(state.Installed[tool], version) {
		version = catalog.NormalizeVersion(tool, version)
	}
	installation, found := findVersion(state.Installed[tool], version)
	if !found {
		return Plan{}, fmt.Errorf("%s %s is not installed", tool, version)
	}
	return Plan{Action: "set_default", Tool: tool, Version: version, Path: installation.Path, DryRun: true}, nil
}

func (o *Ops) Uninstall(ctx context.Context, tool model.Tool, version string) error {
	state, err := o.Store.Load()
	if err != nil {
		return err
	}
	isDefault := state.Defaults[tool] == version
	removed, remaining, found := removeVersion(state.Installed[tool], version)
	if !found {
		return fmt.Errorf("%s %s is not installed", tool, version)
	}
	if tool == model.Rust {
		if err := rustup.Uninstall(ctx, o.Out, version); err != nil {
			return err
		}
	}
	if isDefault {
		if err := o.Store.RemoveCurrent(tool); err != nil {
			return err
		}
		delete(state.Defaults, tool)
	}
	if removed.Managed {
		if err := RemoveManagedFiles(o.Store, removed.Path); err != nil {
			return err
		}
	}
	state.Installed[tool] = remaining
	if err := o.Store.Save(state); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(o.Out, "uninstalled %s %s\n", tool, version)
	return nil
}

func (o *Ops) PlanUninstall(tool model.Tool, version string) (Plan, error) {
	state, err := o.Store.Load()
	if err != nil {
		return Plan{}, err
	}
	installation, found := findVersion(state.Installed[tool], version)
	if !found {
		return Plan{}, fmt.Errorf("%s %s is not installed", tool, version)
	}
	return Plan{Action: "uninstall", Tool: tool, Version: version, Path: installation.Path, DryRun: true}, nil
}

func RemoveManagedFiles(stateStore *store.Store, path string) error {
	relativePath, err := filepath.Rel(stateStore.ToolsDir(), path)
	if err != nil || relativePath == ".." || strings.HasPrefix(relativePath, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("refusing to delete unmanaged path %s", path)
	}
	if err := os.RemoveAll(path); err != nil {
		return fmt.Errorf("remove installed files: %w", err)
	}
	return nil
}

func checksumMatches(got installer.Checksum, pinned string) error {
	if pinned == "" {
		return nil
	}
	algorithm, hexValue, ok := strings.Cut(pinned, ":")
	if !ok {
		return fmt.Errorf("invalid pinned checksum %q", pinned)
	}
	if !strings.EqualFold(algorithm, got.Algorithm) || !strings.EqualFold(hexValue, got.Value) {
		return fmt.Errorf("checksum mismatch: pinned %s, upstream %s:%s", pinned, got.Algorithm, got.Value)
	}
	return nil
}

func hasVersion(installed []model.InstalledVersion, version string) bool {
	_, ok := findVersion(installed, version)
	return ok
}

func findVersion(installed []model.InstalledVersion, version string) (model.InstalledVersion, bool) {
	for _, item := range installed {
		if item.Version == version {
			return item, true
		}
	}
	return model.InstalledVersion{}, false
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
