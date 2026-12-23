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
	"github.com/superlucky84/wmux/internal/planner"
	"github.com/superlucky84/wmux/internal/tui"
)

// The default tower has no tmux server of its own (RQ-53): its members' recorded server is used to move to a
// member's pane, to preview it and to show tmux notices.
func TestTowerWithoutServerJumpsPreviewsAndNotifiesOnItsMembersServer(t *testing.T) {
	notices := make(chan string, 16)
	w := newJoinWorldWith(t, func(d *daemon.Daemon) {
		d.Notices = func(_ context.Context, n daemon.Notice, _ daemon.NotifySettings, socket string) {
			if n.Kind == "error" {
				notices <- socket
			}
		}
	})
	binary := filepath.Join(w.dir, "wmux")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	svc := w.d.Service()
	tower, err := svc.CreateController(ctx, controller.Controller{Name: "기본"})
	if err != nil || tower.TmuxServer != "" {
		t.Fatalf("tower %+v %v", tower, err)
	}
	pane := w.agent("codex", "WMUX_FAKE_AGENT=idle")
	if out, err := w.cli("session", "invite", "--tower", tower.ID, "--pane", pane, "--alias", "A", "--tmux-socket", w.socket); err != nil {
		t.Fatalf("invite: %v %s", err, out)
	}
	var ref controller.SessionRef
	towers, err := svc.Towers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, tw := range towers {
		if tw.ID == tower.ID && len(tw.Sessions) == 1 {
			ref = controller.SessionRef{SessionID: tw.Sessions[0].SessionID, Epoch: tw.Sessions[0].Epoch}
		}
	}

	client, err := connect(w.home)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	var preview struct {
		PaneID string `json:"pane_id"`
	}
	if err := callDaemon(client, "session.preview", map[string]any{"controller_id": tower.ID, "session": ref}, &preview); err != nil || preview.PaneID != pane {
		t.Fatalf("preview %+v: %v", preview, err)
	}
	// Requests that name no server, such as the CLI's, use the members' server too.
	if err := callDaemon(client, "session.candidates", map[string]any{"controller_id": tower.ID}, nil); err != nil {
		t.Fatalf("candidates: %v", err)
	}

	if _, err := svc.RecordObservation(ctx, tower.ID, controller.Observation{Ref: ref, SourceEventID: "err", Activity: controller.ActivityError}); err != nil {
		t.Fatal(err)
	}
	select {
	case socket := <-notices:
		if socket != w.socket {
			t.Fatalf("notice sent to tmux server %q, want %q", socket, w.socket)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no notice")
	}

	keys := exec.Command(binary, "keys", "install", "--socket", w.socket)
	keys.Env = append(os.Environ(), "WMUX_TMUX_CONFIG_FILES=")
	if out, err := keys.CombinedOutput(); err != nil {
		t.Fatalf("keys install: %v %s", err, out)
	}
	caller := w.attachClient("base")
	at := func() string {
		return strings.TrimSpace(w.tmux("display-message", "-p", "-c", caller.name, "#{pane_id}"))
	}
	if err := tui.JumpTo(ctx, w.socket, at(), w.home, "session:"+ref.SessionID); err != nil {
		t.Fatalf("jumpTo: %v", err)
	}
	for deadline := time.Now().Add(8 * time.Second); at() != pane; time.Sleep(40 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the client stayed at %s, want %s", at(), pane)
		}
	}
}

// RQ-56: a tower made without a main says so, gets one later, and then answers.
func TestTowerMainChosenLaterThroughCLI(t *testing.T) {
	w := newJoinWorldWith(t, func(d *daemon.Daemon) {
		d.Planner = func(_ context.Context, r planner.Request) planner.Result {
			return planner.Result{Plan: &controller.Plan{Reply: "메인 " + r.Provider + "/" + r.Model}}
		}
	})
	if out, _ := w.cli("tower", "list"); !strings.Contains(out, "⚠ 메인 없음") {
		t.Fatalf("no warning: %s", out)
	}
	if out, err := w.cli("ask", "--tower", w.tower, "안녕"); err == nil || !strings.Contains(err.Error(), "wmux tower main") {
		t.Fatalf("ask without a main: %v %s", err, out)
	}
	for _, bad := range [][]string{{"tower", "main"}, {"tower", "main", "--tower", w.tower}, {"tower", "main", "claude"},
		{"tower", "main", "gpt", "--tower", w.tower}} {
		if out, err := w.cli(bad...); err == nil {
			t.Fatalf("%v accepted: %s", bad, out)
		}
	}
	if out, err := w.cli("tower", "main", "claude", "--model", "opsu", "--tower", w.tower); err != nil {
		t.Fatalf("tower main: %v %s", err, out)
	}
	// A mistyped model can be corrected (Claude lists no models to check against).
	if out, err := w.cli("tower", "main", "claude", "--model", "opus", "--tower", w.tower); err != nil || !strings.Contains(out, "claude / opus") {
		t.Fatalf("tower main: %v %s", err, out)
	}
	if out, _ := w.cli("tower", "list"); strings.Contains(out, "메인 없음") || !strings.Contains(out, "메인 claude/opus") {
		t.Fatalf("tower list: %s", out)
	}
	if out, err := w.cli("ask", "--tower", w.tower, "안녕"); err != nil || !strings.Contains(out, "메인 claude/opus") {
		t.Fatalf("ask: %v %s", err, out)
	}
	if out, err := w.cli("tower", "main", "codex", "--tower", w.tower); err == nil {
		t.Fatalf("main replaced: %s", out)
	}
}
