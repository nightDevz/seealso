package mcpserver

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestRecoverPanics(t *testing.T) {
	h := recoverPanics(func(context.Context, string, mcp.Request) (mcp.Result, error) {
		var s []int
		_ = s[0]
		return nil, nil
	})
	res, err := h(context.Background(), "tools/call", nil)
	if err == nil || res != nil {
		t.Fatalf("got %v, %v; want an error", res, err)
	}
	ok := recoverPanics(func(context.Context, string, mcp.Request) (mcp.Result, error) { return &mcp.CallToolResult{}, nil })
	if res, err := ok(context.Background(), "tools/call", nil); err != nil || res == nil {
		t.Fatalf("a call that works: %v, %v", res, err)
	}
}
