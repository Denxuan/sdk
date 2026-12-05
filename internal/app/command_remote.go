package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/Denxuan/sdk/internal/catalog"
	"github.com/Denxuan/sdk/internal/model"
	"github.com/Denxuan/sdk/internal/store"
)

const remoteColumnWidth = 20

func remote(ctx context.Context, stateStore *store.Store, args []string, out io.Writer) error {
	var refresh, includePre bool
	var toolName string
	for _, arg := range args {
		switch arg {
		case "--refresh":
			refresh = true
		case "--pre":
			includePre = true
		default:
			if strings.HasPrefix(arg, "-") || toolName != "" {
				return errors.New("usage: sdk remote <tool> [--refresh] [--pre]")
			}
			toolName = arg
		}
	}
	if toolName == "" {
		return errors.New("usage: sdk remote <tool> [--refresh] [--pre]")
	}
	tool, err := parseTool(toolName)
	if err != nil {
		return err
	}
	client, err := catalog.NewConfigured(stateStore.Home, includePre)
	if err != nil {
		return err
	}
	var versions []catalog.Version
	if refresh {
		versions, err = client.RefreshVersions(ctx, tool)
	} else {
		versions, err = client.Versions(ctx, tool)
	}
	if err != nil {
		return err
	}
	state, err := stateStore.Load()
	if err != nil {
		return err
	}
	formatRemoteVersions(out, tool, versions, state)
	return nil
}

func formatRemoteVersions(out io.Writer, tool model.Tool, versions []catalog.Version, state model.State) {
	if tool == model.Java {
		formatJavaRemoteVersions(out, versions, state)
		return
	}
	printRemoteHeader(out, tool)
	printRemoteVersionRows(out, tool, versions, state)
	printRemoteLegend(out)
}

func formatJavaRemoteVersions(out io.Writer, versions []catalog.Version, state model.State) {
	groups := []string{"Eclipse Temurin Java"}
	grouped := map[string][]catalog.Version{"Eclipse Temurin Java": nil}
	for _, version := range versions {
		title := catalog.JavaVendorTitle(version.Number)
		if _, ok := grouped[title]; !ok {
			groups = append(groups, title)
		}
		grouped[title] = append(grouped[title], version)
	}
	for _, title := range groups {
		if len(grouped[title]) == 0 {
			continue
		}
		printRemoteHeaderName(out, title)
		printRemoteVersionRows(out, model.Java, grouped[title], state)
	}
	printRemoteLegend(out)
}

func printRemoteVersionRows(out io.Writer, tool model.Tool, versions []catalog.Version, state model.State) {
	for index, version := range versions {
		_, _ = fmt.Fprintf(out, "%-*s", remoteColumnWidth, remoteVersionLabel(tool, version, state))
		if (index+1)%4 == 0 || index+1 == len(versions) {
			_, _ = fmt.Fprintln(out)
		}
	}
}

func printRemoteLegend(out io.Writer) {
	_, _ = fmt.Fprintln(out, strings.Repeat("=", 80))
	_, _ = fmt.Fprintln(out, "* - installed")
	_, _ = fmt.Fprintln(out, "> - currently in use")
	_, _ = fmt.Fprintln(out, strings.Repeat("=", 80))
}

func printRemoteHeader(out io.Writer, tool model.Tool) {
	printRemoteHeaderName(out, toolDisplayName(tool))
}

func printRemoteHeaderName(out io.Writer, name string) {
	_, _ = fmt.Fprintln(out, strings.Repeat("=", 80))
	_, _ = fmt.Fprintf(out, "Available %s Versions\n", name)
	_, _ = fmt.Fprintln(out, strings.Repeat("=", 80))
}

func remoteVersionLabel(tool model.Tool, version catalog.Version, state model.State) string {
	label := version.Number
	if version.LTS {
		label += " LTS"
	}
	if state.Defaults[tool] == version.Number {
		return "> * " + label
	}
	if hasVersion(state.Installed[tool], version.Number) {
		return "  * " + label
	}
	return "    " + label
}

func toolDisplayName(tool model.Tool) string {
	switch tool {
	case model.Java:
		return "Java"
	case model.NodeJS:
		return "Node.js"
	case model.Maven:
		return "Maven"
	case model.MVND:
		return "Maven mvnd"
	case model.Gradle:
		return "Gradle"
	case model.Rust:
		return "Rust"
	case model.Go:
		return "Go"
	default:
		return string(tool)
	}
}
