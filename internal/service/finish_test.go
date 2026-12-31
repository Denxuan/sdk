package service

import (
	"context"
	"github.com/Denxuan/sdk/internal/model"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func fixtureFinish(t *testing.T, tool model.Tool) (*Ops, string, string) {
	t.Helper()
	o := NewOps(t.TempDir(), io.Discard)
	state, err := o.Store.Load()
	if err != nil {
		t.Fatal(err)
	}
	var roots []string
	for _, v := range []string{"1.0.0", "2.0.0", "3.0.0"} {
		root := filepath.Join(o.Store.ToolsDir(), string(tool), v)
		roots = append(roots, root)
		for _, dir := range []string{"conf", "bin"} {
			if err = os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
				t.Fatal(err)
			}
		}
		if err = os.WriteFile(filepath.Join(BinPath(tool, root), ExecutableName(tool)), []byte("test"), 0755); err != nil {
			t.Fatal(err)
		}
		state.Installed[tool] = append(state.Installed[tool], model.InstalledVersion{Version: v, Managed: true, Path: root})
	}
	state.Defaults[tool] = "1.0.0"
	if err = o.Store.Save(state); err != nil {
		t.Fatal(err)
	}
	return o, roots[0], roots[1]
}
func TestFinishMaven(t *testing.T) {
	for _, conflict := range []bool{true, false} {
		o, src, dst := fixtureFinish(t, model.Maven)
		run := func(dry bool) error {
			_, err := o.FinishUpdate(context.Background(), model.Maven, "1.0.0", "2.0.0", true, true, dry)
			return err
		}
		for _, name := range []string{"settings.xml", "toolchains.xml"} {
			for dir, data := range map[string]string{src: "old", dst: "new"} {
				if err := os.WriteFile(filepath.Join(dir, "conf", name), []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
		backup := filepath.Join(dst, "conf", "settings.xml.sdk-default")
		if conflict {
			if err := os.WriteFile(backup, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := run(true); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(filepath.Join(dst, "conf", "settings.xml")); string(b) != "new" {
			t.Fatal("dry run wrote files")
		}
		err := run(false)
		state, e := o.Store.Load()
		if e != nil {
			t.Fatal(e)
		}
		_, stat := os.Stat(src)
		if conflict {
			if err == nil || stat != nil || state.Defaults[model.Maven] != "1.0.0" {
				t.Fatal("lost source after failure")
			}
			continue
		}
		if err != nil || !os.IsNotExist(stat) || len(state.Installed[model.Maven]) != 2 || state.Defaults[model.Maven] != "2.0.0" {
			t.Fatalf("%v %+v", err, state)
		}
		if data, _ := os.ReadFile(backup); string(data) != "new" {
			t.Fatal("backup")
		}
		if err := run(false); err == nil {
			t.Fatal("accepted stale default")
		}
	}
}
func TestFinishNode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX npm fixture")
	}
	for _, fail := range []bool{true, false} {
		o, src, dst := fixtureFinish(t, model.NodeJS)
		log := filepath.Join(t.TempDir(), "args")
		t.Setenv("TEST_LOG", log)
		script := "#!/bin/sh\necho \"$@\" >> \"$TEST_LOG\"\n"
		if fail {
			script += "exit 1\n"
		}
		for root, body := range map[string]string{src: "#!/bin/sh\necho '{\"dependencies\":{\"npm\":{\"version\":\"9.0.0\"},\"@scope/pkg\":{\"version\":\"1.2.3\"}}}'\n", dst: script} {
			if err := os.WriteFile(filepath.Join(root, "bin", "npm"), []byte(body), 0755); err != nil {
				t.Fatal(err)
			}
		}
		_, err := o.FinishUpdate(context.Background(), model.NodeJS, "1.0.0", "2.0.0", true, true, false)
		data, _ := os.ReadFile(log)
		if (err != nil) != fail || !strings.Contains(string(data), "--prefix "+dst+" -- @scope/pkg@1.2.3") || strings.Contains(string(data), "npm@") {
			t.Fatalf("%v %s", err, data)
		}
		if _, e := os.Stat(src); fail && e != nil {
			t.Fatal("deleted source")
		}
	}
}
