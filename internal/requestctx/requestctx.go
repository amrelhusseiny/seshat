// Package requestctx carries request-shape markers that are not identity.
//
// It exists so a handler can tell whether a call arrived over MCP without
// importing the MCP package, which would create a cycle: MCP forwards tool calls
// through the ordinary HTTP handler.
package requestctx

import "context"

type contextKey int

const mcpContextKey contextKey = iota

// WithMCP marks a context as belonging to an MCP tool call.
func WithMCP(ctx context.Context) context.Context {
	return context.WithValue(ctx, mcpContextKey, true)
}

// IsMCP reports whether the call arrived over MCP.
func IsMCP(ctx context.Context) bool {
	marked, _ := ctx.Value(mcpContextKey).(bool)
	return marked
}
