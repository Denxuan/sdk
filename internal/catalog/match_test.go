package catalog

import (
	"context"
	"testing"

	"github.com/Denxuan/sdk/internal/model"
)

func TestMatchVersionSelectsNewestReleaseOnALine(t *testing.T) {
	versions := []Version{
		{Number: "21.0.2-tem", LTS: true},
		{Number: "21.0.9-tem", LTS: true},
		{Number: "21.0.9-zulu", LTS: true},
		{Number: "25.0.1-tem"},
		{Number: "22.14.0", LTS: true},
		{Number: "22.11.0", LTS: true},
		{Number: "1.26.4"},
		{Number: "1.26.0"},
		{Number: "1.25.5"},
	}
	tests := []struct {
		tool  model.Tool
		query string
		want  string
	}{
		{model.Java, "21", "21.0.9-tem"},
		{model.Java, "21-zulu", "21.0.9-zulu"},
		{model.Java, "21.0.2", "21.0.2-tem"},
		{model.Java, "lts", "21.0.9-tem"},
		{model.NodeJS, "v22", "22.14.0"},
		{model.Go, "1.26", "1.26.4"},
		{model.Go, "1.26.4", "1.26.4"},
	}
	for _, test := range tests {
		got, ok := MatchVersion(test.tool, test.query, versions)
		if !ok || got != test.want {
			t.Errorf("MatchVersion(%s, %s) = %q, %t; want %s", test.tool, test.query, got, ok, test.want)
		}
	}
}

func TestPartialVersionQuery(t *testing.T) {
	if !PartialVersionQuery(model.Java, "21") || !PartialVersionQuery(model.Go, "1.26") || !PartialVersionQuery(model.NodeJS, "lts/*") {
		t.Fatal("short version lines were treated as exact releases")
	}
	if PartialVersionQuery(model.Java, "21.0.2") || PartialVersionQuery(model.Java, "21.0.2-tem") || PartialVersionQuery(model.Gradle, "8.10") || PartialVersionQuery(model.Rust, "nightly") {
		t.Fatal("exact versions were treated as version lines")
	}
}

func TestNormalizeVersion(t *testing.T) {
	if got := NormalizeVersion(model.Java, "21"); got != "21" {
		t.Fatalf("java line = %q", got)
	}
	if got := NormalizeVersion(model.Java, "21.0.2"); got != "21.0.2-tem" {
		t.Fatalf("java release = %q", got)
	}
	if got := NormalizeVersion(model.Java, "21.0.2-zulu"); got != "21.0.2-zulu" {
		t.Fatalf("zulu = %q", got)
	}
	if got := NormalizeVersion(model.NodeJS, "v22.14.0"); got != "22.14.0" {
		t.Fatalf("node = %q", got)
	}
}

func TestRustChannelsAreListed(t *testing.T) {
	versions, err := New().Versions(context.Background(), model.Rust)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, version := range versions {
		found[version.Number] = true
	}
	for _, channel := range []string{"stable", "beta", "nightly"} {
		if !found[channel] {
			t.Errorf("missing rust channel %s in %#v", channel, versions)
		}
	}
}

func TestPrereleaseVersionsStayVisibleWhenRequested(t *testing.T) {
	versions := []Version{{Number: "1.26.4"}, {Number: "1.27.0-rc.1"}}
	client := New()
	if got := client.finishVersions(versions); len(got) != 1 || got[0].Number != "1.26.4" {
		t.Fatalf("stable filter = %#v", got)
	}
	client.IncludePrerelease = true
	got := client.finishVersions(versions)
	if len(got) != 2 {
		t.Fatalf("prerelease filter = %#v", got)
	}
}
