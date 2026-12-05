package service

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/Denxuan/sdk/internal/installer"
	"github.com/Denxuan/sdk/internal/model"
)

type downloadProgress struct {
	out     io.Writer
	tool    model.Tool
	version string
	active  bool
}

func newDownloadProgress(out io.Writer, tool model.Tool, version string) *downloadProgress {
	if out == nil {
		out = io.Discard
	}
	return &downloadProgress{out: out, tool: tool, version: version}
}

func (p *downloadProgress) Update(progress installer.Progress) {
	p.active = true
	if progress.Total > 0 {
		percent := progress.Downloaded * 100 / progress.Total
		_, _ = fmt.Fprintf(p.out, "\rDownloading %s %s: %3d%% (%s / %s)", p.tool, p.version, percent, formatBytes(progress.Downloaded), formatBytes(progress.Total))
		return
	}
	_, _ = fmt.Fprintf(p.out, "\rDownloading %s %s: %s", p.tool, p.version, formatBytes(progress.Downloaded))
}

func (p *downloadProgress) Finish() {
	if p.active {
		_, _ = fmt.Fprintln(p.out)
	}
}

func (p *downloadProgress) Retry(attempt, total int, err error) {
	if p.active {
		_, _ = fmt.Fprintln(p.out)
	}
	_, _ = fmt.Fprintf(p.out, "Download interrupted; retrying %s %s (%d/%d): %v\n", p.tool, p.version, attempt, total, err)
}

func (p *downloadProgress) Verify(checksum installer.Checksum) {
	if p.active {
		_, _ = fmt.Fprintln(p.out)
	}
	_, _ = fmt.Fprintf(p.out, "Verifying %s checksum for %s %s...\n", checksum.Algorithm, p.tool, p.version)
}

func formatBytes(value int64) string {
	if value < 1024 {
		return fmt.Sprintf("%d B", value)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	size := float64(value)
	unit := "B"
	for _, name := range units {
		size /= 1024
		unit = name
		if size < 1024 {
			break
		}
	}
	return fmt.Sprintf("%.1f %s", size, unit)
}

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
