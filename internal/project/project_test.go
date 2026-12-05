package project

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Denxuan/sdk/internal/model"
)

func TestResolveMergesParentLocalFileAndChecksum(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "service")
	if err := os.MkdirAll(child, 0755); err != nil {
		t.Fatal(err)
	}
	parent := Empty()
	parent.Versions[model.Go] = "1.25.0"
	parent.Versions[model.Java] = "21.0.2-tem"
	parent.Environment["FOO"] = "parent"
	if err := Write(filepath.Join(root, FileName), parent); err != nil {
		t.Fatal(err)
	}
	local := Empty()
	local.Versions[model.Java] = "25.0.1-tem"
	local.Checksums[model.Java] = "sha256:0123456789abcdef0123456789abcdef"
	local.Environment["BAR"] = "child"
	if err := Write(filepath.Join(child, LocalFileName), local); err != nil {
		t.Fatal(err)
	}

	resolved, err := Resolve(child)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Config.Versions[model.Go] != "1.25.0" || resolved.Config.Versions[model.Java] != "25.0.1-tem" {
		t.Fatalf("versions = %#v", resolved.Config.Versions)
	}
	if resolved.Config.Environment["FOO"] != "parent" || resolved.Config.Environment["BAR"] != "child" {
		t.Fatalf("environment = %#v", resolved.Config.Environment)
	}
	if resolved.Config.Checksums[model.Java] != "sha256:0123456789abcdef0123456789abcdef" {
		t.Fatalf("checksum = %#v", resolved.Config.Checksums)
	}
	if _, ok := resolved.Config.Checksums[model.Go]; ok {
		t.Fatal("parent go checksum survived a child version override")
	}
}
