package catalog

import (
	"sort"
	"strings"

	"github.com/Denxuan/sdk/internal/model"
)

// JavaVendorSuffixes are the version suffixes sdk uses for JDK builds.
func JavaVendorSuffixes() []string {
	return []string{"-tem", "-zulu", "-corretto", "-graal", "-liberica", "-ms", "-semeru"}
}

// SplitJavaVendor separates a known vendor suffix from the numeric version.
// Unknown suffixes stay on the numeric return so early-access versions pass through.
func SplitJavaVendor(version string) (suffix, numeric string) {
	for _, item := range JavaVendorSuffixes() {
		if strings.HasSuffix(version, item) {
			return item, strings.TrimSuffix(version, item)
		}
	}
	return "", version
}

// NormalizeVersion trims source prefixes and appends -tem to a full Java
// version that does not already name a vendor.
func NormalizeVersion(tool model.Tool, version string) string {
	version = strings.TrimSpace(version)
	if tool == model.NodeJS {
		version = strings.TrimPrefix(version, "v")
	}
	if tool == model.Go {
		version = strings.TrimPrefix(version, "go")
	}
	if tool != model.Java {
		return version
	}
	suffix, numeric := SplitJavaVendor(version)
	if suffix != "" {
		return numeric + suffix
	}
	if strings.Contains(version, "-") {
		return version
	}
	if len(numericParts(numeric)) >= 3 {
		return version + "-tem"
	}
	return version
}

// PartialVersionQuery reports whether query names a release line rather than
// one exact archive. Exact versions are passed through to the download step.
func PartialVersionQuery(tool model.Tool, query string) bool {
	query = strings.TrimSpace(query)
	if tool == model.NodeJS {
		query = strings.TrimPrefix(query, "v")
	}
	if tool == model.Rust || query == "" {
		return false
	}
	if query == "lts" || strings.HasPrefix(query, "lts/") {
		return true
	}
	numeric := query
	if tool == model.Java {
		_, numeric = SplitJavaVendor(query)
	}
	parts := numericParts(numeric)
	if len(parts) == 0 {
		return false
	}
	minimum := 3
	switch tool {
	case model.Gradle, model.Maven, model.MVND:
		minimum = 2
	}
	return len(parts) < minimum
}

// MatchVersion selects an exact release or the newest release on a version line.
func MatchVersion(tool model.Tool, query string, versions []Version) (string, bool) {
	query = strings.TrimSpace(query)
	if tool == model.NodeJS {
		query = strings.TrimPrefix(query, "v")
	}
	if query == "" {
		return "", false
	}
	if query == "lts" || strings.HasPrefix(query, "lts/") {
		return newest(filterLTS(tool, versions))
	}
	for _, version := range versions {
		if version.Number == query {
			return version.Number, true
		}
	}
	suffix, numeric := SplitJavaVendor(query)
	if tool != model.Java {
		suffix = ""
		numeric = query
	} else if suffix == "" {
		for _, version := range versions {
			if version.Number == query+"-tem" {
				return version.Number, true
			}
		}
	}
	var matches []Version
	for _, version := range versions {
		candidate := version.Number
		if tool == model.Java {
			candidateSuffix, candidateNumeric := SplitJavaVendor(version.Number)
			if suffix == "" && candidateSuffix != "-tem" {
				continue
			}
			if suffix != "" && candidateSuffix != suffix {
				continue
			}
			candidate = candidateNumeric
		}
		if properPrefix(candidate, numeric) {
			matches = append(matches, version)
		}
	}
	return newest(matches)
}

// PreferredVersion chooses the version sdk installs when the user omits one.
func PreferredVersion(versions []Version) string {
	for _, version := range versions {
		if version.LTS && strings.HasSuffix(version.Number, "-tem") {
			return version.Number
		}
	}
	for _, version := range versions {
		if version.LTS {
			return version.Number
		}
	}
	if len(versions) > 0 {
		return versions[0].Number
	}
	return ""
}

func filterLTS(tool model.Tool, versions []Version) []Version {
	var matches []Version
	for _, version := range versions {
		if !version.LTS {
			continue
		}
		if tool == model.Java && !strings.HasSuffix(version.Number, "-tem") {
			continue
		}
		matches = append(matches, version)
	}
	return matches
}

func newest(versions []Version) (string, bool) {
	if len(versions) == 0 {
		return "", false
	}
	sort.Slice(versions, func(i, j int) bool {
		return CompareVersions(versions[i].Number, versions[j].Number) > 0
	})
	return versions[0].Number, true
}

func properPrefix(version, query string) bool {
	versionParts := numericParts(version)
	queryParts := numericParts(query)
	if len(queryParts) == 0 || len(queryParts) >= len(versionParts) {
		return false
	}
	for index, part := range queryParts {
		if part != versionParts[index] {
			return false
		}
	}
	return true
}

func numericParts(version string) []string {
	if version == "" {
		return nil
	}
	parts := strings.Split(version, ".")
	for _, part := range parts {
		if part == "" {
			return nil
		}
		for _, char := range part {
			if char < '0' || char > '9' {
				return nil
			}
		}
	}
	return parts
}
