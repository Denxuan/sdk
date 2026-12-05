package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"strconv"
	"strings"

	"github.com/Denxuan/sdk/internal/installer"
)

const adoptiumReleasesURL = "https://api.adoptium.net/v3/info/available_releases"
const foojayPackagesURL = "https://api.foojay.io/disco/v3.0/packages"

type javaVendor struct {
	suffix       string
	distribution string
	javafx       bool
	title        string
}

func javaVendors() []javaVendor {
	return []javaVendor{
		{suffix: "-zulu", distribution: "zulu", javafx: true, title: "Azul Zulu Java"},
		{suffix: "-corretto", distribution: "corretto", title: "Amazon Corretto"},
		{suffix: "-graal", distribution: "graalvm", title: "GraalVM"},
		{suffix: "-liberica", distribution: "liberica", title: "BellSoft Liberica"},
		{suffix: "-ms", distribution: "microsoft", title: "Microsoft Build of OpenJDK"},
		{suffix: "-semeru", distribution: "semeru", title: "IBM Semeru"},
	}
}

func javaVendorBySuffix(suffix string) (javaVendor, bool) {
	for _, vendor := range javaVendors() {
		if vendor.suffix == suffix {
			return vendor, true
		}
	}
	return javaVendor{}, false
}

func JavaVendorTitle(version string) string {
	suffix, _ := SplitJavaVendor(version)
	if vendor, ok := javaVendorBySuffix(suffix); ok {
		return vendor.title
	}
	return "Eclipse Temurin Java"
}

func (c *Client) javaVersions(ctx context.Context) ([]Version, error) {
	var response struct {
		AvailableReleases []int `json:"available_releases"`
		AvailableLTS      []int `json:"available_lts_releases"`
		TipVersion        int   `json:"tip_version"`
	}
	if err := c.getJSON(ctx, adoptiumReleasesURL, &response); err != nil {
		return nil, err
	}
	ltsFeatures := make(map[int]bool, len(response.AvailableLTS))
	for _, featureVersion := range response.AvailableLTS {
		ltsFeatures[featureVersion] = true
	}
	versions := make([]Version, 0, len(response.AvailableReleases))
	for _, release := range response.AvailableReleases {
		version, err := c.javaLatestVersion(ctx, release, "ga")
		if err != nil {
			return nil, err
		}
		if version == "" {
			continue
		}
		versions = append(versions, Version{Number: version + "-tem", LTS: ltsFeatures[release]})
	}
	if c.IncludePrerelease && response.TipVersion > 0 {
		if version, err := c.javaLatestVersion(ctx, response.TipVersion, "ea"); err == nil && version != "" {
			versions = append(versions, Version{Number: version + "-tem"})
		}
	}
	for _, vendor := range javaVendors() {
		extra, err := c.javaFoojayVersions(ctx, vendor)
		if err != nil {
			continue
		}
		versions = append(versions, extra...)
	}
	return c.finishVersions(versions), nil
}

type zuluPackage struct {
	ID             string `json:"id"`
	JavaVersion    string `json:"java_version"`
	TermOfSupport  string `json:"term_of_support"`
	DirectDownload string `json:"direct_download_uri"`
	PackageInfoURI string `json:"pkg_info_uri"`
	Links          struct {
		PackageInfo string `json:"pkg_info_uri"`
	} `json:"links"`
}

func (c *Client) javaFoojayPackages(ctx context.Context, vendor javaVendor) ([]zuluPackage, error) {
	osName, architecture, err := foojayPlatform()
	if err != nil {
		return nil, err
	}
	javafx := "false"
	if vendor.javafx {
		javafx = "true"
	}
	query := url.Values{
		"distribution":     {vendor.distribution},
		"architecture":     {architecture},
		"operating_system": {osName},
		"package_type":     {"jdk"},
		"javafx_bundled":   {javafx},
		"archive_type":     {"zip"},
		"latest":           {"available"},
		"limit":            {"100"},
	}
	if !c.IncludePrerelease {
		query.Set("release_status", "ga")
	}
	var response struct {
		Result []zuluPackage `json:"result"`
	}
	if err := c.getJSON(ctx, foojayPackagesURL+"?"+query.Encode(), &response); err != nil {
		return nil, err
	}
	return response.Result, nil
}

func (c *Client) javaFoojayVersions(ctx context.Context, vendor javaVendor) ([]Version, error) {
	packages, err := c.javaFoojayPackages(ctx, vendor)
	if err != nil {
		return nil, err
	}
	versions := make([]Version, 0, len(packages))
	for _, item := range packages {
		version := strings.SplitN(item.JavaVersion, "+", 2)[0]
		if version == "" {
			continue
		}
		versions = append(versions, Version{Number: version + vendor.suffix, LTS: item.TermOfSupport == "lts"})
	}
	return versions, nil
}

func (c *Client) javaLatestVersion(ctx context.Context, featureVersion int, releaseType string) (string, error) {
	osName, architecture, err := javaPlatform()
	if err != nil {
		return "", err
	}
	var response []struct {
		VersionData struct {
			Semver string `json:"semver"`
		} `json:"version_data"`
	}
	if err := c.getJSON(ctx, javaAssetsURL(featureVersion, osName, architecture, releaseType), &response); err != nil {
		var statusError *StatusError
		if errors.As(err, &statusError) && statusError.StatusCode == 404 {
			return "", nil
		}
		return "", err
	}
	if len(response) == 0 || response[0].VersionData.Semver == "" {
		return "", fmt.Errorf("no Java %d release is available for %s/%s", featureVersion, osName, architecture)
	}
	return strings.SplitN(response[0].VersionData.Semver, "+", 2)[0], nil
}

