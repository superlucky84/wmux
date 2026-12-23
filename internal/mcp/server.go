// Package mcp implements a lightweight JSON-RPC 2.0 Model Context Protocol (MCP) stdio server
// exposing wmux agent coordination tools (peers, tell, handoff, report, inbox, receive).
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/superlucky84/wmux/internal/controller"
)

// SupportedProtocolVersions lists MCP protocol versions accepted during initialize (newest first).
var SupportedProtocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// DefaultProtocolVersion is returned when the client proposes an unknown version (latest widely supported version).
const DefaultProtocolVersion = "2025-03-26"

// ToolResult is returned by a ToolHandler and serialized into an MCP CallToolResult.
type ToolResult struct {
	Payload any  // marshaled as JSON text content
	IsError bool // maps to MCP isError
}

// ToolHandler executes one MCP tool call.
type ToolHandler func(ctx context.Context, name string, args json.RawMessage) ToolResult

type threadKey struct{}

// ThreadID is the conversation a tool call came from when the client names it in the request's _meta.threadId, as
// Codex does, or "".
func ThreadID(ctx context.Context) string {
	id, _ := ctx.Value(threadKey{}).(string)
	return id
}

// threadOf reads _meta.threadId. Metadata of another shape is the client's own business and is ignored.
func threadOf(meta json.RawMessage) string {
	var m struct {
		ThreadID string `json:"threadId"`
	}
	if json.Unmarshal(meta, &m) != nil {
		return ""
	}
	return m.ThreadID
}

// Server serves MCP JSON-RPC 2.0 requests over newline-delimited stdio streams.
type Server struct {
	Name    string
	Version string
	Handle  ToolHandler
}

// StructuredHandoff holds optional structured handoff/report fields that can replace or enrich a plain body.
type StructuredHandoff struct {
	Body     string   `json:"body,omitempty"`
	Summary  string   `json:"summary,omitempty"`
	Files    []string `json:"files,omitempty"`
	Verified string   `json:"verified,omitempty"`
	Risks    string   `json:"risks,omitempty"`
}

// FormatBody builds a clean Markdown payload from either freeform Body or structured fields (Summary/Files/Verified/Risks).
func (s StructuredHandoff) FormatBody() (string, error) {
	body := strings.TrimSpace(s.Body)
	summary := strings.TrimSpace(s.Summary)
	verified := strings.TrimSpace(s.Verified)
	risks := strings.TrimSpace(s.Risks)
	var files []string
	for _, f := range s.Files {
		if trimmed := strings.TrimSpace(f); trimmed != "" {
			files = append(files, trimmed)
		}
	}
	hasStructured := summary != "" || len(files) > 0 || verified != "" || risks != ""
	var out string
	switch {
	case !hasStructured && body == "":
		return "", fmt.Errorf("body or structured fields (summary/files/verified/risks) are required")
	case !hasStructured:
		out = body
	default:
		var parts []string
		if summary != "" {
			parts = append(parts, "Summary: "+summary)
		}
		if body != "" {
			parts = append(parts, body)
		}
		if len(files) > 0 {
			var fb strings.Builder
			fb.WriteString("Files:\n")
			for _, f := range files {
				fb.WriteString("- " + f + "\n")
			}
			parts = append(parts, strings.TrimRight(fb.String(), "\n"))
		}
		if verified != "" {
			parts = append(parts, "Verified: "+verified)
		}
		if risks != "" {
			parts = append(parts, "Risks: "+risks)
		}
		out = strings.Join(parts, "\n\n")
	}
	if len(out) > controller.MaxPlanBody {
		return "", fmt.Errorf("message body exceeds %d bytes (%d bytes)", controller.MaxPlanBody, len(out))
	}
	return out, nil
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// ToolDefinitions returns the MCP tool schemas exposed by wmux.
func ToolDefinitions() []toolDefinition {
	structuredProps := map[string]any{
		"body":     map[string]any{"type": "string", "description": "Freeform Markdown message/result body (max 8 KiB)."},
		"summary":  map[string]any{"type": "string", "description": "Optional short summary of completed work."},
		"files":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional list of modified or relevant file paths."},
		"verified": map[string]any{"type": "string", "description": "Optional tests/checks executed and their results."},
		"risks":    map[string]any{"type": "string", "description": "Optional open risks, caveats, or follow-up items."},
	}
	handoffProps := map[string]any{
		"for_instruction_id": map[string]any{"type": "string", "description": "Approved instruction ID to advance along a user-confirmed handoff chain (mutually exclusive with 'to')."},
		"to":                 map[string]any{"type": "string", "description": "Target peer alias for an ad-hoc direct handoff (mutually exclusive with 'for_instruction_id')."},
	}
	for k, v := range structuredProps {
		handoffProps[k] = v
	}
	reportProps := map[string]any{
		"for_instruction_id": map[string]any{"type": "string", "description": "Approved instruction ID for which to submit the final report to the control tower."},
	}
	for k, v := range structuredProps {
		reportProps[k] = v
	}
	return []toolDefinition{
		{
			Name:        "wmux_peers",
			Description: "List sibling AI agent sessions in the same wmux control tower with alias, role, provider, activity, and task state.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "wmux_inbox",
			Description: "Retrieve pending autonomous peer messages addressed to this session in the wmux control tower.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "wmux_tell",
			Description: "Send a peer message to another session in the same wmux control tower (subject to sharing and turn limits).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"to":   map[string]any{"type": "string", "description": "Target peer session alias."},
					"body": map[string]any{"type": "string", "description": "Message body (max 8 KiB)."},
				},
				"required":             []string{"to", "body"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "wmux_handoff",
			Description: "Hand off completed work to the next peer session, either advancing an approved route (for_instruction_id) or directly to a peer alias (to). Supports freeform body or structured summary/files/verified/risks fields.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           handoffProps,
				"additionalProperties": false,
			},
		},
		{
			Name:        "wmux_report",
			Description: "Submit the final report for an approved instruction chain (for_instruction_id) to the wmux control tower. Supports freeform body or structured summary/files/verified/risks fields.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           reportProps,
				"required":             []string{"for_instruction_id"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "wmux_receive",
			Description: "Wait for and acknowledge one control-tower instruction delivered to this session (primarily for Antigravity or pull-mode workflows).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"wait_seconds": map[string]any{"type": "integer", "minimum": 0, "maximum": 600, "description": "Maximum seconds to wait (0 = check immediately, default 30, max 600)."},
				},
				"additionalProperties": false,
			},
		},
	}
}

