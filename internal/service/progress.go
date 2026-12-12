package service

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"charm.land/bubbles/v2/progress"
	"charm.land/bubbles/v2/spinner"
	"charm.land/lipgloss/v2"
	"golang.org/x/term"

	"github.com/Denxuan/sdk/internal/installer"
	"github.com/Denxuan/sdk/internal/model"
)

const (
	phaseDownload = "download"
	phaseVerify   = "verify"
)

// downloadProgress renders install progress. A terminal gets an animated
// spinner and bar; any other writer keeps a single plain status line.
type downloadProgress struct {
	out        io.Writer
	tool       model.Tool
	version    string
	animated   bool
	active     bool
	phase      string
	algorithm  string
	downloaded int64
	total      int64
	rate       string
	rateAt     time.Time
	rateBytes  int64
	bar        progress.Model
	spin       spinner.Model

	mu   sync.Mutex
	stop chan struct{}
	done sync.WaitGroup
}

func newDownloadProgress(out io.Writer, tool model.Tool, version string) *downloadProgress {
	if out == nil {
		out = io.Discard
	}
	indicator := &downloadProgress{out: out, tool: tool, version: version}
	if isTerminalWriter(out) {
		indicator.useAnimation(out)
	}
	return indicator
}

func (p *downloadProgress) useAnimation(out io.Writer) {
	enableVirtualTerminal(out)
	p.animated = true
	p.bar = progress.New(
		progress.WithDefaultBlend(),
		progress.WithWidth(barWidth(out)),
		progress.WithoutPercentage(),
	)
	p.spin = spinner.New(
		spinner.WithSpinner(spinner.MiniDot),
		spinner.WithStyle(lipgloss.NewStyle().Foreground(lipgloss.Color("#5A56E0"))),
	)
}

func (p *downloadProgress) Update(progress installer.Progress) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.active = true
	p.phase = phaseDownload
	p.downloaded = progress.Downloaded
	p.total = progress.Total
	p.noteRateLocked()
	if !p.animated {
		p.writePlainLocked()
		return
	}
	p.ensureLoopLocked()
	p.renderLocked()
}

func (p *downloadProgress) Finish() {
	p.endActiveLine()
}

func (p *downloadProgress) Retry(attempt, total int, err error) {
	p.endActiveLine()
	_, _ = fmt.Fprintf(p.out, "Download interrupted; retrying %s %s (%d/%d): %v\n", p.tool, p.version, attempt, total, err)
}

func (p *downloadProgress) Verify(checksum installer.Checksum) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.active && !p.animated {
		_, _ = fmt.Fprintln(p.out)
	}
	p.active = true
	p.phase = phaseVerify
	p.algorithm = checksum.Algorithm
	if !p.animated {
		_, _ = fmt.Fprintf(p.out, "Verifying %s checksum for %s %s...\n", checksum.Algorithm, p.tool, p.version)
		return
	}
	p.ensureLoopLocked()
	p.renderLocked()
}

func (p *downloadProgress) endActiveLine() {
	p.mu.Lock()
	active := p.active
	p.active = false
	stop := p.stop
	p.stop = nil
	p.mu.Unlock()
	if stop != nil {
		close(stop)
		p.done.Wait()
	}
	if active {
		_, _ = fmt.Fprintln(p.out)
	}
}

func (p *downloadProgress) ensureLoopLocked() {
	if p.stop != nil {
		return
	}
	stop := make(chan struct{})
	p.stop = stop
	p.done.Add(1)
	go p.animate(stop)
}

func (p *downloadProgress) animate(stop <-chan struct{}) {
	defer p.done.Done()
	ticker := time.NewTicker(80 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			p.mu.Lock()
			if p.active {
				p.spin, _ = p.spin.Update(spinner.TickMsg{Time: time.Now(), ID: p.spin.ID()})
				p.renderLocked()
			}
			p.mu.Unlock()
		}
	}
}

func (p *downloadProgress) renderLocked() {
	switch p.phase {
	case phaseVerify:
		_, _ = fmt.Fprintf(p.out, "\r\x1b[2K%s Verifying %s checksum for %s %s...", p.spin.View(), p.algorithm, p.tool, p.version)
	default:
		_, _ = fmt.Fprintf(p.out, "\r\x1b[2K%s %s", p.spin.View(), p.downloadText(true))
	}
}

func (p *downloadProgress) writePlainLocked() {
	_, _ = fmt.Fprintf(p.out, "\r%s", p.downloadText(false))
}

func (p *downloadProgress) downloadText(animated bool) string {
	if p.total > 0 {
		percent := p.downloaded * 100 / p.total
		amount := fmt.Sprintf("%s / %s", formatBytes(p.downloaded), formatBytes(p.total))
		if animated {
			ratio := float64(p.downloaded) / float64(p.total)
			speed := ""
			if p.rate != "" {
				speed = " " + p.rate
			}
			return fmt.Sprintf("Downloading %s %s %s %3d%% %s%s", p.tool, p.version, p.bar.ViewAs(ratio), percent, amount, speed)
		}
		return fmt.Sprintf("Downloading %s %s: %3d%% (%s)", p.tool, p.version, percent, amount)
	}
	if animated && p.rate != "" {
		return fmt.Sprintf("Downloading %s %s %s %s", p.tool, p.version, formatBytes(p.downloaded), p.rate)
	}
	return fmt.Sprintf("Downloading %s %s: %s", p.tool, p.version, formatBytes(p.downloaded))
}

func (p *downloadProgress) noteRateLocked() {
	now := time.Now()
	if p.rateAt.IsZero() {
		p.rateAt = now
		p.rateBytes = p.downloaded
		return
	}
	elapsed := now.Sub(p.rateAt).Seconds()
	if elapsed < 0.4 {
		return
	}
	delta := p.downloaded - p.rateBytes
	if delta < 0 {
		delta = 0
	}
	p.rate = formatBytes(int64(float64(delta)/elapsed)) + "/s"
	p.rateAt = now
	p.rateBytes = p.downloaded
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

func isTerminalWriter(out io.Writer) bool {
	file, ok := out.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(file.Fd()))
}

func barWidth(out io.Writer) int {
	file, ok := out.(*os.File)
	width := 24
	if ok {
		if columns, _, err := term.GetSize(int(file.Fd())); err == nil && columns > 0 {
			width = columns - 52
		}
	}
	if width < 12 {
		return 12
	}
	if width > 28 {
		return 28
	}
	return width
}
