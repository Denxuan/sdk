package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Denxuan/sdk/internal/catalog"
	"github.com/Denxuan/sdk/internal/model"
	"github.com/Denxuan/sdk/internal/service"
	"github.com/Denxuan/sdk/internal/store"
)

type defaultChoice int

const (
	defaultPrompt defaultChoice = iota
	defaultYes
	defaultNo
)

type installRequest struct {
	tool              model.Tool
	version           string
	existingPath      string
	includePrerelease bool
	checksum          string
	choice            defaultChoice
}

func installCommand(ctx context.Context, stateStore *store.Store, args []string, out io.Writer) error {
	request, err := parseInstallArgs(args)
	if err != nil {
		return err
	}
	_, err = installWith(ctx, stateStore, request, out, os.Stdin)
	return err
}

func installWith(ctx context.Context, stateStore *store.Store, request installRequest, out io.Writer, in io.Reader) (service.InstallResult, error) {
	ops := service.NewOps(stateStore.Home, out)
	result, err := ops.Install(ctx, service.InstallRequest{
		Tool:              request.tool,
		Version:           request.version,
		ExistingPath:      request.existingPath,
		IncludePrerelease: request.includePrerelease,
		Checksum:          request.checksum,
	})
	if err != nil {
		return service.InstallResult{}, err
	}
	if request.choice == defaultNo || (!result.OfferDefault && request.choice != defaultYes) {
		return result, nil
	}
	setAsDefault := request.choice == defaultYes
	if request.choice == defaultPrompt {
		setAsDefault, err = askToSetDefault(out, in, result.Tool, result.Version)
		if err != nil {
			return result, err
		}
	}
	if !setAsDefault {
		return result, nil
	}
	change, err := ops.SetDefault(ctx, result.Tool, result.Version)
	if err != nil || request.choice != defaultPrompt || !change.PreviousFound || !supportsConfigurationMigration(result.Tool) {
		return result, err
	}
	migrate, err := askToMigrateConfiguration(out, in, result.Tool, change.PreviousVersion, result.Version)
	if err != nil || !migrate {
		return result, err
	}
	return result, service.MigrateToolConfiguration(ctx, result.Tool, change.PreviousPath, change.Path, out)
}

func normalizeToolVersion(tool model.Tool, version string) string {
	return catalog.NormalizeVersion(tool, version)
}

func askToSetDefault(out io.Writer, in io.Reader, tool model.Tool, version string) (bool, error) {
	_, _ = fmt.Fprintf(out, "Set %s %s as default? [y/N]: ", tool, version)
	answer, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && len(answer) == 0 {
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		return false, err
	}
	return isAffirmative(answer), nil
}

func isAffirmative(answer string) bool {
	normalized := strings.ToLower(strings.TrimSpace(answer))
	return normalized == "y" || normalized == "yes"
}

func parseInstallArgs(args []string) (installRequest, error) {
	var request installRequest
	positionals := make([]string, 0, 2)
	for index := 0; index < len(args); index++ {
		switch args[index] {
		case "--path":
			if index+1 == len(args) || request.existingPath != "" {
				return installRequest{}, errors.New("usage: sdk install <tool> [version] [--path <directory>] [--default|--no-default] [--pre]")
			}
			index++
			request.existingPath = args[index]
		case "--default":
			if request.choice == defaultNo {
				return installRequest{}, errors.New("--default and --no-default cannot be used together")
			}
			request.choice = defaultYes
		case "--no-default":
			if request.choice == defaultYes {
				return installRequest{}, errors.New("--default and --no-default cannot be used together")
			}
			request.choice = defaultNo
		case "--pre":
			request.includePrerelease = true
		default:
			if strings.HasPrefix(args[index], "-") {
				return installRequest{}, errors.New("usage: sdk install <tool> [version] [--path <directory>] [--default|--no-default] [--pre]")
			}
			positionals = append(positionals, args[index])
		}
	}
	if len(positionals) < 1 || len(positionals) > 2 {
		return installRequest{}, errors.New("usage: sdk install <tool> [version] [--path <directory>] [--default|--no-default] [--pre]")
	}
	tool, err := parseTool(positionals[0])
	if err != nil {
		return installRequest{}, err
	}
	request.tool = tool
	if len(positionals) == 2 {
		request.version = positionals[1]
	}
	return request, nil
}

func validateInstallation(tool model.Tool, root string) error {
	return service.ValidateInstallation(tool, root)
}

func installationBinPath(tool model.Tool, root string) string {
	return service.BinPath(tool, root)
}