type readEvent struct {
	line string
	err  error
}

// isValidRequestID validates that id is a JSON string or number (per MCP spec, id MUST NOT be null/object/array/bool).
func isValidRequestID(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", false
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return "s:" + s, true
	}
	var n json.Number
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&n); err == nil {
		var trailing any
		if dec.Decode(&trailing) == io.EOF && n.String() != "" {
			// Verify it really started with a JSON number token (not bool/object/array).
			if c := trimmed[0]; c == '-' || (c >= '0' && c <= '9') {
				return "n:" + n.String(), true
			}
		}
	}
	return "", false
}

// Serve reads newline-delimited JSON-RPC 2.0 messages from r and writes responses to w until EOF or ctx cancellation.
// Long-running tools/call invocations run concurrently so ping and notifications/cancelled remain responsive.
func (s *Server) Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	serveCtx, serveCancel := context.WithCancel(ctx)
	defer serveCancel()

	var writeMu sync.Mutex
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	writeResp := func(resp rpcResponse) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return enc.Encode(resp)
	}

	var inflightMu sync.Mutex
	inflight := map[string]context.CancelFunc{}
	var wg sync.WaitGroup
	defer func() {
		serveCancel()
		wg.Wait()
	}()

	const maxLineBytes = 2 << 20 // 2 MiB per JSON-RPC frame
	linesCh := make(chan readEvent, 16)
	go func() {
		defer close(linesCh)
		br := bufio.NewReaderSize(r, 64*1024)
		for {
			line, err := readBoundedLine(br, maxLineBytes)
			select {
			case linesCh <- readEvent{line: line, err: err}:
			case <-serveCtx.Done():
				return
			}
			if err != nil && !errors.Is(err, errLineTooLong) {
				return
			}
		}
	}()

	for {
		var ev readEvent
		var ok bool
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ev, ok = <-linesCh:
			if !ok {
				return nil
			}
		}
		if ev.err != nil {
			if errors.Is(ev.err, io.EOF) {
				wg.Wait()
				return nil
			}
			if errors.Is(ev.err, errLineTooLong) {
				if err := writeResp(rpcResponse{
					JSONRPC: "2.0",
					ID:      json.RawMessage("null"),
					Error:   &rpcError{Code: -32600, Message: "request exceeds maximum size"},
				}); err != nil {
					return err
				}
				continue
			}
			return ev.err
		}
		trimmed := strings.TrimSpace(ev.line)
		if trimmed == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(trimmed), &req); err != nil {
			if err := writeResp(rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: -32700, Message: "parse error"},
			}); err != nil {
				return err
			}
			continue
		}
		isNotification := len(req.ID) == 0
		if isNotification {
			if req.JSONRPC == "2.0" && req.Method == "notifications/cancelled" {
				var p struct {
					RequestID json.RawMessage `json:"requestId"`
				}
				if json.Unmarshal(req.Params, &p) == nil {
					if key, valid := isValidRequestID(p.RequestID); valid {
						inflightMu.Lock()
						cancelFn := inflight[key]
						inflightMu.Unlock()
						if cancelFn != nil {
							cancelFn()
						}
					}
				}
			}
			continue
		}
		idKey, validID := isValidRequestID(req.ID)
		if req.JSONRPC != "2.0" || req.Method == "" || !validID {
			respID := req.ID
			if !validID {
				respID = json.RawMessage("null")
			}
			if err := writeResp(rpcResponse{
				JSONRPC: "2.0",
				ID:      respID,
				Error:   &rpcError{Code: -32600, Message: "invalid JSON-RPC 2.0 request"},
			}); err != nil {
				return err
			}
			continue
		}
		if req.Method == "tools/call" {
			var p struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
				Meta      json.RawMessage `json:"_meta"`
			}
			if err := json.Unmarshal(req.Params, &p); err != nil || strings.TrimSpace(p.Name) == "" {
				if err := writeResp(rpcResponse{
					JSONRPC: "2.0",
					ID:      req.ID,
					Error:   &rpcError{Code: -32602, Message: "invalid tools/call params"},
				}); err != nil {
					return err
				}
				continue
			}
			if !isKnownTool(p.Name) {
				if err := writeResp(rpcResponse{
					JSONRPC: "2.0",
					ID:      req.ID,
					Error:   &rpcError{Code: -32602, Message: "unknown tool: " + p.Name},
				}); err != nil {
					return err
				}
				continue
			}
			if s.Handle == nil {
				if err := writeResp(rpcResponse{
					JSONRPC: "2.0",
					ID:      req.ID,
					Error:   &rpcError{Code: -32603, Message: "tool handler not configured"},
				}); err != nil {
					return err
				}
				continue
			}
			toolCtx, toolCancel := context.WithCancel(context.WithValue(serveCtx, threadKey{}, threadOf(p.Meta)))
			inflightMu.Lock()
			inflight[idKey] = toolCancel
			inflightMu.Unlock()
			reqID := append(json.RawMessage(nil), req.ID...)
			toolName := p.Name
			toolArgs := append(json.RawMessage(nil), p.Arguments...)
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() {
					inflightMu.Lock()
					delete(inflight, idKey)
					inflightMu.Unlock()
					toolCancel()
				}()
				res := s.Handle(toolCtx, toolName, toolArgs)
				if serveCtx.Err() != nil {
					return
				}
				raw, err := json.Marshal(res.Payload)
				if err != nil {
					_ = writeResp(rpcResponse{
						JSONRPC: "2.0",
						ID:      reqID,
						Error:   &rpcError{Code: -32603, Message: "failed to encode tool result"},
					})
					return
				}
				_ = writeResp(rpcResponse{
					JSONRPC: "2.0",
					ID:      reqID,
					Result: map[string]any{
						"content": []map[string]any{
							{"type": "text", "text": string(raw)},
						},
						"isError": res.IsError,
					},
				})
			}()
			continue
		}
		resp := s.dispatchSync(req)
		if err := writeResp(resp); err != nil {
			return err
		}
	}
}

