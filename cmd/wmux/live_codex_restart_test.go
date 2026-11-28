package main

import (
	"context"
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
)

// TestLiveCodexLaunchAndRestartKeepTheThread launches a real Codex TUI through wmux, pairs it, restarts it at idle
// and pairs the resumed TUI again. It sends no prompt to the model (only `!` shell commands), and only runs with
// WMUX_LIVE_CODEX_RESTART=1. WMUX_LIVE_CODEX_PROJECT names a folder Codex already trusts.
func TestLiveCodexLaunchAndRestartKeepTheThread(t *testing.T) {
	if os.Getenv("WMUX_LIVE_CODEX_RESTART") != "1" {
		t.Skip("set WMUX_LIVE_CODEX_RESTART=1 to run against the real Codex CLI (no model prompt)")
	}
	project := os.Getenv("WMUX_LIVE_CODEX_PROJECT")
	if project == "" {
		t.Fatal("WMUX_LIVE_CODEX_PROJECT must name a folder Codex already trusts")
	}
	dir, err := os.MkdirTemp("/tmp", "wmux-lr-")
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
	tmux("-f", "/dev/null", "new-session", "-d", "-s", "base", "-x", "140", "-y", "45", "-c", project, "/bin/sleep", "900")
	out, err := runCLI(binary, home, "tower", "create", "live", "--tmux-socket", socket)
	if err != nil {
		t.Fatalf("tower: %v %s", err, out)
	}
	tower := strings.Fields(out)[0]
	wait := func(what, pane string, seconds int, check func() bool) {
		t.Helper()
		for i := 0; i < seconds*5; i++ {
			if check() {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatalf("timed out: %s\n%s", what, tmux("capture-pane", "-p", "-t", pane))
	}
	member := func() (controller.SessionSummary, controller.Binding) {
		towers, _ := d.Service().Towers(context.Background())
		for _, tw := range towers {
			for _, s := range tw.Sessions {
				if s.Alias == "X" && s.Epoch > 0 {
					b, _ := d.Service().RecordedBinding(context.Background(), controller.SessionRef{SessionID: s.SessionID, Epoch: s.Epoch})
					return s, b
				}
			}
		}
		return controller.SessionSummary{}, controller.Binding{}
	}
	pair := func(out string, epoch int) (controller.SessionSummary, controller.Binding) {
		t.Helper()
		code := ""
		if i := strings.Index(out, "--code "); i >= 0 {
			code = strings.Fields(out[i+len("--code "):])[0]
		}
		if code == "" {
			t.Fatalf("no pairing code in %q", out)
		}
		_, b := member()
		wait("codex ready", b.PaneID, 60, func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", b.PaneID), "›") })
		time.Sleep(2 * time.Second)
		tmux("send-keys", "-t", b.PaneID, "-l", "!"+store.HomeEnv+"="+home+" "+binary+" join --code "+code)
		time.Sleep(400 * time.Millisecond)
		tmux("send-keys", "-t", b.PaneID, "Enter")
		var s controller.SessionSummary
		wait("pairing confirmed", b.PaneID, 60, func() bool {
			s, b = member()
			return s.Epoch == epoch && b.NativeConversationID != ""
		})
		wait("idle observed", b.PaneID, 60, func() bool {
			s, _ = member()
			return s.Activity == controller.ActivityIdle
		})
		return s, b
	}
	out, err = runCLI(binary, home, "session", "launch", "--tower", tower, "--provider", "codex", "--root", project, "--alias", "X")
	if err != nil {
		t.Fatalf("launch: %v %s", err, out)
	}
	first, b1 := pair(out, 1)
	out, err = runCLI(binary, home, "session", "restart", "--tower", tower, "--session", first.SessionID, "--confirm")
	if err != nil {
		t.Fatalf("restart: %v %s", err, out)
	}
	second, b2 := pair(out, 2)
	evidence := map[string]any{"launched_and_paired": b1.NativeConversationID != "", "epoch_after_restart": second.Epoch,
		"same_thread": b2.NativeConversationID == b1.NativeConversationID, "same_pane": b2.PaneID == b1.PaneID,
		"new_cli_process": b2.AgentPID != b1.AgentPID, "agent_is_pane_process": b1.AgentPID == b1.PanePID,
		"screen_tail": lastLines(tmux("capture-pane", "-p", "-t", b2.PaneID), 6)}
	data, _ := json.MarshalIndent(evidence, "", "  ")
	if path := os.Getenv("WMUX_LIVE_EVIDENCE"); path != "" {
		os.WriteFile(path, append(data, '\n'), 0o600)
	}
	if second.Epoch != 2 || b2.NativeConversationID != b1.NativeConversationID || b2.AgentPID == b1.AgentPID {
		t.Fatalf("evidence %s", data)
	}
}
