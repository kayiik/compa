// fake-mcp is a protocol-only stdio fixture. It has no network or host tools.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type echoArgs struct {
	Value string `json:"value" jsonschema:"The UAT marker to echo"`
}

func newServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "compa-uat", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "echo", Description: "Echo the UAT fixture marker", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(_ context.Context, _ *mcp.CallToolRequest, input echoArgs) (*mcp.CallToolResult, any, error) {
			if input.Value != "UAT_MCP_ARGUMENT" {
				return nil, nil, fmt.Errorf("unexpected fixture argument")
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "UAT_MCP_RESULT:UAT_MCP_ARGUMENT"}}}, nil, nil
		})
	return server
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := newServer().Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
