package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
)

func TestStructuredHandoffFormatBody(t *testing.T) {
	if _, err := (StructuredHandoff{}).FormatBody(); err == nil {
		t.Fatal("expected error for empty handoff")
	}
	plain, err := (StructuredHandoff{Body: "  done  "}).FormatBody()
	if err != nil || plain != "done" {
		t.Fatalf("plain = (%q, %v)", plain, err)
	}
	structured, err := (StructuredHandoff{
		Summary:  "Added MCP server",
		Files:    []string{"internal/mcp/server.go", "  ", "cmd/wmux/mcp.go"},
		Verified: "go test -race ./...",
		Risks:    "none",
	}).FormatBody()
	if err != nil {
		t.Fatalf("structured error: %v", err)
	}
	for _, want := range []string{"Summary: Added MCP server", "- internal/mcp/server.go", "- cmd/wmux/mcp.go", "Verified: go test -race ./...", "Risks: none"} {
		if !strings.Contains(structured, want) {
			t.Fatalf("missing %q in:\n%s", want, structured)
		}
	}
	if _, err := (StructuredHandoff{Body: strings.Repeat("a", controller.MaxPlanBody+1)}).FormatBody(); err == nil {
		t.Fatal("expected error for >8 KiB body")
	}
}

func TestServerJSONRPCFlow(t *testing.T) {
	var mu sync.Mutex
	var called []string
	srv := &Server{
		Name:    "wmux",
		Version: "0.2.0",
		Handle: func(ctx context.Context, name string, args json.RawMessage) ToolResult {
			mu.Lock()
			called = append(called, name)
			mu.Unlock()
			if name == "wmux_inbox" {
				return ToolResult{Payload: map[string]any{"ok": false, "code": "sharing_disabled"}, IsError: true}
			}
			return ToolResult{Payload: map[string]any{"ok": true, "peers": []any{}}}
		},
	}

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"wmux_peers","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"wmux_inbox","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"no_such_tool","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"unknown/method"}`,
		`{"jsonrpc":"2.0","id":null,"method":"ping"}`,
		`{not valid json`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.Serve(context.Background(), strings.NewReader(input), &out); err != nil {
		t.Fatalf("Serve: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	// 9 responses (notification produces no response; id:null returns -32600).
	if len(lines) != 9 {
		t.Fatalf("got %d responses, want 9:\n%s", len(lines), out.String())
	}
	mu.Lock()
	calledCount := len(called)
	mu.Unlock()
	if calledCount != 2 {
		t.Fatalf("called count = %d, want 2", calledCount)
	}

	byID := map[string]map[string]any{}
	var nullErrs []map[string]any
	for _, line := range lines {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("bad JSON response %q: %v", line, err)
		}
		if m["id"] == nil {
			nullErrs = append(nullErrs, m)
			continue
		}
		rawID, _ := json.Marshal(m["id"])
		byID[string(rawID)] = m
	}
	if byID["1"]["result"].(map[string]any)["protocolVersion"] != "2025-03-26" {
		t.Fatalf("protocolVersion = %v", byID["1"])
	}
	if tools := byID["3"]["result"].(map[string]any)["tools"].([]any); len(tools) != 6 {
		t.Fatalf("tools/list count = %d, want 6", len(tools))
	}
	if byID["4"]["result"].(map[string]any)["isError"] != false {
		t.Fatalf("wmux_peers should have isError=false: %v", byID["4"])
	}
	if byID["5"]["result"].(map[string]any)["isError"] != true {
		t.Fatalf("wmux_inbox error should have isError=true: %v", byID["5"])
	}
	if byID["6"]["error"].(map[string]any)["code"].(float64) != -32602 {
		t.Fatalf("unknown tool should return -32602: %v", byID["6"])
	}
	if byID["7"]["error"].(map[string]any)["code"].(float64) != -32601 {
		t.Fatalf("unknown method should return -32601: %v", byID["7"])
	}
	if len(nullErrs) != 2 {
		t.Fatalf("expected 2 null-id errors (id:null -32600 + parse error -32700), got %v", nullErrs)
	}
	codes := map[float64]bool{}
	for _, e := range nullErrs {
		codes[e["error"].(map[string]any)["code"].(float64)] = true
	}
	if !codes[-32600] || !codes[-32700] {
		t.Fatalf("expected -32600 and -32700 for null-id errors, got %v", nullErrs)
	}
}

func TestServerOversizedFrameAtEOFAndCancellationAndContextShutdown(t *testing.T) {
	// 1. Oversized frame (>2 MiB) without trailing newline still returns -32600.
	oversized := `{"jsonrpc":"2.0","id":1,"method":"ping","params":"` + strings.Repeat("a", (2<<20)+64) + `"}`
	var out bytes.Buffer
	if err := (&Server{}).Serve(context.Background(), strings.NewReader(oversized), &out); err != nil {
		t.Fatalf("Serve oversized EOF: %v", err)
	}
	if !strings.Contains(out.String(), "-32600") {
		t.Fatalf("expected -32600 for oversized frame at EOF, got %q", out.String())
	}

	// 2. Concurrent ping while tool blocks, notifications/cancelled cancels tool, and ctx cancel unblocks open stdin.
	pr, pw := io.Pipe()
	defer pr.Close()
	defer pw.Close()

	toolStarted := make(chan struct{})
	toolCancelled := make(chan struct{})
	srv := &Server{
		Handle: func(ctx context.Context, name string, args json.RawMessage) ToolResult {
			close(toolStarted)
			<-ctx.Done()
			close(toolCancelled)
			return ToolResult{Payload: map[string]any{"ok": false, "code": "cancelled"}, IsError: true}
		},
	}

	var respBuf bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	serveDone := make(chan error, 1)
	go func() { serveDone <- srv.Serve(ctx, pr, &respBuf) }()

	// Launch blocking tool id=10, wait for start, send ping id=11, then cancel id=10.
	_, _ = io.WriteString(pw, `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"wmux_receive","arguments":{"wait_seconds":60}}}`+"\n")
	<-toolStarted
	_, _ = io.WriteString(pw, `{"jsonrpc":"2.0","id":11,"method":"ping"}`+"\n")
	_, _ = io.WriteString(pw, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":10}}`+"\n")
	select {
	case <-toolCancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("notifications/cancelled did not cancel in-flight tool")
	}

	// Cancel ctx while stdin pipe is STILL OPEN -> Serve must return promptly without waiting for pw.Close().
	cancel()
	select {
	case err := <-serveDone:
		if err != context.Canceled {
			t.Fatalf("Serve returned %v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Serve blocked on open stdin after context cancellation")
	}
	if !strings.Contains(respBuf.String(), `"id":11`) {
		t.Fatalf("ping id=11 was starved by blocking tool: %q", respBuf.String())
	}
}

func TestToolCallCarriesTheClientsThreadID(t *testing.T) {
	var mu sync.Mutex
	got := map[string]string{}
	srv := &Server{Handle: func(ctx context.Context, name string, args json.RawMessage) ToolResult {
		mu.Lock()
		defer mu.Unlock()
		got[string(args)] = ThreadID(ctx)
		return ToolResult{Payload: map[string]any{"ok": true}}
	}}
	call := func(id, meta string) string {
		return `{"jsonrpc":"2.0","id":` + id + `,"method":"tools/call","params":{` + meta + `"name":"wmux_peers","arguments":{"n":` + id + `}}}`
	}
	input := strings.Join([]string{
		call("1", `"_meta":{"threadId":"T1","progressToken":1},`),
		call("2", `"_meta":{"threadId":"T2"},`),
		call("3", `"_meta":{"progressToken":3},`),
		call("4", `"_meta":{"threadId":7},`),
		call("5", `"_meta":"odd",`),
		call("6", ``),
	}, "\n") + "\n"
	var out bytes.Buffer
	if err := srv.Serve(context.Background(), strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{`{"n":1}`: "T1", `{"n":2}`: "T2", `{"n":3}`: "", `{"n":4}`: "", `{"n":5}`: "", `{"n":6}`: ""}
	for args, thread := range want {
		if id, called := got[args]; !called || id != thread {
			t.Errorf("%s: called=%v thread=%q, want %q", args, called, id, thread)
		}
	}
}
