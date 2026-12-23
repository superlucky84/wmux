package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/proc"
)

// `R` in the tower screen offers to remove the sessions whose CLI ended, `y` removes them in one step, and the one
// still running stays in the tower and keeps running (DC-65).
func TestRefreshClearsTheEndedSessionsOnly(t *testing.T) {
	w := newJoinWorld(t)
	binary := filepath.Join(w.dir, "wmux")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	wait := func(label string, ready func() bool) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(40 * time.Millisecond) {
			if ready() {
				return
			}
		}
		t.Fatalf("timed out waiting for %s", label)
	}
	aliases := func() string {
		towers, err := w.d.Service().Towers(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		var list []string
		for _, s := range towers[0].Sessions {
			list = append(list, s.Alias)
		}
		return strings.Join(list, " ")
	}
	bindings := map[string]controller.Binding{}
	for _, alias := range []string{"live", "gone1", "gone2"} {
		pane := w.agent("agy", "WMUX_FAKE_AGENT=idle")
		wait("an invitable "+alias, func() bool {
			_, err := w.cli("session", "invite", "--tower", w.tower, "--pane", pane, "--alias", alias)
			return err == nil
		})
		_, bindings[alias] = w.session(alias)
	}
	for _, alias := range []string{"gone1", "gone2"} {
		if err := syscall.Kill(bindings[alias].AgentPID, syscall.SIGKILL); err != nil {
			t.Fatal(err)
		}
	}

	screen := w.tmux("new-window", "-d", "-P", "-F", "#{pane_id}", "/bin/sh", "-c",
		"TERM=xterm-256color WMUX_HOME="+w.home+" exec "+binary+" ui --tower "+w.tower)
	w.tmux("resize-window", "-t", screen, "-x", "130", "-y", "34")
	shown := func(want string) func() bool {
		return func() bool { return strings.Contains(w.tmux("capture-pane", "-p", "-t", screen), want) }
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("screen:\n%s", w.tmux("capture-pane", "-p", "-t", screen))
		}
	})
	wait("the ended sessions in the list", shown("CLI 종료"))
	w.tmux("send-keys", "-t", screen, "Escape")
	wait("the session list's keys", shown("↑↓/1-9 선택"))
	time.Sleep(300 * time.Millisecond) // keep the next key apart from the Escape
	w.tmux("send-keys", "-t", screen, "R")
	wait("the offer", shown("종료된 세션 2개를 목록에서 정리할까요?"))
	if offer := w.tmux("capture-pane", "-p", "-t", screen); !strings.Contains(offer, "gone1 (Antigravity)") ||
		!strings.Contains(offer, "gone2 (Antigravity)") || strings.Contains(offer, "live (") {
		t.Fatalf("offer:\n%s", offer)
	}
	if got := aliases(); got != "live gone1 gone2" {
		t.Fatalf("removed before the answer: %s", got)
	}
	w.tmux("send-keys", "-t", screen, "y")
	wait("only the running session left", func() bool { return aliases() == "live" })
	wait("the report", shown("종료된 세션 2개를 정리했습니다(gone1, gone2)"))
	if started := proc.Started(context.Background(), bindings["live"].AgentPID); started != bindings["live"].AgentStarted {
		t.Fatalf("the running agent changed: %q", started)
	}
}
