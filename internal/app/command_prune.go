package app

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Denxuan/sdk/internal/model"
	"github.com/Denxuan/sdk/internal/project"
	"github.com/Denxuan/sdk/internal/store"
)

func prune(stateStore *store.Store, args []string, out io.Writer, in io.Reader) error {
	yes := false
	for _, arg := range args {
		if arg == "--yes" && !yes {
			yes = true
			continue
		}
		return errors.New("usage: sdk prune [--yes]")
	}
	state, err := stateStore.Load()
	if err != nil {
		return err
	}
	referenced, err := referencedProjectVersions()
	if err != nil {
		return err
	}
	reader := bufio.NewReader(in)
	removed := 0
	for _, tool := range model.Tools() {
		for _, item := range append([]model.InstalledVersion(nil), state.Installed[tool]...) {
			if !item.Managed || item.Version == state.Defaults[tool] || referenced[tool][item.Version] {
				continue
			}
			if !yes {
				_, _ = fmt.Fprintf(out, "Remove %s %s? [y/N]: ", tool, item.Version)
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
			}
			if err := removeManagedFiles(stateStore, item.Path); err != nil {
				return err
			}
			_, remaining, _ := removeVersion(state.Installed[tool], item.Version)
			state.Installed[tool] = remaining
			if err := stateStore.Save(state); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(out, "removed %s %s\n", tool, item.Version)
			removed++
		}
	}
	if removed == 0 {
		_, _ = fmt.Fprintln(out, "nothing to prune")
	}
	return nil
}

func referencedProjectVersions() (map[model.Tool]map[string]bool, error) {
	root, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	referenced := map[model.Tool]map[string]bool{}
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "node_modules", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Name() != project.FileName && entry.Name() != project.LocalFileName {
			return nil
		}
		config, err := project.Read(path)
		if err != nil {
			return err
		}
		for tool, version := range config.Versions {
			if referenced[tool] == nil {
				referenced[tool] = map[string]bool{}
			}
			referenced[tool][version] = true
		}
		return nil
	})
	return referenced, err
}