func javaAssetsURL(featureVersion int, osName, architecture, releaseType string) string {
	return javaAssetsURLWithPageSize(featureVersion, osName, architecture, releaseType, 1)
}

func javaAssetsURLWithPageSize(featureVersion int, osName, architecture, releaseType string, pageSize int) string {
	if releaseType == "" {
		releaseType = "ga"
	}
	query := url.Values{
		"architecture": {architecture},
		"image_type":   {"jdk"},
		"jvm_impl":     {"hotspot"},
		"os":           {osName},
		"page_size":    {fmt.Sprintf("%d", pageSize)},
		"sort_order":   {"DESC"},
		"vendor":       {"eclipse"},
	}
	return fmt.Sprintf("https://api.adoptium.net/v3/assets/feature_releases/%d/%s?%s", featureVersion, releaseType, query.Encode())
}

func (c *Client) javaArtifact(ctx context.Context, version string) (Artifact, error) {
	suffix, numeric := SplitJavaVendor(version)
	if vendor, ok := javaVendorBySuffix(suffix); ok {
		return c.javaFoojayArtifact(ctx, numeric, vendor)
	}
	version = numeric
	releaseType := "ga"
	if strings.Contains(strings.ToLower(version), "ea") {
		releaseType = "ea"
	}
	osName, architecture, err := javaPlatform()
	if err != nil {
		return Artifact{}, err
	}
	featureVersion := strings.SplitN(version, ".", 2)[0]
	feature, err := strconv.Atoi(featureVersion)
	if err != nil {
		return Artifact{}, fmt.Errorf("parse Java feature version %q: %w", featureVersion, err)
	}
	var response []struct {
		Binaries []struct {
			Package struct {
				Link     string `json:"link"`
				Checksum string `json:"checksum"`
			} `json:"package"`
		} `json:"binaries"`
		Binary struct {
			Package struct {
				Link     string `json:"link"`
				Checksum string `json:"checksum"`
			} `json:"package"`
		} `json:"binary"`
		VersionData struct {
			Semver string `json:"semver"`
		} `json:"version_data"`
	}
	if err := c.getJSON(ctx, javaAssetsURLWithPageSize(feature, osName, architecture, releaseType, 100), &response); err != nil {
		return Artifact{}, err
	}
	for _, release := range response {
		releaseVersion := strings.SplitN(release.VersionData.Semver, "+", 2)[0]
		if releaseVersion != version {
			continue
		}
		for _, binary := range release.Binaries {
			if binary.Package.Link != "" && binary.Package.Checksum != "" {
				return Artifact{URL: c.downloadURL(binary.Package.Link), Checksum: installer.Checksum{Algorithm: "sha256", Value: binary.Package.Checksum}}, nil
			}
		}
		if release.Binary.Package.Link != "" && release.Binary.Package.Checksum != "" {
			return Artifact{URL: c.downloadURL(release.Binary.Package.Link), Checksum: installer.Checksum{Algorithm: "sha256", Value: release.Binary.Package.Checksum}}, nil
		}
	}
	return Artifact{}, fmt.Errorf("no Java archive with checksum for %s/%s %s", osName, architecture, version)
}

func (c *Client) javaFoojayArtifact(ctx context.Context, version string, vendor javaVendor) (Artifact, error) {
	packages, err := c.javaFoojayPackages(ctx, vendor)
	if err != nil {
		return Artifact{}, err
	}
	for _, item := range packages {
		if strings.SplitN(item.JavaVersion, "+", 2)[0] != version {
			continue
		}
		infoURL := item.PackageInfoURI
		if infoURL == "" {
			infoURL = item.Links.PackageInfo
		}
		if infoURL == "" {
			continue
		}
		var details struct {
			Result []struct {
				DirectDownload string `json:"direct_download_uri"`
				Checksum       string `json:"checksum"`
				ChecksumType   string `json:"checksum_type"`
			} `json:"result"`
		}
		if err := c.getJSON(ctx, infoURL, &details); err != nil {
			return Artifact{}, err
		}
		if len(details.Result) > 0 && details.Result[0].DirectDownload != "" && details.Result[0].Checksum != "" {
			algorithm := details.Result[0].ChecksumType
			if algorithm == "" {
				algorithm = "sha256"
			}
			return Artifact{URL: c.downloadURL(details.Result[0].DirectDownload), Checksum: installer.Checksum{Algorithm: algorithm, Value: details.Result[0].Checksum}}, nil
		}
	}
	return Artifact{}, fmt.Errorf("no %s archive with checksum for %s", vendor.title, version)
}

func foojayPlatform() (string, string, error) {
	osName, supported := map[string]string{"darwin": "macos", "linux": "linux", "windows": "windows"}[runtime.GOOS]
	if !supported {
		return "", "", fmt.Errorf("Zulu Java is not supported on %s", runtime.GOOS)
	}
	architecture := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	if architecture == "" {
		return "", "", fmt.Errorf("Zulu Java is not supported on %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	return osName, architecture, nil
}

func javaPlatform() (string, string, error) {
	osName, supported := map[string]string{"darwin": "mac", "linux": "linux", "windows": "windows"}[runtime.GOOS]
	if !supported {
		return "", "", fmt.Errorf("java is not supported on %s", runtime.GOOS)
	}
	architecture := runtime.GOARCH
	if architecture == "arm64" {
		architecture = "aarch64"
	}
	return osName, architecture, nil
}
