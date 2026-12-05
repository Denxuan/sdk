package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Denxuan/sdk/internal/model"
)

const (
	FileName      = ".sdk-version"
	LocalFileName = ".sdk-version.local"
)

// Config is one .sdk-version file.
type Config struct {
	Versions    map[model.Tool]string
	Checksums   map[model.Tool]string
	Environment map[string]string
}

func Empty() Config {
	return Config{
		Versions:    map[model.Tool]string{},
		Checksums:   map[model.Tool]string{},
		Environment: map[string]string{},
	}
}

// Resolved is the effective project configuration from the filesystem root
// down to a directory. A closer file overrides the same tool or variable.
// .sdk-version.local overrides .sdk-version in the same directory.
type Resolved struct {
	Found    bool
	Files    []string
	Config   Config
	Origins  map[model.Tool]string
	EnvFiles map[string]string
}

// Primary returns the closest .sdk-version file, or the closest local file
// when no shared project file is present.
func (r Resolved) Primary() string {
	for index := len(r.Files) - 1; index >= 0; index-- {
		if filepath.Base(r.Files[index]) == FileName {
			return r.Files[index]
		}
	}
	if len(r.Files) == 0 {
		return ""
	}
	return r.Files[len(r.Files)-1]
}

func Read(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	config := Empty()
	for lineNumber, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		parts := strings.SplitN(trimmed, "=", 2)
		if len(parts) != 2 {
			return Config{}, fmt.Errorf("parse %s line %d: expected tool=version, checksum.tool=algo:hex, or env.NAME=value", path, lineNumber+1)
		}
		key := strings.TrimSpace(parts[0])
		if strings.HasPrefix(key, "env.") {
			name := strings.TrimPrefix(key, "env.")
			if !ValidEnvironmentName(name) {
				return Config{}, fmt.Errorf("parse %s line %d: invalid environment variable name %q", path, lineNumber+1, name)
			}
			if _, duplicate := config.Environment[name]; duplicate {
				return Config{}, fmt.Errorf("parse %s line %d: duplicate environment variable %s", path, lineNumber+1, name)
			}
			valueIndex := strings.Index(line, "=")
			value := line[valueIndex+1:]
			if strings.ContainsAny(value, "\r\n\x00") {
				return Config{}, fmt.Errorf("parse %s line %d: environment values must be single-line text", path, lineNumber+1)
			}
			config.Environment[name] = value
			continue
		}
		if strings.HasPrefix(key, "checksum.") {
			tool, err := parseTool(strings.TrimPrefix(key, "checksum."))
			if err != nil {
				return Config{}, fmt.Errorf("parse %s line %d: %w", path, lineNumber+1, err)
			}
			checksum := strings.TrimSpace(parts[1])
			if err := ValidateChecksum(checksum); err != nil {
				return Config{}, fmt.Errorf("parse %s line %d: %w", path, lineNumber+1, err)
			}
			if _, duplicate := config.Checksums[tool]; duplicate {
				return Config{}, fmt.Errorf("parse %s line %d: duplicate checksum for %s", path, lineNumber+1, tool)
			}
			config.Checksums[tool] = NormalizeChecksum(checksum)
			continue
		}
		if strings.TrimSpace(parts[1]) == "" {
			return Config{}, fmt.Errorf("parse %s line %d: expected tool=version", path, lineNumber+1)
		}
		tool, err := parseTool(key)
		if err != nil {
			return Config{}, fmt.Errorf("parse %s line %d: %w", path, lineNumber+1, err)
		}
		if _, duplicate := config.Versions[tool]; duplicate {
			return Config{}, fmt.Errorf("parse %s line %d: duplicate %s", path, lineNumber+1, tool)
		}
		config.Versions[tool] = strings.TrimSpace(parts[1])
	}
	return config, nil
}

