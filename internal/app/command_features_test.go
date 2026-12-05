package app

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Denxuan/sdk/internal/model"
	"github.com/Denxuan/sdk/internal/project"
	"github.com/Denxuan/sdk/internal/store"
)

func TestProjectEnvironmentSkipsMissingPinnedVersion(t *testing.T) {
	home := t.TempDir()
	goPath := filepath.Join(home, "tools", "go", "1.26.5")
	if err := os.MkdirAll(filepath.Join(goPath, "bin"), 0755); err != nil {
		t.Fatal(err)
	}
	stateStore := store.New(home)
	if err := stateStore.Save(model.State{
		Defaults: map[model.Tool]string{model.Go: "1.26.5"},
		Installed: map[model.Tool][]model.InstalledVersion{
			model.Go: {{Version: "1.26.5", Path: goPath}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := stateStore.SetCurrent(model.Go, goPath); err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, project.FileName), []byte("go=1.26.5\njava=21.0.2-tem\n"), 0644); err != nil {
		t.Fatal(err)
	}
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(directory); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(previous)
	t.Setenv("SDK_HOME", home)

	stderr, restore := captureStderr(t)
	defer restore()
	var out bytes.Buffer
	if err := Run(context.Background(), []string{"env", "--project"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), goPath) {
		t.Fatalf("environment dropped the installed tool:\n%s", out.String())
	}
	warning := stderr.String()
	if !strings.Contains(warning, "java 21.0.2-tem is pinned but not installed") {
		t.Fatalf("stderr = %q", warning)
	}
}

func TestExecUsesProjectEnvironment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell assertion runs on Unix")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh is unavailable")
	}
	home := t.TempDir()
	goPath := filepath.Join(home, "tools", "go", "1.25.0")
	stateStore := store.New(home)
	if err := stateStore.Save(model.State{
		Defaults:  map[model.Tool]string{model.Go: "1.26.5"},
		Installed: map[model.Tool][]model.InstalledVersion{model.Go: {{Version: "1.25.0", Path: goPath}}},
	}); err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, project.FileName), []byte("go=1.25.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(directory); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(previous)
	t.Setenv("SDK_HOME", home)

	var out bytes.Buffer
	if err := Run(context.Background(), []string{"exec", "--", "sh", "-c", "printf %s \"$GOROOT\""}, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != goPath {
		t.Fatalf("GOROOT = %q", out.String())
	}
}

func TestProjectImportReadsEcosystemFiles(t *testing.T) {
	directory := t.TempDir()
	files := map[string]string{
		".sdkmanrc": "java=21.0.2-amzn\nmaven=3.9.9\n",
		".nvmrc":    "v22.14.0\n",
		"go.mod":    "module example.com/demo\n\ngo 1.22.0\n\ntoolchain go1.26.4\n",
		filepath.Join("gradle", "wrapper", "gradle-wrapper.properties"): "distributionUrl=https\\://services.gradle.org/distributions/gradle-8.10.2-bin.zip\n",
	}
	for name, contents := range files {
		path := filepath.Join(directory, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
			t.Fatal(err)
		}
	}
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(directory); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(previous)

	var out bytes.Buffer
	if err := Run(context.Background(), []string{"project", "import"}, &out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(directory, project.FileName))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, expected := range []string{"java=21.0.2-corretto", "maven=3.9.9", "nodejs=22.14.0", "go=1.26.4", "gradle=8.10.2"} {
		if !strings.Contains(text, expected) {
			t.Errorf("project file missing %s:\n%s", expected, text)
		}
	}
}

func TestInstallFlagsAcceptDefaultWithoutPrompt(t *testing.T) {
	request, err := parseInstallArgs([]string{"go", "1.26", "--default", "--pre"})
	if err != nil {
		t.Fatal(err)
	}
	if request.tool != model.Go || request.version != "1.26" || request.choice != defaultYes || !request.includePrerelease {
		t.Fatalf("request = %+v", request)
	}
	if _, err := parseInstallArgs([]string{"go", "--default", "--no-default"}); err == nil {
		t.Fatal("conflicting default flags were accepted")
	}
}

func TestShellInitLooksUpSdkOnPath(t *testing.T) {
	script := zshScript("/tmp/sdk")
	if !strings.Contains(script, "whence -p sdk") || !strings.Contains(script, `"$(_sdk_executable)"`) {
		t.Fatalf("zsh init does not prefer PATH:\n%s", script)
	}
	if !strings.Contains(bashScript("/tmp/sdk"), "type -P sdk") {
		t.Fatal("bash init does not prefer PATH")
	}
	if !strings.Contains(powershellScript(`C:\sdk.exe`), "Get-Command sdk -CommandType Application") {
		t.Fatal("PowerShell init does not prefer PATH")
	}
	if !strings.Contains(fishScript("/tmp/sdk"), "env --fish --project") {
		t.Fatal("fish init does not refresh with fish syntax")
	}
}

func captureStderr(t *testing.T) (*bytes.Buffer, func()) {
	t.Helper()
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stderr
	os.Stderr = write
	buffer := &bytes.Buffer{}
	done := make(chan struct{})
	go func() {
		_, _ = buffer.ReadFrom(read)
		close(done)
	}()
	return buffer, func() {
		_ = write.Close()
		os.Stderr = previous
		<-done
		_ = read.Close()
	}
}
