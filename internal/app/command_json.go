package app

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Denxuan/sdk/internal/model"
)

func parseToolFlag(args []string, flag, usage string) (string, bool, error) {
	var tool string
	enabled := false
	for _, arg := range args {
		if arg == flag {
			if enabled {
				return "", false, fmt.Errorf("%s", usage)
			}
			enabled = true
			continue
		}
		if strings.HasPrefix(arg, "-") || tool != "" {
			return "", false, fmt.Errorf("%s", usage)
		}
		tool = arg
	}
	return tool, enabled, nil
}

func writeJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return fmt.Errorf("encode json: %w", err)
	}
	return nil
}

type installedItem struct {
	Tool    model.Tool `json:"tool"`
	Version string     `json:"version"`
	Path    string     `json:"path"`
	Managed bool       `json:"managed"`
	Current bool       `json:"current"`
	Bytes   int64      `json:"bytes,omitempty"`
}

func installedJSON(state model.State, tools []model.Tool) []installedItem {
	var items []installedItem
	for _, tool := range tools {
		for _, item := range state.Installed[tool] {
			entry := installedItem{Tool: tool, Version: item.Version, Path: item.Path, Managed: item.Managed, Current: state.Defaults[tool] == item.Version}
			if size, err := directorySize(item.Path); err == nil {
				entry.Bytes = size
			}
			items = append(items, entry)
		}
	}
	if items == nil {
		items = []installedItem{}
	}
	return items
}

type currentItem struct {
	Tool    model.Tool `json:"tool"`
	Version string     `json:"version"`
}

func currentJSON(state model.State, toolName string) []currentItem {
	var items []currentItem
	for _, tool := range model.Tools() {
		if toolName != "" && string(tool) != toolName {
			continue
		}
		if version := state.Defaults[tool]; version != "" {
			items = append(items, currentItem{Tool: tool, Version: version})
		}
	}
	if items == nil {
		items = []currentItem{}
	}
	return items
}

func formatSize(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	if bytes < unit*unit {
		return fmt.Sprintf("%d KiB", bytes/unit)
	}
	return fmt.Sprintf("%.1f MiB", float64(bytes)/float64(unit*unit))
}

func directorySize(root string) (int64, error) {
	var total int64
	err := walkFiles(root, func(size int64) { total += size })
	return total, err
}

func walkFiles(root string, visit func(int64)) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		path := root + string(os.PathSeparator) + entry.Name()
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if err := walkFiles(path, visit); err != nil {
				return err
			}
			continue
		}
		visit(info.Size())
	}
	return nil
}
