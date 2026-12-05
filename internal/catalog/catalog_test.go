package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Denxuan/sdk/internal/model"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func TestVersionsUsesCacheWhenNetworkIsUnavailable(t *testing.T) {
	client := NewWithCache(t.TempDir())
	client.HTTP = &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`[{"version":"go1.26.4"}]`)), Header: make(http.Header)}, nil
	})}
	want := []Version{{Number: "1.26.4"}}
	got, err := client.Versions(context.Background(), model.Go)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("first Versions() = %#v, %v", got, err)
	}
	client.HTTP = &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("network unavailable")
	})}
	got, err = client.Versions(context.Background(), model.Go)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("cached Versions() = %#v, %v", got, err)
	}
}

func TestVersionsFallsBackToStaleCacheWhenNetworkIsUnavailable(t *testing.T) {
	directory := t.TempDir()
	client := NewWithCache(directory)
	want := []Version{{Number: "1.26.4"}}
	data, err := json.Marshal(versionCache{FetchedAt: time.Now().Add(-2 * time.Hour), Versions: want})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "go.json"), data, 0644); err != nil {
		t.Fatal(err)
	}
	client.HTTP = &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("network unavailable")
	})}
	got, err := client.Versions(context.Background(), model.Go)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("stale cached Versions() = %#v, %v", got, err)
	}
}

func TestRefreshVersionsBypassesAndReplacesCache(t *testing.T) {
	directory := t.TempDir()
	client := NewWithCache(directory)
	old := []Version{{Number: "1.26.3"}}
	if err := client.writeVersionsCache(model.Go, old); err != nil {
		t.Fatal(err)
	}
	client.HTTP = &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`[{"version":"go1.26.4"}]`)), Header: make(http.Header)}, nil
	})}
	want := []Version{{Number: "1.26.4"}}
	got, err := client.RefreshVersions(context.Background(), model.Go)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("RefreshVersions() = %#v, %v", got, err)
	}
	reader := NewWithCache(directory)
	got, err = reader.Versions(context.Background(), model.Go)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("cached Versions() after refresh = %#v, %v", got, err)
	}
}

func TestUniqueSortsReleaseVersionsNumerically(t *testing.T) {
	got := unique([]string{"3.9.2", "3.9.16", "26", "8", "21", "3.9.16"})
	want := []string{"26", "21", "8", "3.9.16", "3.9.2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unique() = %v, want %v", got, want)
	}
}

func TestStableVersionPrecedesPrerelease(t *testing.T) {
	if versionCompare("4.0.0", "4.0.0-rc-1") <= 0 {
		t.Fatal("stable release did not sort before its release candidate")
	}
}

func TestUniqueExcludesPrereleaseVersions(t *testing.T) {
	got := unique([]string{"4.0.0", "4.0.0-rc-1", "4.0.0-M1", "4.0.0-beta-1", "3.9.16"})
	want := []string{"4.0.0", "3.9.16"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unique() = %v, want %v", got, want)
	}
}

func TestJavaAssetsURLRequestsOneLatestRelease(t *testing.T) {
	got := javaAssetsURL(26, "mac", "aarch64", "ga")
	for _, expected := range []string{"feature_releases/26/ga", "architecture=aarch64", "page_size=1", "sort_order=DESC"} {
		if !strings.Contains(got, expected) {
			t.Errorf("URL does not contain %q: %s", expected, got)
		}
	}
}

func TestStatusErrorIncludesServerStatus(t *testing.T) {
	err := (&StatusError{URL: "https://example.test", StatusCode: 404, Status: "404 Not Found"}).Error()
	if !strings.Contains(err, "404 Not Found") {
		t.Fatalf("error = %q", err)
	}
}

func TestManifestChecksumFindsRequestedNodeArchive(t *testing.T) {
	manifest := "abc123  node-v24.0.0-darwin-arm64.tar.gz\n" +
		"def456  node-v24.0.0-linux-x64.tar.gz\n"
	checksum, found := manifestChecksum(manifest, "node-v24.0.0-darwin-arm64.tar.gz")
	if !found || checksum != "abc123" {
		t.Fatalf("manifest checksum = %q, found = %t", checksum, found)
	}
}

func TestMvndReleasePatternFindsStableDirectories(t *testing.T) {
	index := `href="1.0.6/" href="1.0.6-RC1/" href="0.9.0/"`
	matches := mvndReleasePattern.FindAllStringSubmatch(index, -1)
	if len(matches) != 3 || matches[0][1] != "1.0.6" {
		t.Fatalf("mvnd release matches = %#v", matches)
	}
	versions := stableVersions([]string{matches[0][1], matches[1][1], matches[2][1]})
	if len(versions) != 2 || versions[0].Number != "1.0.6" {
		t.Fatalf("mvnd stable versions = %#v", versions)
	}
}

func TestGradleReleasesIgnorePreviewBuilds(t *testing.T) {
	releases := []gradleRelease{
		{Version: "9.0.0", Final: true, DownloadURL: "https://example.test/gradle-9.0.0-bin.zip", Checksum: "abc"},
		{Version: "9.1.0-rc-1", Final: false, DownloadURL: "https://example.test/rc.zip", Checksum: "def"},
		{Version: "9.2.0-20260818000000+0000", Final: false, Snapshot: true},
	}
	versions := make([]string, 0, len(releases))
	for _, release := range releases {
		if release.Final && !release.Snapshot && !release.Nightly {
			versions = append(versions, release.Version)
		}
	}
	if got := stableVersions(versions); len(got) != 1 || got[0].Number != "9.0.0" {
		t.Fatalf("gradle stable versions = %#v", got)
	}
}
