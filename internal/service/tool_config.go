package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"github.com/Denxuan/sdk/internal/model"
)

func MigrateToolConfiguration(ctx context.Context, tool model.Tool, sourcePath, destinationPath string, out io.Writer) error {
	switch tool {
	case model.NodeJS:
		return migrateNodeGlobalPackages(ctx, sourcePath, destinationPath, out)
	case model.Maven:
		return migrateFiles(out, sourcePath, destinationPath, []string{
			filepath.Join("conf", "settings.xml"),
			filepath.Join("conf", "toolchains.xml"),
		})
	case model.Go:
		_, _ = fmt.Fprintln(out, "Go configuration is user-global and does not need migration.")
	case model.Java:
		_, _ = fmt.Fprintln(out, "Java truststore was kept from the new JDK; custom certificates are not overwritten automatically.")
	}
	return nil
}

func migrateFiles(out io.Writer, sourcePath, destinationPath string, relativePaths []string) error {
	for _, rel := range relativePaths {
		src, dst := filepath.Join(sourcePath, rel), filepath.Join(destinationPath, rel)
		if err := copyConfig(src, dst); err != nil {
			return fmt.Errorf("migrate %s: %w", rel, err)
		}
		if _, err := os.Stat(src); err == nil {
			fmt.Fprintf(out, "Migrated Maven configuration %s\n", filepath.ToSlash(rel))
		}
	}
	return nil
}
func copyConfig(src, dst string) error {
	for _, path := range []string{filepath.Dir(src), filepath.Dir(dst), src, dst} {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || ((path == src || path == dst) && !info.Mode().IsRegular()) {
			return fmt.Errorf("unsafe configuration path")
		}
	}
	data, err := os.ReadFile(src)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	previous, err := os.ReadFile(dst)
	if err == nil {
		if string(previous) == string(data) {
			return nil
		}
		if err = os.Link(dst, dst+".sdk-default"); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(dst), ".sdk-config-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(data)
	if err = errors.Join(err, temp.Close()); err != nil {
		return err
	}
	return os.Rename(temp.Name(), dst)
}

type npmGlobalPackage struct {
	Name    string
	Version string
}

func migrateNodeGlobalPackages(ctx context.Context, sourcePath, destinationPath string, out io.Writer) error {
	sourceNode, sourceNPMArgs := npmCommand(sourcePath)
	destinationNode, destinationNPMArgs := npmCommand(destinationPath)
	packages, err := listNPMGlobalPackages(ctx, sourceNode, append(sourceNPMArgs, "--prefix", sourcePath)...)
	if err != nil {
		_, _ = fmt.Fprintf(out, "Warning: could not list global npm packages from %s: %v\n", sourceNode, err)
		return err
	}
	if len(packages) == 0 {
		_, _ = fmt.Fprintln(out, "No third-party global npm packages to migrate.")
		return nil
	}
	var failures []error
	_, _ = fmt.Fprintf(out, "Migrating %d global npm package(s)...\n", len(packages))
	for _, pkg := range packages {
		if !validPackage.MatchString(pkg.Name) || !validVersion.MatchString(pkg.Version) {
			return fmt.Errorf("invalid npm package")
		}
		spec := npmPackageSpec(pkg)
		args := append(append([]string(nil), destinationNPMArgs...), "install", "--global", "--prefix", destinationPath, "--", spec)
		command := exec.CommandContext(ctx, destinationNode, args...)
		command.Env = append(os.Environ(), "PATH="+filepath.Dir(destinationNode)+string(os.PathListSeparator)+os.Getenv("PATH"))
		output, err := command.CombinedOutput()
		if err != nil {
			_, _ = fmt.Fprintf(out, "Warning: could not migrate %s: %v\n", spec, commandError(err, output))
			failures = append(failures, err)
			continue
		}
		_, _ = fmt.Fprintf(out, "Migrated %s\n", spec)
	}
	return errors.Join(failures...)
}

var validPackage = regexp.MustCompile(`^(@[A-Za-z0-9_][a-zA-Z0-9._-]*/)?[a-zA-Z0-9_][a-zA-Z0-9._-]*$`)
var validVersion = regexp.MustCompile(`^[0-9]+[.][0-9]+[.][0-9]+([-+][a-zA-Z0-9.+-]+)?$`)

func npmCommand(root string) (string, []string) {
	if runtime.GOOS == "windows" {
		return filepath.Join(root, "node.exe"), []string{filepath.Join(root, "node_modules", "npm", "bin", "npm-cli.js")}
	}
	return filepath.Join(root, "bin", "npm"), nil
}

func listNPMGlobalPackages(ctx context.Context, node string, npmArgs ...string) ([]npmGlobalPackage, error) {
	args := append(append([]string(nil), npmArgs...), "ls", "--global", "--depth=0", "--json")
	command := exec.CommandContext(ctx, node, args...)
	command.Env = append(os.Environ(), "PATH="+filepath.Dir(node)+string(os.PathListSeparator)+os.Getenv("PATH"))
	output, err := command.Output()
	if err != nil {
		return nil, commandError(err, output)
	}
	return parseNPMGlobalPackages(output)
}

func parseNPMGlobalPackages(data []byte) ([]npmGlobalPackage, error) {
	var response struct {
		Dependencies map[string]struct {
			Version string `json:"version"`
		} `json:"dependencies"`
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, fmt.Errorf("parse npm global package list: %w", err)
	}
	packages := make([]npmGlobalPackage, 0, len(response.Dependencies))
	for name, dependency := range response.Dependencies {
		if name == "npm" || name == "corepack" || dependency.Version == "" {
			continue
		}
		packages = append(packages, npmGlobalPackage{Name: name, Version: dependency.Version})
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].Name < packages[j].Name })
	return packages, nil
}

func npmPackageSpec(pkg npmGlobalPackage) string {
	return pkg.Name + "@" + pkg.Version
}

func commandError(err error, output []byte) error {
	message := strings.TrimSpace(string(output))
	if message == "" {
		return err
	}
	return fmt.Errorf("%w: %s", err, message)
}
