package service

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/Denxuan/sdk/internal/model"
)

func BinPath(tool model.Tool, root string) string {
	if tool == model.NodeJS && runtime.GOOS == "windows" {
		return root
	}
	return filepath.Join(root, "bin")
}

func ExecutableName(tool model.Tool) string {
	return ExecutableNames(tool)[0]
}

func ExecutableNames(tool model.Tool) []string {
	var names []string
	switch tool {
	case model.Java:
		names = []string{"java"}
	case model.Maven:
		names = []string{"mvn"}
	case model.MVND:
		names = []string{"mvnd"}
	case model.Gradle:
		names = []string{"gradle"}
	case model.Rust:
		names = []string{"rustc", "cargo"}
	case model.Go:
		names = []string{"go"}
	case model.NodeJS:
		names = []string{"node", "npm", "npx"}
	default:
		names = []string{string(tool)}
	}
	if runtime.GOOS == "windows" {
		for index, name := range names {
			switch tool {
			case model.Maven, model.MVND, model.NodeJS:
				if name != "node" {
					names[index] = name + ".cmd"
				} else {
					names[index] += ".exe"
				}
			case model.Gradle:
				names[index] += ".bat"
			default:
				names[index] += ".exe"
			}
		}
	}
	return names
}

func ValidateInstallation(tool model.Tool, root string) error {
	path := filepath.Join(BinPath(tool, root), ExecutableName(tool))
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("installation is missing %s: %w", path, err)
	}
	if info.IsDir() || runtime.GOOS != "windows" && info.Mode()&0111 == 0 {
		return fmt.Errorf("installation executable is not runnable: %s", path)
	}
	return nil
}
