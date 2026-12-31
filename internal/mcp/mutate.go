package mcp

import (
	"context"
	"fmt"
	"os"

	"github.com/Denxuan/sdk/internal/model"
	"github.com/Denxuan/sdk/internal/rustup"
	"github.com/Denxuan/sdk/internal/service"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

type changeInput struct {
	Tool              string `json:"tool,omitempty" jsonschema:"工具名称 / Tool name: java, nodejs, maven, mvnd, gradle, rust, or go."`
	Version           string `json:"version,omitempty" jsonschema:"版本或版本线，例如 21、1.26、22.14.0。留空表示推荐版本。/ Version or version line. Empty selects the recommended release."`
	Path              string `json:"path,omitempty" jsonschema:"已有安装目录。仅 sdk_install 使用。/ Existing installation directory. Used only by sdk_install."`
	DryRun            bool   `json:"dry_run,omitempty" jsonschema:"为 true 时只返回计划，不修改本机。/ When true, return the plan and do not change the machine."`
	Confirm           bool   `json:"confirm,omitempty" jsonschema:"实际修改时必须为 true。/ Must be true to change the machine."`
	IncludePrerelease bool   `json:"include_prerelease,omitempty" jsonschema:"包含预发布版本。/ Include prerelease versions."`
	SetDefault        bool   `json:"set_default,omitempty" jsonschema:"安装或更新后设为默认版本。/ Set the installed or updated version as the default."`
}

func confirmChange(dryRun, confirm bool) error {
	if dryRun || confirm {
		return nil
	}
	return fmt.Errorf("confirmation_required: set confirm to true to modify the local SDK")
}

func (s *Server) install(ctx context.Context, _ *sdkmcp.CallToolRequest, in changeInput) (*sdkmcp.CallToolResult, service.Plan, error) {
	tool, err := requiredTool(in.Tool)
	if err != nil {
		return nil, service.Plan{}, err
	}
	request := service.InstallRequest{Tool: tool, Version: in.Version, ExistingPath: in.Path, IncludePrerelease: in.IncludePrerelease}
	if in.DryRun || !in.Confirm {
		if err := confirmChange(in.DryRun, in.Confirm); err != nil {
			return nil, service.Plan{}, err
		}
		plan, err := s.ops.PlanInstall(ctx, request)
		return nil, plan, err
	}
	result, err := s.ops.Install(ctx, request)
	if err != nil {
		return nil, service.Plan{}, err
	}
	plan := service.Plan{Action: "install", Tool: result.Tool, Version: result.Version, Path: result.Path}
	if in.SetDefault {
		if _, err := s.ops.SetDefault(ctx, result.Tool, result.Version); err != nil {
			return nil, plan, err
		}
	}
	return nil, plan, nil
}

func (s *Server) setDefault(ctx context.Context, _ *sdkmcp.CallToolRequest, in changeInput) (*sdkmcp.CallToolResult, service.Plan, error) {
	tool, err := requiredTool(in.Tool)
	if err != nil {
		return nil, service.Plan{}, err
	}
	if in.Version == "" {
		return nil, service.Plan{}, fmt.Errorf("必须提供版本 / version is required")
	}
	if in.DryRun || !in.Confirm {
		if err := confirmChange(in.DryRun, in.Confirm); err != nil {
			return nil, service.Plan{}, err
		}
		plan, err := s.ops.PlanDefault(tool, in.Version)
		return nil, plan, err
	}
	change, err := s.ops.SetDefault(ctx, tool, in.Version)
	if err != nil {
		return nil, service.Plan{}, err
	}
	return nil, service.Plan{Action: "set_default", Tool: change.Tool, Version: change.Version, Path: change.Path}, nil
}

func (s *Server) uninstall(ctx context.Context, _ *sdkmcp.CallToolRequest, in changeInput) (*sdkmcp.CallToolResult, service.Plan, error) {
	tool, err := requiredTool(in.Tool)
	if err != nil {
		return nil, service.Plan{}, err
	}
	if in.Version == "" {
		return nil, service.Plan{}, fmt.Errorf("必须提供版本 / version is required")
	}
	if in.DryRun || !in.Confirm {
		if err := confirmChange(in.DryRun, in.Confirm); err != nil {
			return nil, service.Plan{}, err
		}
		plan, err := s.ops.PlanUninstall(tool, in.Version)
		return nil, plan, err
	}
	if err := s.ops.Uninstall(ctx, tool, in.Version); err != nil {
		return nil, service.Plan{}, err
	}
	return nil, service.Plan{Action: "uninstall", Tool: tool, Version: in.Version}, nil
}

func (s *Server) update(ctx context.Context, _ *sdkmcp.CallToolRequest, in changeInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if err := confirmChange(in.DryRun, in.Confirm); err != nil {
		return nil, nil, err
	}
	var tools []model.Tool
	if in.Tool != "" {
		tool, err := requiredTool(in.Tool)
		if err != nil {
			return nil, nil, err
		}
		tools = []model.Tool{tool}
	} else {
		state, err := s.read.ListInstalled(nil)
		if err != nil {
			return nil, nil, err
		}
		seen := map[model.Tool]bool{}
		for _, item := range state {
			if !seen[item.Tool] {
				tools = append(tools, item.Tool)
				seen[item.Tool] = true
			}
		}
	}
	plans := make([]service.Plan, 0, len(tools))
	for _, tool := range tools {
		if tool == model.Rust {
			if !in.DryRun && in.Confirm {
				if err := rustup.Update(ctx, os.Stderr); err != nil {
					return nil, nil, err
				}
			}
			plans = append(plans, service.Plan{Action: "update", Tool: tool, Version: "stable", DryRun: in.DryRun || !in.Confirm})
			continue
		}
		version, err := s.ops.Recommended(ctx, tool, in.IncludePrerelease)
		if err != nil {
			return nil, nil, err
		}
		plan := service.Plan{Action: "update", Tool: tool, Version: version, DryRun: in.DryRun || !in.Confirm}
		if !in.DryRun && in.Confirm {
			installed, err := s.read.ListInstalled(&tool)
			if err != nil {
				return nil, nil, err
			}
			present := false
			for _, item := range installed {
				if item.Version == version {
					present = true
					break
				}
			}
			if !present {
				if _, err := s.ops.Install(ctx, service.InstallRequest{Tool: tool, Version: version, IncludePrerelease: in.IncludePrerelease}); err != nil {
					return nil, nil, err
				}
			}
			if in.SetDefault {
				if _, err := s.ops.SetDefault(ctx, tool, version); err != nil {
					return nil, nil, err
				}
			}
		}
		plans = append(plans, plan)
	}
	return nil, map[string]any{"items": plans}, nil
}

func requiredTool(value string) (model.Tool, error) {
	tool, err := parseTool(&value)
	if err != nil || tool == nil {
		if err == nil {
			err = fmt.Errorf("必须提供工具名称 / tool is required")
		}
		return "", err
	}
	return *tool, nil
}

type finishInput struct {
	Tool     string `json:"tool"`
	Version  string `json:"version"`
	Previous string `json:"previous"`
	Migrate  bool   `json:"migrate,omitempty"`
	Prune    bool   `json:"prune,omitempty"`
	DryRun   bool   `json:"dry_run,omitempty"`
	Confirm  bool   `json:"confirm,omitempty"`
}

func (s *Server) finishUpdate(ctx context.Context, _ *sdkmcp.CallToolRequest, in finishInput) (*sdkmcp.CallToolResult, service.Plan, error) {
	if err := confirmChange(in.DryRun, in.Confirm); err != nil {
		return nil, service.Plan{}, err
	}
	tool, err := requiredTool(in.Tool)
	if err != nil {
		return nil, service.Plan{}, err
	}
	plan, err := s.ops.FinishUpdate(ctx, tool, in.Previous, in.Version, in.Migrate, in.Prune, in.DryRun)
	return nil, plan, err
}
