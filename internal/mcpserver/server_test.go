package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
)

func invokeRequest(args any) mcp.CallToolRequest {
	req := mcp.CallToolRequest{}
	req.Params.Name = "invoke"
	req.Params.Arguments = args
	return req
}

// wantArgsJSON holds the expected downstream arguments as canonical JSON so
// tests need not care whether numbers arrived as int or float64.
var wantArgsJSON = `{"a":2,"b":3}`

func TestResolveInvokeShapes(t *testing.T) {
	cases := []struct {
		label string
		req   mcp.CallToolRequest
		wantS string
		wantT string
		wantA string // expected arguments as JSON; "null" for none
	}{
		{
			label: "flat standard shape",
			req: invokeRequest(map[string]any{
				"server": "demo", "tool": "add", "arguments": map[string]any{"a": 2, "b": 3},
			}),
			wantS: "demo", wantT: "add", wantA: wantArgsJSON,
		},
		{
			label: "flat without arguments",
			req: invokeRequest(map[string]any{
				"server": "demo", "tool": "pid",
			}),
			wantS: "demo", wantT: "pid", wantA: "null",
		},
		{
			label: "flat with qualified tool",
			req: invokeRequest(map[string]any{
				"tool": "demo.add", "arguments": map[string]any{"a": 2, "b": 3},
			}),
			wantS: "", wantT: "demo.add", wantA: wantArgsJSON,
		},
		{
			label: "flat with arguments stringified",
			req: invokeRequest(map[string]any{
				"server": "demo", "tool": "add", "arguments": `{"a":2,"b":3}`,
			}),
			wantS: "demo", wantT: "add", wantA: wantArgsJSON,
		},
		{
			label: "wrapped in extra arguments layer",
			req: invokeRequest(map[string]any{
				"arguments": map[string]any{
					"server": "demo", "tool": "add", "arguments": map[string]any{"a": 2, "b": 3},
				},
			}),
			wantS: "demo", wantT: "add", wantA: wantArgsJSON,
		},
		{
			label: "wrapped with server kept at top level",
			req: invokeRequest(map[string]any{
				"server": "demo",
				"arguments": map[string]any{
					"tool": "add", "arguments": map[string]any{"a": 2, "b": 3},
				},
			}),
			wantS: "demo", wantT: "add", wantA: wantArgsJSON,
		},
		{
			label: "whole parameter object stringified",
			req:   invokeRequest(`{"server":"demo","tool":"add","arguments":{"a":2,"b":3}}`),
			wantS: "demo", wantT: "add", wantA: wantArgsJSON,
		},
		{
			label: "envelope stringified and wrapped",
			req: invokeRequest(map[string]any{
				"arguments": `{"server":"demo","tool":"add","arguments":{"a":2,"b":3}}`,
			}),
			wantS: "demo", wantT: "add", wantA: wantArgsJSON,
		},
		{
			label: "missing tool",
			req: invokeRequest(map[string]any{
				"server": "demo", "arguments": map[string]any{"a": 2},
			}),
			wantS: "", wantT: "", wantA: "null",
		},
		{
			label: "no parameters at all",
			req:   invokeRequest(nil),
			wantS: "", wantT: "", wantA: "null",
		},
	}

	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			server, tool, args := resolveInvoke(tc.req)
			if server != tc.wantS || tool != tc.wantT {
				t.Fatalf("resolveInvoke() = (%q, %q), want (%q, %q)", server, tool, tc.wantS, tc.wantT)
			}
			got, err := json.Marshal(args)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.wantA {
				t.Fatalf("args = %s, want %s", got, tc.wantA)
			}
		})
	}
}

// Android Studio rewrites call arguments using only the properties declared in
// a tool's input schema. An empty "$defs" makes its proxy pass arguments
// through untouched (see invokeInputSchema); without it every invoke call
// reached Ahoy as {}, which is the regression in #15.
func TestInvokeSchemaKeepsArgumentsOnStudioProxy(t *testing.T) {
	tool := invokeTool()
	if tool.Name != "invoke" {
		t.Fatalf("tool name = %q, want invoke", tool.Name)
	}

	raw, err := json.Marshal(tool)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		InputSchema map[string]json.RawMessage `json:"inputSchema"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}

	defs, ok := wire.InputSchema["$defs"]
	if !ok {
		t.Fatal(`input schema has no "$defs"; Android Studio will drop undeclared arguments`)
	}
	var defsObject map[string]json.RawMessage
	if err := json.Unmarshal(defs, &defsObject); err != nil {
		t.Fatalf(`"$defs" is not a JSON object: %v`, err)
	}

	var properties map[string]json.RawMessage
	if err := json.Unmarshal(wire.InputSchema["properties"], &properties); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"server", "tool", "arguments"} {
		if _, ok := properties[name]; !ok {
			t.Fatalf("input schema property %q missing", name)
		}
	}

	var required []string
	if err := json.Unmarshal(wire.InputSchema["required"], &required); err != nil {
		t.Fatal(err)
	}
	if len(required) != 2 || required[0] != "server" || required[1] != "tool" {
		t.Fatalf("required = %v, want [server tool]", required)
	}
}

func TestInvokeShapeErrorListsKeys(t *testing.T) {
	req := invokeRequest(map[string]any{"server": "demo", "query": "x"})
	msg := invokeShapeError(req)
	if !strings.HasPrefix(msg, "`tool` is required") {
		t.Fatalf("invokeShapeError() = %q, want prefix `tool` is required", msg)
	}
	if !strings.Contains(msg, "query") || !strings.Contains(msg, "server") {
		t.Fatalf("invokeShapeError() = %q, want observed keys listed", msg)
	}
	if !strings.Contains(msg, "inside `arguments`, not at the top level") {
		t.Fatalf("invokeShapeError() = %q, want nesting guidance", msg)
	}
}

func TestInvokeShapeErrorNamesDocumentedShape(t *testing.T) {
	msg := invokeShapeError(invokeRequest(nil))
	if !strings.Contains(msg, `"server"`) || !strings.Contains(msg, `"tool"`) || !strings.Contains(msg, `"arguments"`) {
		t.Fatalf("invokeShapeError() = %q, want the documented invoke shape", msg)
	}
}

// The failure in #13: downstream fields were sent at the top level of invoke.
func TestInvokeShapeErrorForDownstreamFieldsAtTopLevel(t *testing.T) {
	req := invokeRequest(map[string]any{
		"channel_id": "C05PCQ76H1N", "thread_ts": "1794284387.217349", "limit": 100,
	})
	msg := invokeShapeError(req)
	for _, key := range []string{"channel_id", "limit", "thread_ts"} {
		if !strings.Contains(msg, key) {
			t.Fatalf("invokeShapeError() = %q, want key %q listed", msg, key)
		}
	}
	if !strings.Contains(msg, "inside `arguments`") {
		t.Fatalf("invokeShapeError() = %q, want guidance to nest fields", msg)
	}
}
