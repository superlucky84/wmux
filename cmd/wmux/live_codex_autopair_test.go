package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/codex"
	"github.com/superlucky84/wmux/internal/store"
)

// TestLiveCodexAutoPairInviteAndDraftFallback verifies Option A against the real Codex CLI with 0 model calls:
//  1. inviting a brand-new empty Codex pane auto-pairs without returning `--code`, binds the thread, observes idle,
//     and makes `codex.Adapter.Ready()` return true immediately;
//  2. inviting a Codex pane with an unsent draft leaves the draft untouched and falls back to `--code`.
func TestLiveCodexAutoPairInviteAndDraftFallback(t *testing.T) {
	if os.Getenv("WMUX_LIVE_CODEX_AUTOPAIR") != "1" {
		t.Skip("set WMUX_LIVE_CODEX_AUTOPAIR=1 to run against the real Codex CLI (0 model calls)")
	}
	project := os.Getenv("WMUX_LIVE_CODEX_PROJECT")
	if project == "" {
		t.Fatal("WMUX_LIVE_CODEX_PROJECT must name a folder Codex already trusts")
	}
	dir, err := os.MkdirTemp("/tmp", "wmux-ap-live-")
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
	d := &daemon.Daemon{
		Home:        home,
		Version:     version,
		Interval:    200 * time.Millisecond,
		AutoPairBin: binary,
		Adapters:    map[string]controller.Adapter{"codex": adapter},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	defer func() { cancel(); <-done }()
	<-d.Ready()

	tmux("-f", "/dev/null", "new-session", "-d", "-s", "w", "-x", "130", "-y", "35", "-c", project, "codex")
	tmux("new-window", "-d", "-t", "w", "-c", project, "codex")

	wait := func(what, target string, seconds int, check func() bool) {
		t.Helper()
		for i := 0; i < seconds*5; i++ {
			if check() {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatalf("timed out: %s\n%s", what, tmux("capture-pane", "-p", "-t", target))
	}
	wait("empty codex ready", "w:0.0", 45, func() bool { return codex.CanAutoPair(tmux("capture-pane", "-p", "-e", "-J", "-t", "w:0.0")) })
	wait("draft codex ready", "w:1.0", 45, func() bool { return codex.CanAutoPair(tmux("capture-pane", "-p", "-e", "-J", "-t", "w:1.0")) })
	time.Sleep(500 * time.Millisecond)

	// Type an unsent draft in the second pane.
	tmux("send-keys", "-t", "w:1.0", "-l", "keep my draft intact")
	wait("draft visible", "w:1.0", 5, func() bool { return strings.Contains(tmux("capture-pane", "-p", "-t", "w:1.0"), "keep my draft intact") })

	out, err := runCLI(binary, home, "tower", "create", "live-ap", "--tmux-socket", socket)
	if err != nil {
		t.Fatalf("tower: %v %s", err, out)
	}
	tower := strings.Fields(out)[0]
	emptyPane := strings.TrimSpace(tmux("display-message", "-p", "-t", "w:0.0", "#{pane_id}"))
	draftPane := strings.TrimSpace(tmux("display-message", "-p", "-t", "w:1.0", "#{pane_id}"))

	// 1) Invite empty Codex pane: must auto-pair with NO `--code` prompt.
	out, err = runCLI(binary, home, "session", "invite", "--tower", tower, "--pane", emptyPane, "--alias", "empty")
	if err != nil {
		t.Fatalf("invite empty: %v %s", err, out)
	}
	if strings.Contains(out, "--code") {
		t.Fatalf("expected auto-pair without --code, got:\n%s\nscreen:\n%s", out, tmux("capture-pane", "-p", "-t", emptyPane))
	}
	towers, err := d.Service().Towers(ctx)
	if err != nil || len(towers) != 1 || len(towers[0].Sessions) != 1 {
		t.Fatalf("towers %+v err=%v", towers, err)
	}
	s := towers[0].Sessions[0]
	ref := controller.SessionRef{SessionID: s.SessionID, Epoch: s.Epoch}
	binding, err := d.Service().RecordedBinding(ctx, ref)
	if err != nil || binding.NativeConversationID == "" {
		t.Fatalf("empty pane not bound: %+v err=%v", binding, err)
	}
	if s.PairingPending || s.Activity != controller.ActivityIdle {
		t.Fatalf("empty pane summary: pending=%v activity=%s, want false/idle", s.PairingPending, s.Activity)
	}
	ready, reason, err := adapter.Ready(ctx, providers.Target{SessionID: s.SessionID, Epoch: s.Epoch, NativeID: binding.NativeConversationID})
	if err != nil || !ready {
		t.Fatalf("adapter.Ready after auto-pair: ready=%v reason=%q err=%v\nscreen:\n%s", ready, reason, err, tmux("capture-pane", "-p", "-t", emptyPane))
	}

	// 2) Invite draft Codex pane: must preserve draft and fall back to `--code`.
	out, err = runCLI(binary, home, "session", "invite", "--tower", tower, "--pane", draftPane, "--alias", "draft")
	if err != nil {
		t.Fatalf("invite draft: %v %s", err, out)
	}
	if !strings.Contains(out, "--code") {
		t.Fatalf("expected --code fallback for draft pane, got:\n%s", out)
	}
	draftScreen := tmux("capture-pane", "-p", "-t", draftPane)
	if !strings.Contains(draftScreen, "keep my draft intact") || strings.Contains(draftScreen, "Shell mode") {
		t.Fatalf("draft pane modified:\n%s", draftScreen)
	}
}
