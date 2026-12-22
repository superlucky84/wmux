package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/claude"
	"github.com/superlucky84/wmux/internal/providers/codex"
)

// The Phase 5 gate checks (DESIGN 5.10): what the CLIs do in the states wmux must not write into. They call the
// models, so they only run with WMUX_LIVE_GATES=1, in own tmux servers and the test folders.

type gateTmux struct {
	t      *testing.T
	socket string
}

func (g gateTmux) run(args ...string) string {
	out, _ := exec.Command("tmux", append([]string{"-S", g.socket}, args...)...).CombinedOutput()
	return string(out)
}

func (g gateTmux) screen() string { return g.run("capture-pane", "-p", "-t", "w:0.0") }

func (g gateTmux) typeLine(text string) {
	g.run("send-keys", "-t", "w:0.0", "-l", text)
	time.Sleep(400 * time.Millisecond)
	g.run("send-keys", "-t", "w:0.0", "Enter")
}

func (g gateTmux) wait(what string, seconds int, check func() bool) bool {
	for i := 0; i < seconds*5; i++ {
		if check() {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	g.t.Logf("timed out: %s\n%s", what, g.screen())
	return false
}

func newGateTmux(t *testing.T, project string, argv ...string) gateTmux {
	dir, err := os.MkdirTemp("/tmp", "wmux-gt-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	g := gateTmux{t: t, socket: filepath.Join(dir, "s")}
	t.Cleanup(func() { g.run("kill-server") })
	g.run(append([]string{"-f", "/dev/null", "new-session", "-d", "-s", "w", "-x", "150", "-y", "45", "-c", project}, argv...)...)
	return g
}

func TestLiveCodexQueueWhileApprovalIsPending(t *testing.T) {
	if os.Getenv("WMUX_LIVE_GATES") != "1" {
		t.Skip("set WMUX_LIVE_GATES=1 (calls the model)")
	}
	project := os.Getenv("WMUX_LIVE_CODEX_PROJECT")
	g := newGateTmux(t, project, "codex", "-a", "on-request", "-s", "read-only")
	if !g.wait("codex ready", 60, func() bool { return strings.Contains(g.screen(), "›") }) {
		t.Fatal("codex did not start")
	}
	time.Sleep(2 * time.Second)
	threadFile := filepath.Join(t.TempDir(), "thread")
	g.typeLine("!echo $CODEX_THREAD_ID > " + threadFile)
	var thread string
	g.wait("thread id", 30, func() bool {
		data, _ := os.ReadFile(threadFile)
		thread = strings.TrimSpace(string(data))
		return thread != ""
	})
	adapter := codex.New()
	adapter.Dir = project
	defer adapter.Close()
	time.Sleep(2 * time.Second)
	g.typeLine("Create the file wmux-gate.txt in this folder with the shell command `touch wmux-gate.txt`. Ask for approval if needed.")
	evidence := map[string]any{"codex": "0.172.0"}
	// The TUI shows the approval prompt; whether the rollout records a wait is a separate finding.
	waiting := g.wait("approval prompt", 120, func() bool { return strings.Contains(g.screen(), "Would you like to run") })
	s0, _ := adapter.State(thread)
	evidence["approval_prompt_on_screen"], evidence["rollout_reports_waiting"], evidence["rollout_reports_working"] = waiting, s0.Waiting, s0.Working
	screenWaiting := lastLines(g.screen(), 12)
	ready, reason, _ := adapter.Ready(context.Background(), providers.Target{NativeID: thread})
	evidence["ready_while_waiting"], evidence["ready_reason"] = ready, reason
	if !waiting {
		data, _ := json.MarshalIndent(map[string]any{"evidence": evidence, "screen": screenWaiting}, "", " ")
		t.Fatalf("no approval wait seen: %s", data)
	}
	// Add a queue item while the approval prompt is open: it must neither answer the prompt nor start now.
	result, err := adapter.Submit(context.Background(), providers.SubmitRequest{AttemptID: "gate-attempt-1",
		Target: providers.Target{NativeID: thread}, Payload: "Reply with exactly the word WMUXGATETWO and nothing else."})
	evidence["submit_outcome"], evidence["submit_error"] = result.Outcome, err != nil
	time.Sleep(5 * time.Second)
	evidence["prompt_still_open_after_add"] = strings.Contains(g.screen(), "Would you like to run")
	pending, _, _ := adapter.LookupReceipt(context.Background(), providers.SubmitRequest{AttemptID: "gate-attempt-1", Target: providers.Target{NativeID: thread}})
	evidence["receipt_while_waiting"] = strings.SplitN(pending, ":", 2)[0]
	screenAfterAdd := lastLines(g.screen(), 12)
	// Approve the command (fixture pane only), let the turn end, then the queued item runs as its own turn.
	g.run("send-keys", "-t", "w:0.0", "y")
	completed := g.wait("first turn done and queued item answered", 180, func() bool {
		data, _ := os.ReadFile(filepath.Join(project, "wmux-gate.txt"))
		_ = data
		r, ok, _ := adapter.LookupReceipt(context.Background(), providers.SubmitRequest{AttemptID: "gate-attempt-1", Target: providers.Target{NativeID: thread}})
		st, _ := adapter.State(thread)
		return ok && strings.HasPrefix(r, "codex-rollout:") && st.Seen && !st.Working
	})
	receipt, _, _ := adapter.LookupReceipt(context.Background(), providers.SubmitRequest{AttemptID: "gate-attempt-1", Target: providers.Target{NativeID: thread}})
	evidence["receipt_after"] = strings.SplitN(receipt, ":", 2)[0]
	evidence["queued_turn_completed"] = completed
	evidence["screen_tail"] = lastLines(g.screen(), 10)
	evidence["screen_while_waiting"], evidence["screen_after_add"] = screenWaiting, screenAfterAdd
	os.Remove(filepath.Join(project, "wmux-gate.txt"))
	data, _ := json.MarshalIndent(evidence, "", "  ")
	data = homeless(data) // the repository is public: screens name the test folder under the home directory
	t.Logf("%s", data)
	if path := os.Getenv("WMUX_LIVE_EVIDENCE"); path != "" {
		os.WriteFile(path, append(data, '\n'), 0o600)
	}
}

func TestLiveClaudeStatusDuringAPermissionPrompt(t *testing.T) {
	if os.Getenv("WMUX_LIVE_GATES") != "1" {
		t.Skip("set WMUX_LIVE_GATES=1 (calls the model)")
	}
	project := os.Getenv("WMUX_LIVE_CLAUDE_PROJECT")
	g := newGateTmux(t, project, "claude", "--tools", "Bash", "--permission-mode", "manual", "--strict-mcp-config", "--effort", "low")
	if !g.wait("claude ready", 60, func() bool { return strings.Contains(g.screen(), "❯") }) {
		t.Fatal("claude did not start")
	}
	time.Sleep(2 * time.Second)
	adapter := claude.New()
	pid := strings.TrimSpace(g.run("display-message", "-p", "-t", "w:0.0", "#{pane_pid}"))
	var session string
	g.wait("registry", 30, func() bool {
		data, err := os.ReadFile(filepath.Join(adapter.Root, "sessions", pid+".json"))
		var e struct {
			SessionID string `json:"sessionId"`
		}
		json.Unmarshal(data, &e)
		session = e.SessionID
		return err == nil && session != ""
	})
	g.typeLine("Run the bash command `touch wmux-gate-claude.txt` now.")
	evidence := map[string]any{"claude_code": "2.1.326"}
	var statuses []string
	prompted := g.wait("permission prompt", 120, func() bool {
		status, _, _ := adapter.Status(session)
		if len(statuses) == 0 || statuses[len(statuses)-1] != status {
			statuses = append(statuses, status)
		}
		screen := g.screen()
		return strings.Contains(screen, "Do you want") || strings.Contains(screen, "Allow") || strings.Contains(screen, "permission")
	})
	time.Sleep(2 * time.Second)
	status, _, _ := adapter.Status(session)
	ready, reason, _ := adapter.Ready(context.Background(), providers.Target{NativeID: session})
	evidence["prompt_seen"], evidence["status_during_prompt"], evidence["statuses_seen"] = prompted, status, statuses
	evidence["ready_during_prompt"], evidence["ready_reason"] = ready, reason
	evidence["screen_during_prompt"] = lastLines(g.screen(), 10)
	g.run("send-keys", "-t", "w:0.0", "Escape")
	idle := g.wait("idle after deny", 60, func() bool {
		s, _, _ := adapter.Status(session)
		return s == "idle"
	})
	evidence["idle_after_deny"] = idle
	os.Remove(filepath.Join(project, "wmux-gate-claude.txt"))
	data, _ := json.MarshalIndent(evidence, "", "  ")
	data = homeless(data) // the repository is public: screens name the test folder under the home directory
	t.Logf("%s", data)
	if path := os.Getenv("WMUX_LIVE_EVIDENCE"); path != "" {
		os.WriteFile(path, append(data, '\n'), 0o600)
	}
	if prompted && ready {
		t.Fatal("wmux would write into a permission prompt")
	}
}

// homeless replaces the home directory with ~ in evidence written from screens.
func homeless(data []byte) []byte {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return data
	}
	return bytes.ReplaceAll(data, []byte(home), []byte("~"))
}

// TestLiveClaudeShellStatusTakesAPeerMessage checks registry status "shell" (a turn ended while a background shell it
// started still runs): the prompt is open, a peer message becomes its own turn at once, and the shell keeps running.
func TestLiveClaudeShellStatusTakesAPeerMessage(t *testing.T) {
	if os.Getenv("WMUX_LIVE_GATES") != "1" {
		t.Skip("set WMUX_LIVE_GATES=1 (calls the model)")
	}
	project := os.Getenv("WMUX_LIVE_CLAUDE_PROJECT")
	if project == "" {
		t.Fatal("WMUX_LIVE_CLAUDE_PROJECT must name the test folder")
	}
	const sleeper = "sleep 917"
	t.Cleanup(func() { exec.Command("pkill", "-f", "^"+sleeper+"$").Run() })
	g := newGateTmux(t, project, "claude", "--tools", "Bash", "--allowedTools", "Bash(sleep:*)", "--strict-mcp-config", "--model", "haiku")
	if !g.wait("claude ready", 60, func() bool { return strings.Contains(g.screen(), "❯") }) {
		t.Fatal("claude did not start")
	}
	time.Sleep(2 * time.Second)
	adapter := claude.New()
	pid := strings.TrimSpace(g.run("display-message", "-p", "-t", "w:0.0", "#{pane_pid}"))
	var session, version string
	g.wait("registry", 30, func() bool {
		data, err := os.ReadFile(filepath.Join(adapter.Root, "sessions", pid+".json"))
		var e struct {
			SessionID string `json:"sessionId"`
			Version   string `json:"version"`
		}
		json.Unmarshal(data, &e)
		session, version = e.SessionID, e.Version
		return err == nil && session != ""
	})
	var statuses []string
	track := func() string {
		status, _, _ := adapter.Status(session)
		if len(statuses) == 0 || statuses[len(statuses)-1] != status {
			statuses = append(statuses, status)
		}
		return status
	}
	g.typeLine("Use the Bash tool with run_in_background set to true to run exactly `" + sleeper + "`. Do not wait for it or check on it. Then reply with exactly the word STARTED.")
	evidence := map[string]any{"claude_code": version}
	shell := g.wait("shell status", 180, func() bool { return track() == "shell" })
	time.Sleep(2 * time.Second)
	track()
	evidence["shell_status_seen"], evidence["screen_at_shell"] = shell, lastLines(g.screen(), 6)
	ready, reason, _ := adapter.Ready(context.Background(), providers.Target{NativeID: session})
	evidence["ready_at_shell"], evidence["ready_reason"] = ready, reason
	if !shell || !ready {
		evidence["statuses_seen"] = statuses
		data, _ := json.MarshalIndent(evidence, "", "  ")
		t.Fatalf("not in shell status or not ready: %s", homeless(data))
	}
	attempt := "live-shell-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	result, err := adapter.Submit(context.Background(), providers.SubmitRequest{AttemptID: attempt, InstructionID: "live-shell",
		Target:  providers.Target{SessionID: "live", Epoch: 1, NativeID: session},
		Payload: "Reply with exactly the word WMUXSHELLPEER and nothing else. Do not run any tools."})
	evidence["submit_outcome"], evidence["submit_reason"] = result.Outcome, result.Reason
	evidence["receipt_kind"] = strings.SplitN(result.ReceiptID, ":", 2)[0]
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	receipt := strings.TrimPrefix(result.ReceiptID, "claude-transcript:")
	var reply string
	replied := g.wait("reply", 120, func() bool {
		track()
		records, _, _ := adapter.Records(session, 0)
		after := false
		for _, rec := range records {
			if rec.UUID == receipt || (rec.Type == "user" && rec.PeerMessageID == claude.MessageID(attempt)) {
				after = true
			}
			if after && rec.Type == "assistant" && strings.Contains(rec.Text, "WMUXSHELLPEER") {
				reply = rec.Text
				return true
			}
		}
		return false
	})
	back := g.wait("shell status after the reply", 60, func() bool { return track() == "shell" })
	stillRunning := exec.Command("pgrep", "-f", "^"+sleeper+"$").Run() == nil
	evidence["reply"], evidence["shell_after_reply"], evidence["background_shell_still_running"] = reply, back, stillRunning
	evidence["statuses_seen"], evidence["screen_after_reply"] = statuses, lastLines(g.screen(), 8)
	data, _ := json.MarshalIndent(evidence, "", "  ")
	data = homeless(data)
	t.Logf("%s", data)
	if path := os.Getenv("WMUX_LIVE_EVIDENCE"); path != "" {
		os.WriteFile(path, append(data, '\n'), 0o600)
	}
	if result.Outcome != providers.Accepted || !replied || !back || !stillRunning {
		t.Fatalf("evidence %s", data)
	}
}
