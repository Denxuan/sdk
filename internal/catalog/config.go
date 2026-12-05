package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Rewrite replaces a download URL prefix. The catalog index stays on the
// official host; only archive and checksum URLs pass through RewriteRules.
type Rewrite struct {
	Prefix  string `json:"prefix"`
	Replace string `json:"replace"`
}

// FileConfig is $SDK_HOME/config.json.
type FileConfig struct {
	Mirrors  map[string]string `json:"mirrors,omitempty"`
	Rewrites []Rewrite         `json:"rewrites,omitempty"`
}

var mirrorPrefixes = map[string]string{
	"go":           "https://go.dev/dl/",
	"nodejs":       "https://nodejs.org/dist/",
	"maven":        "https://repo.maven.apache.org/maven2/",
	"mavenArchive": "https://archive.apache.org/dist/maven/",
	"gradle":       "https://services.gradle.org/distributions/",
	"mvnd":         "https://dlcdn.apache.org/maven/mvnd/",
	"github":       "https://github.com/",
}

// LoadConfig reads a mirror configuration. A missing file is an empty config.
func LoadConfig(path string) (FileConfig, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return FileConfig{}, nil
	}
	if err != nil {
		return FileConfig{}, fmt.Errorf("read SDK config: %w", err)
	}
	var config FileConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return FileConfig{}, fmt.Errorf("parse SDK config: %w", err)
	}
	if _, err := config.RewriteRules(); err != nil {
		return FileConfig{}, err
	}
	return config, nil
}

// RewriteRules expands convenience mirror keys and explicit rewrites.
// Longer prefixes are applied first.
func (c FileConfig) RewriteRules() ([]Rewrite, error) {
	rules := make([]Rewrite, 0, len(c.Mirrors)+len(c.Rewrites))
	keys := make([]string, 0, len(c.Mirrors))
	for key := range c.Mirrors {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		prefix, ok := mirrorPrefixes[key]
		if !ok {
			return nil, fmt.Errorf("unknown mirror %q; supported: %s", key, supportedMirrors())
		}
		replacement := strings.TrimSpace(c.Mirrors[key])
		if replacement == "" {
			return nil, fmt.Errorf("mirror %q is empty", key)
		}
		if !strings.HasSuffix(replacement, "/") {
			replacement += "/"
		}
		rules = append(rules, Rewrite{Prefix: prefix, Replace: replacement})
	}
	for _, rule := range c.Rewrites {
		if strings.TrimSpace(rule.Prefix) == "" || strings.TrimSpace(rule.Replace) == "" {
			return nil, errors.New("rewrite prefix and replace must both be set")
		}
		rules = append(rules, rule)
	}
	sort.SliceStable(rules, func(i, j int) bool { return len(rules[i].Prefix) > len(rules[j].Prefix) })
	return rules, nil
}

func supportedMirrors() string {
	keys := make([]string, 0, len(mirrorPrefixes))
	for key := range mirrorPrefixes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return strings.Join(keys, ", ")
}

func (c *Client) downloadURL(raw string) string {
	for _, rule := range c.Rewrites {
		if rule.Prefix != "" && strings.HasPrefix(raw, rule.Prefix) {
			return rule.Replace + strings.TrimPrefix(raw, rule.Prefix)
		}
	}
	return raw
}

// NewConfigured loads $SDK_HOME/config.json and points the version cache at
// the SDK home. includePrerelease uses a separate cache file.
func NewConfigured(home string, includePrerelease bool) (*Client, error) {
	client := NewWithCache(filepath.Join(home, "cache", "catalog"))
	client.IncludePrerelease = includePrerelease
	config, err := LoadConfig(filepath.Join(home, "config.json"))
	if err != nil {
		return nil, err
	}
	rules, err := config.RewriteRules()
	if err != nil {
		return nil, err
	}
	client.Rewrites = rules
	return client, nil
}