var errLineTooLong = errors.New("line too long")

func readBoundedLine(br *bufio.Reader, limit int) (string, error) {
	var b strings.Builder
	for {
		frag, isPrefix, err := br.ReadLine()
		if err != nil {
			if errors.Is(err, io.EOF) && b.Len() > 0 {
				return b.String(), nil
			}
			return "", err
		}
		if b.Len()+len(frag) > limit {
			for isPrefix {
				_, isPrefix, err = br.ReadLine()
				if err != nil {
					if errors.Is(err, io.EOF) {
						return "", errLineTooLong
					}
					return "", err
				}
			}
			return "", errLineTooLong
		}
		b.Write(frag)
		if !isPrefix {
			return b.String(), nil
		}
	}
}

func (s *Server) dispatchSync(req rpcRequest) rpcResponse {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		proto := DefaultProtocolVersion
		for _, v := range SupportedProtocolVersions {
			if p.ProtocolVersion == v {
				proto = v
				break
			}
		}
		name := s.Name
		if name == "" {
			name = "wmux"
		}
		ver := s.Version
		if ver == "" {
			ver = "dev"
		}
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": proto,
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    name,
					"version": ver,
				},
			},
		}

	case "ping":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}

	case "tools/list":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": ToolDefinitions()},
		}

	default:
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: "method not found: " + req.Method},
		}
	}
}

func isKnownTool(name string) bool {
	for _, t := range ToolDefinitions() {
		if t.Name == name {
			return true
		}
	}
	return false
}
