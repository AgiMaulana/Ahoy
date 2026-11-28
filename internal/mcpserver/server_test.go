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

func TestInvokeShapeErrorListsKeys(t *testing.T) {
	req := invokeRequest(map[string]any{"server": "demo", "query": "x"})
	msg := invokeShapeError(req)
	if !strings.HasPrefix(msg, "`tool` is required") {
		t.Fatalf("invokeShapeError() = %q, want prefix `tool` is required", msg)
	}
	if !strings.Contains(msg, "query") || !strings.Contains(msg, "server") {
		t.Fatalf("invokeShapeError() = %q, want observed keys listed", msg)
	}
}
