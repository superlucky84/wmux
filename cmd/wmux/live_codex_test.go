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
	"github.com/superlucky84/wmux/internal/providers/codex"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
)

// TestLiveCodexDeliveryThroughTheProduct runs the whole product path against a real Codex TUI in an owned tmux
// server: join from inside the CLI, a direct instruction, delivery through the native queue, and the observer
// linking the user message, the task and the reply. It calls the model, so it only runs with WMUX_LIVE_CODEX=1.
func TestLiveCodexDeliveryThroughTheProduct(t *testing.T) {
	if os.Getenv("WMUX_LIVE_CODEX") != "1" {
		t.Skip("set WMUX_LIVE_CODEX=1 to run against the real Codex CLI (calls the model)")
	}
	project := os.Getenv("WMUX_LIVE_CODEX_PROJECT")
	if project == "" {
		t.Fatal("WMUX_LIVE_CODEX_PROJECT must name a folder Codex already trusts")
	}
	dir, err := os.MkdirTemp("/tmp", "wmux-lc-")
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

	adapter := codex.New()
	adapter.Dir = project
	defer adapter.Close()
	d := &daemon.Daemon{Home: home, Version: version, Interval: 200 * time.Millisecond, Adapters: map[string]controller.Adapter{"codex": adapter}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	defer func() { cancel(); <-done }()
	<-d.Ready()

	tmux("-f", "/dev/null", "new-session", "-d", "-s", "w", "-x", "140", "-y", "45", "-c", project, "env", "WMUX_HOME="+home, "codex")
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
	wait("codex ready", 60, func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", "w:0.0"), "›") })
	time.Sleep(2 * time.Second)

	out, err := runCLI(binary, home, "tower", "create", "live", "--tmux-socket", socket)
	if err != nil {
		t.Fatalf("tower: %v %s", err, out)
	}
	tower := strings.Fields(out)[0]
	pane := strings.TrimSpace(tmux("display-message", "-p", "-t", "w:0.0", "#{pane_id}"))
	out, err = runCLI(binary, home, "session", "invite", "--tower", tower, "--pane", pane, "--alias", "A")
	if err != nil {
		t.Fatalf("invite: %v %s", err, out)
	}
	code := ""
	if i := strings.Index(out, "--code "); i >= 0 {
		code = strings.Fields(out[i+len("--code "):])[0]
	}
	if code == "" {
		t.Fatalf("no pairing code in %q", out)
	}
	// `!` runs a shell command from the Codex input box (own fixture only). Codex 0.172 runs it in its shared daemon,
	// so it inherits CODEX_THREAD_ID but not the pane; the pairing code ties the two. Codex does not pass arbitrary
	// variables such as WMUX_HOME to `!` commands, so the test names the state folder in the command itself.
	tmux("send-keys", "-t", "w:0.0", "-l", "!"+store.HomeEnv+"="+home+" "+binary+" join --code "+code)
	time.Sleep(400 * time.Millisecond)
	tmux("send-keys", "-t", "w:0.0", "Enter")
	var ref controller.SessionRef
	var binding controller.Binding
	wait("pairing confirmed", 60, func() bool {
		towers, _ := d.Service().Towers(context.Background())
		for _, tw := range towers {
			for _, s := range tw.Sessions {
				if s.Alias == "A" && s.Epoch > 0 {
					ref = controller.SessionRef{SessionID: s.SessionID, Epoch: s.Epoch}
					binding, _ = d.Service().RecordedBinding(context.Background(), ref)
					return binding.NativeConversationID != ""
				}
			}
		}
		return false
	})

	client, _, err := transport.Dial(context.Background(), home, 0, "live-test")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	var registered map[string]string
	if err := client.Call(context.Background(), "instruction.direct", map[string]any{"controller_id": tower, "target": ref,
		"body": "Reply with exactly the word WMUXLIVEONE and nothing else."}, &registered); err != nil {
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
	var kinds []string
	rows, _ := db.Query("SELECT kind FROM events ORDER BY seq")
	for rows.Next() {
		var k string
		rows.Scan(&k)
		kinds = append(kinds, k)
	}
	rows.Close()
	evidence := map[string]any{"thread_bound": binding.NativeConversationID != "", "instruction_state": state, "receipt": strings.SplitN(receipt, ":", 2)[0],
		"task_state": taskState, "reply": reply, "events": kinds, "screen_tail": lastLines(tmux("capture-pane", "-p", "-t", "w:0.0"), 8)}
	data, _ := json.MarshalIndent(evidence, "", "  ")
	if path := os.Getenv("WMUX_LIVE_EVIDENCE"); path != "" {
		os.WriteFile(path, append(data, '\n'), 0o600)
	}
	if !strings.HasPrefix(receipt, "codex-queue:") || !strings.Contains(reply, "WMUXLIVEONE") || taskState != string(controller.TaskCompletionPending) {
		t.Fatalf("evidence %s", data)
	}
}

func runCLI(binary, home string, args ...string) (string, error) {
	cmd := exec.Command(binary, args...)
	cmd.Env = append(os.Environ(), store.HomeEnv+"="+home)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func lastLines(s string, n int) []string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}
