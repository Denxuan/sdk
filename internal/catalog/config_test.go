package catalog

import (
	"testing"
)

func TestMirrorRewriteReplacesDownloadPrefix(t *testing.T) {
	config := FileConfig{Mirrors: map[string]string{"go": "https://mirrors.example/golang"}}
	rules, err := config.RewriteRules()
	if err != nil {
		t.Fatal(err)
	}
	client := New()
	client.Rewrites = rules
	got := client.downloadURL("https://go.dev/dl/go1.26.4.darwin-arm64.tar.gz")
	want := "https://mirrors.example/golang/go1.26.4.darwin-arm64.tar.gz"
	if got != want {
		t.Fatalf("download URL = %s", got)
	}
	if got := client.downloadURL("https://nodejs.org/dist/index.json"); got != "https://nodejs.org/dist/index.json" {
		t.Fatalf("unrelated URL was rewritten: %s", got)
	}
}

func TestUnknownMirrorIsRejected(t *testing.T) {
	if _, err := (FileConfig{Mirrors: map[string]string{"python": "https://example"}}).RewriteRules(); err == nil {
		t.Fatal("unknown mirror was accepted")
	}
}
