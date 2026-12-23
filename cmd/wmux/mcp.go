package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/i18n"
	"github.com/superlucky84/wmux/internal/mcp"
	"github.com/superlucky84/wmux/internal/providers/codex"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
)

const mcpHelp = `  mcp                  에이전트용 stdio MCP 서버 실행 (wmux_peers·tell·handoff·report·inbox·receive)
  mcp config           Claude Code · Codex · Antigravity용 MCP 등록 스니펫 출력 (읽기 전용)`

func runMCP(args []string, in io.Reader, out io.Writer) error {
	if len(args) > 0 && args[0] == "config" {
		if len(args) != 1 {
			return errors.New(i18n.T("사용법: wmux mcp config", "usage: wmux mcp config"))
		}
		return printMCPConfig(out)
	}
	flags := flag.NewFlagSet("mcp", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New(i18n.T("사용법: wmux mcp [config]", "usage: wmux mcp [config]"))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := &mcp.Server{
		Name:    "wmux",
		Version: version,
		Handle:  handleMCPTool,
	}
	err := srv.Serve(ctx, in, out)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func posixSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func printMCPConfig(out io.Writer) error {
	self := "wmux"
	if p, err := os.Executable(); err == nil && strings.TrimSpace(p) != "" {
		self = p
	}
	return writeMCPConfigSnippets(out, self)
}

func writeMCPConfigSnippets(out io.Writer, bin string) error {
	shellBin := posixSingleQuote(bin)
	jsonBin, err := json.Marshal(bin)
	if err != nil {
		return err
	}
	agyCfg := map[string]any{
		"mcpServers": map[string]any{
			"wmux": map[string]any{
				"command": bin,
				"args":    []string{"mcp"},
			},
		},
	}
	agyJSON, err := json.MarshalIndent(agyCfg, "", "  ")
	if err != nil {
		return err
	}
	claudeHdr := i18n.T(
		"# Claude Code (셸에서 직접 실행 — 설정 파일은 자동 수정하지 않습니다):",
		"# Claude Code (read-only snippet — run in your shell):",
	)
	fmt.Fprintf(out, "%s\n"+
		"claude mcp add wmux -- %s mcp\n\n"+
		"# Codex CLI (~/.codex/config.toml):\n"+
		"[mcp_servers.wmux]\n"+
		"command = %s\n"+
		"args = [\"mcp\"]\n\n"+
		"# Antigravity (~/.gemini/config/mcp_config.json):\n"+
		"%s\n", claudeHdr, shellBin, string(jsonBin), string(agyJSON))
	return nil
}

func decodeStrictArgs(raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		trimmed = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return &cliAgentError{
			code:            "invalid_args",
			reason:          fmt.Sprintf("invalid tool arguments: %v", err),
			suggestedAction: "Check the tool inputSchema and retry with valid JSON arguments.",
		}
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return &cliAgentError{
			code:            "invalid_args",
			reason:          "unexpected trailing tokens in tool arguments",
			suggestedAction: "Pass a single JSON object as tool arguments.",
		}
	}
	return nil
}

func mcpToolErr(err error) mcp.ToolResult {
	return mcp.ToolResult{
		Payload: buildAgentErrorPayload(err),
		IsError: true,
	}
}

func agentClientContext(ctx context.Context) (*transport.Client, error) {
	home, err := store.DefaultHome()
	if err != nil {
		return nil, err
	}
	return connectContext(ctx, home)
}

// mcpEnv is agentEnv with the conversation Codex names in each call. Codex runs this server in its shared daemon,
// neither below the caller's screen nor with CODEX_THREAD_ID (issue #13).
func mcpEnv(ctx context.Context) map[string]string {
	env := agentEnv()
	if id := mcp.ThreadID(ctx); id != "" {
		env[codex.ThreadEnv] = id
	}
	return env
}

func handleMCPTool(ctx context.Context, name string, rawArgs json.RawMessage) mcp.ToolResult {
	switch name {
	case "wmux_peers":
		var p struct{}
		if err := decodeStrictArgs(rawArgs, &p); err != nil {
			return mcpToolErr(err)
		}
		client, err := agentClientContext(ctx)
		if err != nil {
			return mcpToolErr(err)
		}
		defer client.Close()
		var peers []controller.Peer
		if err := callDaemonContext(ctx, client, 10*time.Second, "agent.peers", map[string]any{"native_env": mcpEnv(ctx)}, &peers); err != nil {
			return mcpToolErr(err)
		}
		if peers == nil {
			peers = []controller.Peer{}
		}
		return mcp.ToolResult{Payload: agentPeersOutput{OK: true, Peers: peers}}

	case "wmux_inbox":
		var p struct{}
		if err := decodeStrictArgs(rawArgs, &p); err != nil {
			return mcpToolErr(err)
		}
		client, err := agentClientContext(ctx)
		if err != nil {
			return mcpToolErr(err)
		}
		defer client.Close()
		var messages []controller.InboxMessage
		if err := callDaemonContext(ctx, client, 10*time.Second, "agent.inbox", map[string]any{"native_env": mcpEnv(ctx)}, &messages); err != nil {
			return mcpToolErr(err)
		}
		if messages == nil {
			messages = []controller.InboxMessage{}
		}
		return mcp.ToolResult{Payload: agentInboxOutput{OK: true, Messages: messages}}

	case "wmux_tell":
		var p struct {
			To   string `json:"to"`
			Body string `json:"body"`
		}
		if err := decodeStrictArgs(rawArgs, &p); err != nil {
			return mcpToolErr(err)
		}
		to := strings.TrimSpace(p.To)
		body := strings.TrimSpace(p.Body)
		if to == "" || body == "" {
			return mcpToolErr(&cliAgentError{
				code:            "invalid_args",
				reason:          "both 'to' and 'body' are required for wmux_tell",
				suggestedAction: "Provide a target peer alias in 'to' and a non-empty 'body'.",
			})
		}
		if len(body) > controller.MaxPlanBody {
			return mcpToolErr(&cliAgentError{
				code:            "invalid_args",
				reason:          fmt.Sprintf("body exceeds %d bytes (%d bytes)", controller.MaxPlanBody, len(body)),
				suggestedAction: "Shorten the message to 8 KiB or less.",
			})
		}
		client, err := agentClientContext(ctx)
		if err != nil {
			return mcpToolErr(err)
		}
		defer client.Close()
		var told controller.Told
		if err := callDaemonContext(ctx, client, 10*time.Second, "agent.tell", map[string]any{
			"to":         to,
			"body":       body,
			"native_env": mcpEnv(ctx),
		}, &told); err != nil {
			return mcpToolErr(err)
		}
		rem := told.Remaining
		stopped := told.Stopped
		outTo := told.To
		if outTo == "" {
			outTo = to
		}
		return mcp.ToolResult{Payload: agentMessageOutput{
			OK:                true,
			Command:           "tell",
			To:                outTo,
			InstructionID:     told.InstructionID,
			ConversationID:    told.ConversationID,
			RemainingMessages: &rem,
			Stopped:           &stopped,
		}}

	case "wmux_handoff":
		var p struct {
			ForInstructionID string `json:"for_instruction_id"`
			To               string `json:"to"`
			mcp.StructuredHandoff
		}
		if err := decodeStrictArgs(rawArgs, &p); err != nil {
			return mcpToolErr(err)
		}
		forID := strings.TrimSpace(p.ForInstructionID)
		to := strings.TrimSpace(p.To)
		if (forID == "" && to == "") || (forID != "" && to != "") {
			return mcpToolErr(&cliAgentError{
				code:            "invalid_args",
				reason:          "specify exactly one of 'for_instruction_id' or 'to'",
				suggestedAction: "Pass 'for_instruction_id' for an approved handoff chain, or 'to' for a direct peer handoff.",
			})
		}
		body, err := p.FormatBody()
		if err != nil {
			return mcpToolErr(&cliAgentError{
				code:            "invalid_args",
				reason:          err.Error(),
				suggestedAction: "Provide 'body' or structured fields (summary/files/verified/risks) within 8 KiB.",
			})
		}
		client, err := agentClientContext(ctx)
		if err != nil {
			return mcpToolErr(err)
		}
		defer client.Close()
		var told controller.Told
		if err := callDaemonContext(ctx, client, 10*time.Second, "agent.handoff", map[string]any{
			"to":             to,
			"instruction_id": forID,
			"body":           body,
			"native_env":     mcpEnv(ctx),
		}, &told); err != nil {
			return mcpToolErr(err)
		}
		rem := told.Remaining
		stopped := told.Stopped
		outTo := told.To
		if outTo == "" {
			outTo = to
		}
		return mcp.ToolResult{Payload: agentMessageOutput{
			OK:                true,
			Command:           "handoff",
			ForInstructionID:  forID,
			To:                outTo,
			InstructionID:     told.InstructionID,
			ConversationID:    told.ConversationID,
			RemainingMessages: &rem,
			Stopped:           &stopped,
		}}

	case "wmux_report":
		var p struct {
			ForInstructionID string `json:"for_instruction_id"`
			mcp.StructuredHandoff
		}
		if err := decodeStrictArgs(rawArgs, &p); err != nil {
			return mcpToolErr(err)
		}
		forID := strings.TrimSpace(p.ForInstructionID)
		if forID == "" {
			return mcpToolErr(&cliAgentError{
				code:            "invalid_args",
				reason:          "'for_instruction_id' is required for wmux_report",
				suggestedAction: "Pass the instruction ID from the handoff prompt in 'for_instruction_id'.",
			})
		}
		body, err := p.FormatBody()
		if err != nil {
			return mcpToolErr(&cliAgentError{
				code:            "invalid_args",
				reason:          err.Error(),
				suggestedAction: "Provide 'body' or structured fields (summary/files/verified/risks) within 8 KiB.",
			})
		}
		client, err := agentClientContext(ctx)
		if err != nil {
			return mcpToolErr(err)
		}
		defer client.Close()
		var told controller.Told
		if err := callDaemonContext(ctx, client, 10*time.Second, "agent.report", map[string]any{
			"instruction_id": forID,
			"body":           body,
			"native_env":     mcpEnv(ctx),
		}, &told); err != nil {
			return mcpToolErr(err)
		}
		return mcp.ToolResult{Payload: agentMessageOutput{
			OK:               true,
			Command:          "report",
			ForInstructionID: forID,
			InstructionID:    told.InstructionID,
		}}

	case "wmux_receive":
		var p struct {
			WaitSeconds *int `json:"wait_seconds"`
		}
		if err := decodeStrictArgs(rawArgs, &p); err != nil {
			return mcpToolErr(err)
		}
		waitSec := 30
		if p.WaitSeconds != nil {
			waitSec = *p.WaitSeconds
		}
		if waitSec < 0 || waitSec > 600 {
			return mcpToolErr(&cliAgentError{
				code:            "invalid_args",
				reason:          "wait_seconds must be between 0 and 600",
				suggestedAction: "Pass wait_seconds in [0, 600].",
			})
		}
		client, err := agentClientContext(ctx)
		if err != nil {
			return mcpToolErr(err)
		}
		defer client.Close()
		params := map[string]any{"native_env": agentEnv()}
		if addr := os.Getenv("ANTIGRAVITY_LS_ADDRESS"); addr != "" {
			params["ls_address"] = addr
		}
		if tok := os.Getenv("ANTIGRAVITY_CSRF_TOKEN"); tok != "" {
			params["csrf_token"] = tok
		}
		timeout := time.NewTimer(time.Duration(waitSec) * time.Second)
		defer timeout.Stop()
		poll := time.NewTicker(30 * time.Second)
		defer poll.Stop()
		for {
			var item controller.Received
			if err := callDaemonContext(ctx, client, 10*time.Second, "agent.receive", params, &item); err != nil {
				return mcpToolErr(err)
			}
			params["target"] = item.Target
			if item.AttemptID != "" {
				params["ack"] = item.AttemptID
				if err := callDaemonContext(ctx, client, 10*time.Second, "agent.receive", params, nil); err != nil {
					return mcpToolErr(err)
				}
				return mcp.ToolResult{Payload: map[string]any{
					"ok":         true,
					"received":   true,
					"attempt_id": item.AttemptID,
					"payload":    item.Payload,
				}}
			}
			if waitSec == 0 {
				return mcp.ToolResult{Payload: map[string]any{
					"ok":       true,
					"received": false,
				}}
			}
			select {
			case <-ctx.Done():
				return mcpToolErr(&cliAgentError{
					code:   "cancelled",
					reason: "receive cancelled",
				})
			case <-timeout.C:
				return mcp.ToolResult{Payload: map[string]any{
					"ok":       true,
					"received": false,
				}}
			case <-client.Events:
			case <-client.Resyncs:
			case <-poll.C:
			}
		}
	}
	return mcpToolErr(&cliAgentError{
		code:   "unknown_tool",
		reason: "unknown tool: " + name,
	})
}
