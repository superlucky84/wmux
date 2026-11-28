package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/providers/claude"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
)

// TestLiveClaudeDeliveryThroughTheProduct joins a real Claude Code TUI from inside its `!` shell, delivers a direct
// instruction as a peer message at idle and checks start, receipt and reply. It calls the model, so it only runs
// with WMUX_LIVE_CLAUDE=1. WMUX_LIVE_CLAUDE_PROJECT names the test folder.
func TestLiveClaudeDeliveryThroughTheProduct(t *testing.T) {
	if os.Getenv("WMUX_LIVE_CLAUDE") != "1" {
		t.Skip("set WMUX_LIVE_CLAUDE=1 to run against the real Claude Code CLI (calls the model)")
	}
	project := os.Getenv("WMUX_LIVE_CLAUDE_PROJECT")
	if project == "" {
		t.Fatal("WMUX_LIVE_CLAUDE_PROJECT must name the test folder")
	}
	dir, err := os.MkdirTemp("/tmp", "wmux-lk-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	home, socket := filepath.Join(dir, "home"), filepath.Join(dir, "tmux.sock")
	t.Setenv(store.HomeEnv, home)
	t.Setenv("TMUX", "")
	binary := filepath.Join(dir, "wmux")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build wmux: %v %s", err, out)
	}
	tmux := func(args ...string) string {
		out, _ := exec.Command("tmux", append([]string{"-S", socket}, args...)...).CombinedOutput()
		return string(out)
	}
	defer tmux("kill-server")
	safe := []string{"--safe-mode", "--tools", "", "--effort", "low", "--strict-mcp-config"}
	d := &daemon.Daemon{Home: home, Version: version, Interval: 200 * time.Millisecond, Adapters: map[string]controller.Adapter{"claude": claude.New()},
		Launch: func(provider, native string, resume bool) []string {
			return append([]string{"claude", "--resume", native}, safe...)
		}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	defer func() { cancel(); <-done }()
	<-d.Ready()

	tmux("-f", "/dev/null", "new-session", "-d", "-s", "w", "-x", "150", "-y", "50", "-c", project, "env", "WMUX_HOME="+home, "claude",
		"--name", "wmux-live", "--safe-mode", "--tools", "", "--effort", "low", "--strict-mcp-config")
	wait := func(what string, seconds int, check func() bool) {
		t.Helper()
		for i := 0; i < seconds*5; i++ {
			if check() {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatalf("timed out: %s\n%s", what, tmux("capture-pane", "-p", "-t", "w:0.0"))
	}
	wait("claude ready", 60, func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", "w:0.0"), "❯") })
	time.Sleep(2 * time.Second)
	out, err := runCLI(binary, home, "tower", "create", "live", "--tmux-socket", socket)
	if err != nil {
		t.Fatalf("tower: %v %s", err, out)
	}
	tower := strings.Fields(out)[0]
	tmux("send-keys", "-t", "w:0.0", "-l", "!"+store.HomeEnv+"="+home+" "+binary+" join --tower "+tower+" --alias K")
	time.Sleep(400 * time.Millisecond)
	tmux("send-keys", "-t", "w:0.0", "Enter")
	var ref controller.SessionRef
	var binding controller.Binding
	wait("join", 60, func() bool {
		towers, _ := d.Service().Towers(context.Background())
		for _, tw := range towers {
			for _, s := range tw.Sessions {
				if s.Alias == "K" && s.Epoch > 0 {
					ref = controller.SessionRef{SessionID: s.SessionID, Epoch: s.Epoch}
					binding, _ = d.Service().RecordedBinding(context.Background(), ref)
					return binding.NativeConversationID != ""
				}
			}
		}
		return false
	})
	// Let the `!` command (and any reply Claude gives to it) finish before the delivery.
	wait("idle after join", 90, func() bool {
		status, _, err := claude.New().Status(binding.NativeConversationID)
		return err == nil && status == "idle"
	})
	time.Sleep(2 * time.Second)

	client, _, err := transport.Dial(context.Background(), home, 0, "live-test")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	var registered map[string]string
	if err := client.Call(context.Background(), "instruction.direct", map[string]any{"controller_id": tower, "target": ref,
		"body": "Reply with exactly the word WMUXLIVEPEER and nothing else."}, &registered); err != nil {
		t.Fatal(err)
	}
	id := registered["instruction_id"]
	db, err := sql.Open("sqlite", "file:"+filepath.Join(home, store.DatabaseName)+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var state, startedTask string
	wait("instruction started", 120, func() bool {
		db.QueryRow("SELECT state, coalesce(started_task_run_id, '') FROM instructions WHERE instruction_id = ?", id).Scan(&state, &startedTask)
		return state == "started"
	})
	var reply, taskState string
	wait("reply captured", 120, func() bool {
		db.QueryRow(`SELECT coalesce((SELECT content FROM reply_snapshots WHERE task_run_id = t.task_run_id), ''), t.state
FROM task_runs t WHERE t.task_run_id = ?`, startedTask).Scan(&reply, &taskState)
		return reply != ""
	})
	var receipt string
	db.QueryRow("SELECT receipt_id FROM dispatch_attempts WHERE instruction_id = ?", id).Scan(&receipt)
	evidence := map[string]any{"session_bound": binding.NativeConversationID != "", "agent_pid_bound": binding.AgentPID > 0,
		"instruction_state": state, "receipt_kind": strings.SplitN(receipt, ":", 2)[0], "task_state": taskState, "reply": reply,
		"screen_tail": lastLines(tmux("capture-pane", "-p", "-t", "w:0.0"), 8)}
	data, _ := json.MarshalIndent(evidence, "", "  ")
	if path := os.Getenv("WMUX_LIVE_EVIDENCE"); path != "" {
		os.WriteFile(path, append(data, '\n'), 0o600)
	}
	if !strings.HasPrefix(receipt, "claude-transcript:") || !strings.Contains(reply, "WMUXLIVEPEER") || taskState != string(controller.TaskCompletionPending) {
		t.Fatalf("evidence %s", data)
	}
	if os.Getenv("WMUX_LIVE_CLAUDE_RESTART") != "1" {
		return
	}
	// Restart: wmux stops the idle CLI and opens the same conversation again; the next instruction sees the earlier turn.
	wait("idle before restart", 60, func() bool {
		status, _, err := claude.New().Status(binding.NativeConversationID)
		return err == nil && status == "idle"
	})
	time.Sleep(3 * time.Second)
	out, err = runCLI(binary, home, "session", "restart", "--tower", tower, "--session", ref.SessionID, "--confirm")
	if err != nil {
		t.Fatalf("restart: %v %s", err, out)
	}
	var restarted controller.SessionRef
	var after controller.Binding
	towers, _ := d.Service().Towers(context.Background())
	for _, tw := range towers {
		for _, s := range tw.Sessions {
			if s.SessionID == ref.SessionID {
				restarted = controller.SessionRef{SessionID: s.SessionID, Epoch: s.Epoch}
			}
		}
	}
	after, _ = d.Service().RecordedBinding(context.Background(), restarted)
	wait("idle after restart", 90, func() bool {
		status, _, err := claude.New().Status(after.NativeConversationID)
		return err == nil && status == "idle"
	})
	time.Sleep(2 * time.Second)
	if err := client.Call(context.Background(), "instruction.direct", map[string]any{"controller_id": tower, "target": restarted,
		"body": "Reply with exactly the word you replied with in your previous answer, followed by the digit 2, and nothing else."}, &registered); err != nil {
		t.Fatal(err)
	}
	second := registered["instruction_id"]
	wait("second instruction started", 120, func() bool {
		db.QueryRow("SELECT state, coalesce(started_task_run_id, '') FROM instructions WHERE instruction_id = ?", second).Scan(&state, &startedTask)
		return state == "started"
	})
	reply = ""
	wait("second reply", 120, func() bool {
		db.QueryRow("SELECT coalesce((SELECT content FROM reply_snapshots WHERE task_run_id = ?), '')", startedTask).Scan(&reply)
		return reply != ""
	})
	evidence["restart"] = map[string]any{"epoch_before": ref.Epoch, "epoch_after": restarted.Epoch,
		"same_conversation": after.NativeConversationID == binding.NativeConversationID, "new_cli_process": after.AgentPID != binding.AgentPID,
		"reply_after_restart": reply}
	data, _ = json.MarshalIndent(evidence, "", "  ")
	if path := os.Getenv("WMUX_LIVE_EVIDENCE"); path != "" {
		os.WriteFile(path, append(data, '\n'), 0o600)
	}
	if restarted.Epoch != ref.Epoch+1 || after.NativeConversationID != binding.NativeConversationID || !strings.Contains(reply, "WMUXLIVEPEER2") {
		t.Fatalf("restart evidence %s", data)
	}
}
