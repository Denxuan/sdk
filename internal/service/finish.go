package service

import (
	"context"
	"fmt"
	"github.com/Denxuan/sdk/internal/catalog"
	"github.com/Denxuan/sdk/internal/model"
	"os"
	"path/filepath"
)

func OldManagedVersions(installed []model.InstalledVersion, newVersion, defaultVersion string) []model.InstalledVersion {
	candidates := make([]model.InstalledVersion, 0, len(installed))
	for _, item := range installed {
		if item.Managed && item.Version != newVersion && item.Version != defaultVersion {
			candidates = append(candidates, item)
		}
	}
	return candidates
}

func (o *Ops) FinishUpdate(ctx context.Context, tool model.Tool, from, to string, migrate, prune, dry bool) (Plan, error) {
	bad := fmt.Errorf("invalid or changed update target")
	if tool == model.Rust || from == to || from == "" || to == "" || migrate && (tool != model.NodeJS && tool != model.Maven) {
		return Plan{}, bad
	}
	state, err := o.Store.Load()
	if err != nil {
		return Plan{}, err
	}
	if state.Defaults[tool] != from {
		return Plan{}, bad
	}
	installed := state.Installed[tool]
	src, ok := findVersion(installed, from)
	if !ok {
		return Plan{}, bad
	}
	dst, ok := findVersion(installed, to)
	if !ok {
		return Plan{}, bad
	}
	for _, v := range []model.InstalledVersion{src, dst} {
		if !v.Managed || filepath.Base(v.Version) != v.Version || v.Version == "." || v.Version == ".." || v.Version == "current" || v.Path != filepath.Join(o.Store.ToolsDir(), string(tool), v.Version) {
			return Plan{}, bad
		}
		for _, dir := range []string{filepath.Dir(v.Path), v.Path} {
			if info, e := os.Lstat(dir); e != nil || !info.IsDir() {
				return Plan{}, bad
			}
		}
	}
	if err := ValidateInstallation(tool, dst.Path); err != nil {
		return Plan{}, err
	}
	if prune && (catalog.CompareVersions(to, from) <= 0 || len(OldManagedVersions([]model.InstalledVersion{src}, to, to)) != 1) {
		return Plan{}, bad
	}
	plan := Plan{Tool: tool, Version: to, Path: dst.Path, Action: "finish_update", DryRun: dry}
	if dry {
		return plan, nil
	}
	if migrate {
		if err = MigrateToolConfiguration(ctx, tool, src.Path, dst.Path, o.Out); err != nil {
			return Plan{}, fmt.Errorf("migration failed")
		}
	}
	if err = ctx.Err(); err != nil {
		return Plan{}, err
	}
	if _, err = o.FinishUpdate(ctx, tool, from, to, migrate, prune, true); err != nil {
		return Plan{}, err
	}
	if _, err = o.SetDefault(ctx, tool, to); err != nil {
		return Plan{}, err
	}
	if prune {
		fresh, e := o.Store.Load()
		if e != nil {
			return Plan{}, e
		}
		item, found := findVersion(fresh.Installed[tool], from)
		if !found || !item.Managed || item.Path != src.Path || fresh.Defaults[tool] != to || ctx.Err() != nil {
			return Plan{}, bad
		}
		if err = o.Uninstall(ctx, tool, from); err != nil {
			return Plan{}, err
		}
	}
	return plan, nil
}
