package service

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Denxuan/sdk/internal/installer"
	"github.com/Denxuan/sdk/internal/model"
)

func TestPlainDownloadProgressStaysSingleLine(t *testing.T) {
	var out bytes.Buffer
	indicator := newDownloadProgress(&out, model.Go, "1.26.4")
	indicator.Update(installer.Progress{Downloaded: 1536, Total: 4096})
	indicator.Finish()

	got := out.String()
	if strings.Contains(got, "\x1b") {
		t.Fatalf("plain progress included terminal controls:\n%s", got)
	}
	if !strings.Contains(got, "Downloading go 1.26.4:  37% (1.5 KB / 4.0 KB)\n") {
		t.Fatalf("progress = %q", got)
	}
}

func TestAnimatedDownloadProgressDrawsBar(t *testing.T) {
	var out bytes.Buffer
	indicator := newDownloadProgress(&out, model.Go, "1.26.4")
	indicator.useAnimation(&out)
	indicator.Update(installer.Progress{Downloaded: 4096, Total: 8192})
	indicator.Verify(installer.Checksum{Algorithm: "sha256"})
	indicator.Finish()

	got := out.String()
	if !strings.Contains(got, "Downloading go 1.26.4") || !strings.Contains(got, "Verifying sha256 checksum") {
		t.Fatalf("progress = %q", got)
	}
	if !strings.Contains(got, "▌") && !strings.Contains(got, "░") {
		t.Fatalf("progress bar was not drawn:\n%s", got)
	}
}

func TestDownloadRetryBreaksTheStatusLine(t *testing.T) {
	var out bytes.Buffer
	indicator := newDownloadProgress(&out, model.Java, "21.0.2-tem")
	indicator.Update(installer.Progress{Downloaded: 10, Total: 0})
	indicator.Retry(2, 3, errString("connection reset"))

	got := out.String()
	if !strings.Contains(got, "Download interrupted; retrying java 21.0.2-tem (2/3): connection reset\n") {
		t.Fatalf("retry = %q", got)
	}
}

type errString string

func (e errString) Error() string { return string(e) }