func Write(path string, config Config) error {
	if config.Versions == nil {
		config.Versions = map[model.Tool]string{}
	}
	if config.Checksums == nil {
		config.Checksums = map[model.Tool]string{}
	}
	if config.Environment == nil {
		config.Environment = map[string]string{}
	}
	tools := make([]string, 0, len(config.Versions))
	for tool := range config.Versions {
		tools = append(tools, string(tool))
	}
	sort.Strings(tools)
	lines := make([]string, 0, len(tools)+len(config.Checksums)+len(config.Environment))
	for _, name := range tools {
		lines = append(lines, fmt.Sprintf("%s=%s", name, config.Versions[model.Tool(name)]))
	}
	checksumTools := make([]string, 0, len(config.Checksums))
	for tool := range config.Checksums {
		checksumTools = append(checksumTools, string(tool))
	}
	sort.Strings(checksumTools)
	for _, name := range checksumTools {
		lines = append(lines, fmt.Sprintf("checksum.%s=%s", name, config.Checksums[model.Tool(name)]))
	}
	for _, name := range sortedKeys(config.Environment) {
		lines = append(lines, fmt.Sprintf("env.%s=%s", name, config.Environment[name]))
	}
	body := "\n"
	if len(lines) > 0 {
		body = strings.Join(lines, "\n") + "\n"
	}
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		return fmt.Errorf("write project file: %w", err)
	}
	return nil
}

// Resolve merges every project file from the filesystem root through directory.
func Resolve(directory string) (Resolved, error) {
	directory, err := filepath.Abs(directory)
	if err != nil {
		return Resolved{}, err
	}
	var chain []string
	for {
		chain = append(chain, directory)
		parent := filepath.Dir(directory)
		if parent == directory {
			break
		}
		directory = parent
	}
	resolved := Resolved{
		Config:   Empty(),
		Origins:  map[model.Tool]string{},
		EnvFiles: map[string]string{},
	}
	for index := len(chain) - 1; index >= 0; index-- {
		for _, name := range []string{FileName, LocalFileName} {
			path := filepath.Join(chain[index], name)
			config, err := Read(path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return Resolved{}, err
			}
			overlay(&resolved, path, config)
		}
	}
	resolved.Found = len(resolved.Files) > 0
	return resolved, nil
}

func overlay(resolved *Resolved, path string, config Config) {
	resolved.Files = append(resolved.Files, path)
	for tool, version := range config.Versions {
		resolved.Config.Versions[tool] = version
		resolved.Origins[tool] = path
		if _, ok := config.Checksums[tool]; !ok {
			delete(resolved.Config.Checksums, tool)
		}
	}
	for tool, checksum := range config.Checksums {
		resolved.Config.Checksums[tool] = checksum
	}
	for name, value := range config.Environment {
		resolved.Config.Environment[name] = value
		resolved.EnvFiles[name] = path
	}
}

func ValidateChecksum(value string) error {
	algorithm, hex, ok := strings.Cut(value, ":")
	if !ok || !validChecksumAlgorithm(algorithm) || !validHex(hex) {
		return fmt.Errorf("checksum must look like sha256:<hex> or sha512:<hex>")
	}
	return nil
}

func NormalizeChecksum(value string) string {
	algorithm, hex, _ := strings.Cut(value, ":")
	return strings.ToLower(algorithm) + ":" + strings.ToLower(hex)
}

func validChecksumAlgorithm(algorithm string) bool {
	switch strings.ToLower(algorithm) {
	case "sha256", "sha512":
		return true
	default:
		return false
	}
}

func validHex(value string) bool {
	if len(value) < 32 || len(value)%2 != 0 {
		return false
	}
	for _, char := range value {
		switch {
		case char >= '0' && char <= '9':
		case char >= 'a' && char <= 'f':
		case char >= 'A' && char <= 'F':
		default:
			return false
		}
	}
	return true
}

func ValidEnvironmentName(name string) bool {
	if name == "" || strings.EqualFold(name, "SDK_HOME") || strings.EqualFold(name, "SDK_PROJECT_ENV_VARS") {
		return false
	}
	for index, char := range name {
		if char == '_' || char >= 'A' && char <= 'Z' || char >= 'a' && char <= 'z' || index > 0 && char >= '0' && char <= '9' {
			continue
		}
		return false
	}
	return true
}

func sortedKeys(values map[string]string) []string {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func parseTool(value string) (model.Tool, error) {
	tool := model.Tool(strings.ToLower(strings.TrimSpace(value)))
	if !tool.Valid() {
		return "", fmt.Errorf("unsupported tool %q", value)
	}
	return tool, nil
}
