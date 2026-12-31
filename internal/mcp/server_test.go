package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/Denxuan/sdk/internal/model"
	"github.com/Denxuan/sdk/internal/store"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestProtocolServerExposesReadOnlyTools(t *testing.T) {
	ctx := context.Background()
	server := NewServer(t.TempDir()).protocolServer()
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	serverTransport, clientTransport := sdkmcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer serverSession.Close()
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer clientSession.Close()

	result, err := clientSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Tools) < 8 {
		t.Fatalf("expected at least 8 tools, got %d", len(result.Tools))
	}
	for _, tool := range result.Tools {
		if tool.Description == "" {
			t.Fatalf("tool %q has no description", tool.Name)
		}
	}
	call, err := clientSession.CallTool(ctx, &sdkmcp.CallToolParams{Name: "sdk_current_versions"})
	if err != nil {
		t.Fatal(err)
	}
	if call.IsError || call.StructuredContent == nil {
		t.Fatalf("unexpected current response: %#v", call)
	}
}

func TestInstallRequiresConfirmation(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	state := store.New(home)
	if err := state.Save(model.State{Installed: map[model.Tool][]model.InstalledVersion{
		model.Go: {{Version: "1.26.4", Path: t.TempDir()}},
	}}); err != nil {
		t.Fatal(err)
	}
	server := NewServer(home).protocolServer()
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	serverTransport, clientTransport := sdkmcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer serverSession.Close()
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer clientSession.Close()

	refused, err := clientSession.CallTool(ctx, &sdkmcp.CallToolParams{Name: "sdk_install", Arguments: map[string]any{"tool": "go", "version": "1.26.4"}})
	if err != nil {
		t.Fatal(err)
	}
	if !refused.IsError || !strings.Contains(refused.Content[0].(*sdkmcp.TextContent).Text, "confirmation_required") {
		t.Fatalf("unconfirmed install = %#v", refused)
	}
	planned, err := clientSession.CallTool(ctx, &sdkmcp.CallToolParams{Name: "sdk_set_default", Arguments: map[string]any{"tool": "go", "version": "1.26.4", "dry_run": true}})
	if err != nil {
		t.Fatal(err)
	}
	if planned.IsError {
		t.Fatalf("dry run failed: %#v", planned.Content)
	}
}

func TestFinishRequiresExplicitConfirmation(t *testing.T) {
	s := NewServer(t.TempDir())
	_, _, err := s.finishUpdate(context.Background(), nil, finishInput{Tool: "nodejs", Version: "2", Previous: "1", Prune: true})
	if err == nil || !strings.HasPrefix(err.Error(), "confirmation_required:") {
		t.Fatalf("unexpected %v", err)
	}
}
