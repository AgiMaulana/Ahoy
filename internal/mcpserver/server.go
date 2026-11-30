// Package mcpserver exposes the gateway to an agent as exactly two MCP tools:
// discover and invoke.
package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/AgiMaulana/Ahoy/internal/gateway"
)

const instructions = `This server is Ahoy, an MCP gateway. Its two tools — discover and invoke —
are the ONLY access to every MCP server configured behind it. If you do not see
familiar third-party MCP tool names in your tool list, that is expected: they
exist behind Ahoy, not as direct tools for you. Do not conclude that no MCP
servers are connected — call discover() first and check.

invoke takes exactly three parameters:
- server: the target server name, as shown by discover().
- tool: the tool name on that server.
- arguments: an object holding that tool's own input fields.

The downstream tool's input fields go INSIDE arguments. Never pass them at the
top level of invoke. If discover(query="github.get_pull_request") shows fields
owner, repo and pull_number, call:

  invoke(server="github", tool="get_pull_request",
         arguments={"owner": "AgiMaulana", "repo": "Ahoy", "pull_number": 13})

To use an external service:
1. discover()                          -> list connected servers (names only).
2. discover(query="<server>")          -> list that server's tools.
3. discover(query="<server>.<tool>")   -> full input schema for one tool.
4. invoke(server="<server>", tool="<tool>", arguments={...}) -> run it.

discover(query="<natural language>") also searches tool names and descriptions.
Discover before invoking if you are unsure of a tool's name or arguments.`

// New builds Ahoy's MCP server with the discover and invoke tools.
func New(gw *gateway.Gateway) *server.MCPServer {
	s := server.NewMCPServer(
		"ahoy",
		"0.1.0",
		server.WithInstructions(instructions),
		server.WithToolCapabilities(true),
	)

	s.AddTool(
		mcp.NewTool("discover",
			mcp.WithDescription("Ahoy gateway discovery: lists the MCP servers connected behind this gateway and their tools — every external MCP capability is reachable only through here. No argument lists connected servers; a server name lists its tools; \"server.tool\" returns one tool's input schema; any other text searches tool names and descriptions. Call this before assuming no MCP servers are available."),
			mcp.WithString("query",
				mcp.Description("Server name, \"server.tool\" reference, or free text to search. Omit to list servers."),
			),
		),
		func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return mcp.NewToolResultText(gw.Discover(req.GetString("query", ""))), nil
		},
	)

	s.AddTool(
		invokeTool(),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			serverName, toolName, args := resolveInvoke(req)
			if toolName == "" {
				return mcp.NewToolResultError(invokeShapeError(req)), nil
			}
			result, err := gw.Invoke(ctx, serverName, toolName, args)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return result, nil
		},
	)

	return s
}

// invokeInputSchema is the invoke tool's JSON Schema. It is written out in full
// instead of being built with mcp.WithString/mcp.WithObject because it carries
// an empty "$defs" object on purpose.
//
// Android Studio's MCP proxy rebuilds tool-call arguments from the schema's
// declared properties: values for undeclared top-level keys are dropped, and
// objects are reconstructed from their declared properties only. A normal
// invoke call (or a mistaken flat one) therefore reached Ahoy as {} and failed
// with "`tool` is required". Its serializer takes a verbatim pass-through path
// when the schema has "$defs", so the empty object below keeps the call intact:
// a correct call reaches the downstream tool, and a flat one reaches Ahoy's
// shape error with the offending keys listed. "$defs" is valid JSON Schema and
// ignored by clients that do not use it; remove it once Studio stops rewriting
// arguments.
const invokeInputSchema = `{
  "type": "object",
  "properties": {
    "server": {
      "type": "string",
      "description": "Name of the target MCP server, as shown by discover."
    },
    "tool": {
      "type": "string",
      "description": "Tool name on that server, e.g. \"get_pull_request\" or \"github.get_pull_request\"."
    },
    "arguments": {
      "type": "object",
      "description": "Object holding the downstream tool's input fields, matching the schema from discover(\"server.tool\"). Put every field here — never at the top level of invoke.",
      "properties": {},
      "additionalProperties": true
    }
  },
  "required": ["server", "tool"],
  "$defs": {}
}`

func invokeTool() mcp.Tool {
	return mcp.NewToolWithRawSchema(
		"invoke",
		"Execute a tool on an MCP server connected behind the Ahoy gateway — the only execution surface for downstream MCP tools. Pass the downstream tool's own input fields inside `arguments`, never at the top level: invoke(server=\"github\", tool=\"get_pull_request\", arguments={\"owner\": \"...\", \"repo\": \"...\", \"pull_number\": 1}).",
		json.RawMessage(invokeInputSchema),
	)
}

// resolveInvoke extracts the server name, tool name and downstream arguments
// from an invoke call. Standard clients send {server, tool, arguments} at the
// top level, but some wrap all of that inside a single extra "arguments"
// object, and some stringify the whole parameter object. All three shapes
// resolve to the same call.
func resolveInvoke(req mcp.CallToolRequest) (server, tool string, args map[string]any) {
	params := invokeParams(req)

	if t, ok := stringParam(params, "tool"); ok {
		server, _ = stringParam(params, "server")
		return server, t, parsedObject(params["arguments"])
	}

	// The client nested everything inside one extra "arguments" layer —
	// {"arguments": {"server": ..., "tool": ..., "arguments": {...}}} —
	// possibly with the server kept at the top level. Unwrap it.
	if inner := parsedObject(params["arguments"]); inner != nil {
		if t, ok := stringParam(inner, "tool"); ok {
			server, _ = stringParam(inner, "server")
			if server == "" {
				server, _ = stringParam(params, "server")
			}
			return server, t, parsedObject(inner["arguments"])
		}
	}
	return "", "", nil
}

// invokeParams returns the invoke call's parameter object, tolerating clients
// that stringify it: {"arguments": "{\"server\": ...}"}.
func invokeParams(req mcp.CallToolRequest) map[string]any {
	params := req.GetArguments()
	if len(params) > 0 {
		return params
	}
	return parsedObject(req.Params.Arguments)
}

// parsedObject returns v when it is a JSON object, or parses v when it is a
// JSON-encoded object string. Used both for the invoke envelope and for the
// downstream arguments: schema-violating clients stringify objects, and the
// gateway should still reach the tool with the intended arguments rather than
// silently dropping them. Values that are not JSON objects stay nil.
func parsedObject(v any) map[string]any {
	switch t := v.(type) {
	case map[string]any:
		return t
	case string:
		var out map[string]any
		if err := json.Unmarshal([]byte(t), &out); err == nil {
			return out
		}
	}
	return nil
}

func stringParam(params map[string]any, key string) (string, bool) {
	v, ok := params[key].(string)
	return v, ok
}

// invokeShapeError names the expected invoke shape and, when something was
// sent, which top-level keys arrived — enough to diagnose a misbehaving client.
// The common mistake is passing the downstream tool's input fields at the top
// level of invoke instead of inside "arguments", so the error says that too.
func invokeShapeError(req mcp.CallToolRequest) string {
	params := invokeParams(req)
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	const expected = `invoke expects {"server": "<server>", "tool": "<tool>", "arguments": {...}}`
	if len(keys) == 0 {
		return "`tool` is required — " + expected
	}
	return fmt.Sprintf(
		"`tool` is required — %s; got keys [%s]. "+
			"Put the downstream tool's input fields inside `arguments`, not at the top level.",
		expected, strings.Join(keys, ", "))
}
