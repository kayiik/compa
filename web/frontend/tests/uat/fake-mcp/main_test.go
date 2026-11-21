package main

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/config"
	compamcp "github.com/kayiik/compa/pkg/mcp"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMain(m *testing.M) {
	if os.Getenv("COMPA_UAT_MCP_HELPER") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestFixtureThroughCompaStdioManager(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMPA_HOME", home)
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	manager := compamcp.NewManager(compamcp.WithConnectTimeout(5*time.Second), compamcp.WithCallTimeout(3*time.Second))
	defer manager.Close()
	err := manager.LoadFromMCPConfig(ctx, config.MCPConfig{ToolConfig: config.ToolConfig{Enabled: true}, Servers: map[string]config.MCPServerConfig{"uat": {Enabled: true, Type: "stdio", Command: os.Args[0], Cwd: home, Env: map[string]string{"COMPA_UAT_MCP_HELPER": "1"}}}}, home)
	if err != nil {
		t.Fatal(err)
	}
	result, err := manager.CallTool(ctx, "uat", "echo", map[string]any{"value": "UAT_MCP_ARGUMENT"})
	if err != nil || result.IsError || len(result.Content) != 1 {
		t.Fatalf("stdio call = %+v, %v", result, err)
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok || text.Text != "UAT_MCP_RESULT:UAT_MCP_ARGUMENT" {
		t.Fatalf("content = %+v", result.Content)
	}
}

func TestFixtureProtocolRequiresTheActualArgument(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	server, err := newServer().Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "uat-test", Version: "1"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	listed, err := client.ListTools(ctx, nil)
	if err != nil || len(listed.Tools) != 1 || listed.Tools[0].Name != "echo" {
		t.Fatalf("tools = %+v, %v", listed, err)
	}
	result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{"value": "UAT_MCP_ARGUMENT"}})
	if err != nil || result.IsError || len(result.Content) != 1 {
		t.Fatalf("call = %+v, %v", result, err)
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok || text.Text != "UAT_MCP_RESULT:UAT_MCP_ARGUMENT" {
		t.Fatalf("content = %+v", result.Content)
	}
	invalid, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{"value": "wrong"}})
	if err != nil || !invalid.IsError {
		t.Fatalf("bad argument = %+v, %v", invalid, err)
	}
}
