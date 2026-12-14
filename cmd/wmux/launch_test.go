package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/proc"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/tui"
)

// copyAs copies the test binary under an agent CLI's name.
func copyAs(t *testing.T, dir, name string) string {
	t.Helper()
	self, _ := os.Executable()
	data, _ := os.ReadFile(self)
	path := filepath.Join(dir, name, name)
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, data, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func (w *joinWorld) panes() []string {
	return strings.Fields(w.tmux("list-panes", "-a", "-F", "#{pane_id}"))
}

func (w *joinWorld) launchState(alias string) (state, native string) {
	w.t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(w.home, store.DatabaseName)+"?mode=ro")
	if err != nil {
		w.t.Fatal(err)
	}
	defer db.Close()
	db.QueryRow("SELECT state, coalesce(native_id, '') FROM launches WHERE alias = ? ORDER BY created_at DESC LIMIT 1", alias).Scan(&state, &native)
	return state, native
}

func TestLaunchRecordsTheIntentMarksThePaneAndBindsIt(t *testing.T) {
	bins, scratch := t.TempDir(), t.TempDir()
	codexBin, claudeBin := copyAs(t, bins, "codex"), copyAs(t, bins, "claude")
	sockDir, err := os.MkdirTemp("/tmp", "wmux-ls-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(sockDir)
	claudeRoot := filepath.Join(scratch, "claude")
	w := newJoinWorldWith(t, func(d *daemon.Daemon) {
		d.ClaudeRoot = claudeRoot
		d.Launch = func(provider, native string, resume bool) []string {
			if provider == "claude" {
				return []string{"/bin/sh", "-c", "WMUX_FAKE_AGENT=claude WMUX_CLAUDE_ROOT=" + claudeRoot + " WMUX_CLAUDE_SOCK=" +
					filepath.Join(sockDir, "c.sock") + " WMUX_CLAUDE_SESSION=" + native + " exec " + claudeBin}
			}
			return []string{"/bin/sh", "-c", "WMUX_FAKE_AGENT=idle exec " + codexBin}
		}
	})
	before := len(w.panes())
	out, err := w.cli("session", "launch", "--tower", w.tower, "--provider", "codex", "--root", w.dir, "--alias", "C")
	if err != nil || !strings.Contains(out, "새 세션을 실행했습니다") || !strings.Contains(out, "join --code") {
		t.Fatalf("codex launch: %v %s", err, out)
	}
	_, codex := w.session("C")
	if mark := w.tmux("display-message", "-p", "-t", codex.PaneID, "#{@wmux_launch}"); !strings.HasPrefix(mark, "lch") {
		t.Fatalf("pane %s mark %q", codex.PaneID, mark)
	}
	if state, _ := w.launchState("C"); state != "bound" || codex.NativeConversationID != "" {
		t.Fatalf("codex launch %s, native %q", state, codex.NativeConversationID)
	}
	out, err = w.cli("session", "launch", "--tower", w.tower, "--provider", "claude", "--root", w.dir, "--alias", "L")
	if err != nil || strings.Contains(out, "join --code") {
		t.Fatalf("claude launch: %v %s", err, out)
	}
	_, claude := w.session("L")
	if state, native := w.launchState("L"); state != "bound" || native == "" || claude.NativeConversationID != native {
		t.Fatalf("claude launch %s, chosen %q, bound %q", state, native, claude.NativeConversationID)
	}
	if got := len(w.panes()); got != before+2 {
		t.Fatalf("%d panes, want %d", got, before+2)
	}
	// The intent is checked before any pane exists: a taken alias starts nothing.
	if _, err := w.cli("session", "launch", "--tower", w.tower, "--provider", "codex", "--root", w.dir, "--alias", "C"); err == nil {
		t.Fatal("second launch with a taken alias accepted")
	}
	if _, err := w.cli("session", "launch", "--tower", w.tower, "--provider", "codex", "--root", "relative", "--alias", "Z"); err == nil {
		t.Fatal("relative project root accepted")
	}
	if got := len(w.panes()); got != before+2 {
		t.Fatalf("refused launches created panes: %d", got)
	}
}

func TestRestartFinishesAMarkedLaunchAndNeverStartsAnother(t *testing.T) {
	w := newJoinWorld(t)
	ctx := context.Background()
	marked, err := w.d.Service().RequestLaunch(ctx, controller.Launch{ControllerID: w.tower, Provider: "codex", ProjectRoot: w.dir, Alias: "R"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.d.Service().RequestLaunch(ctx, controller.Launch{ControllerID: w.tower, Provider: "codex", ProjectRoot: w.dir, Alias: "Q"}); err != nil {
		t.Fatal(err)
	}
	// As if the daemon stopped after creating and marking the first pane, and before creating the second.
	pane := w.agent("codex", "WMUX_FAKE_AGENT=idle")
	w.tmux("set-option", "-p", "-t", pane, "@wmux_launch", marked.ID)
	before := len(w.panes())
	for round := 0; round < 2; round++ {
		w.stop()
		w.start()
		if _, b := w.session("R"); b.PaneID != pane {
			t.Fatalf("round %d: marked launch bound to %q, want %s", round, b.PaneID, pane)
		}
		if state, _ := w.launchState("R"); state != "bound" {
			t.Fatalf("round %d: marked launch %s", round, state)
		}
		if state, _ := w.launchState("Q"); state != "failed" {
			t.Fatalf("round %d: unmarked launch %s", round, state)
		}
		if got := len(w.panes()); got != before {
			t.Fatalf("round %d: restart started panes (%d, was %d)", round, got, before)
		}
	}
}

// continueStub reports resume and restart as limited for the fake Claude CLI; it never delivers.
type continueStub struct{}

func (continueStub) Submit(context.Context, providers.SubmitRequest) (providers.SubmitResult, error) {
	return providers.SubmitResult{Outcome: providers.NotSent}, nil
}
func (continueStub) Ready(context.Context, providers.Target) (bool, string, error) {
	return false, "stub", nil
}
func (continueStub) Capabilities() map[providers.Capability]providers.Support {
	return map[providers.Capability]providers.Support{providers.CapResume: {Level: providers.Limited},
		providers.CapRestart: {Level: providers.Limited}}
}

func TestResumeAndRestartOpenTheSameConversationAsANewEpoch(t *testing.T) {
	bins, scratch := t.TempDir(), t.TempDir()
	claudeBin := copyAs(t, bins, "claude")
	sockDir, err := os.MkdirTemp("/tmp", "wmux-rs-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(sockDir)
	claudeRoot := filepath.Join(scratch, "claude")
	var resumed []bool
	var mu sync.Mutex
	w := newJoinWorldWith(t, func(d *daemon.Daemon) {
		d.ClaudeRoot = claudeRoot
		d.Adapters = map[string]controller.Adapter{"claude": continueStub{}}
		d.Launch = func(provider, native string, resume bool) []string {
			mu.Lock()
			resumed = append(resumed, resume)
			n := len(resumed)
			mu.Unlock()
			return []string{"/bin/sh", "-c", "WMUX_FAKE_AGENT=claude WMUX_CLAUDE_ROOT=" + claudeRoot + " WMUX_CLAUDE_SOCK=" +
				filepath.Join(sockDir, fmt.Sprint(n)+".sock") + " WMUX_CLAUDE_SESSION=" + native + " exec " + claudeBin}
		}
	})
	ctx := context.Background()
	if out, err := w.cli("session", "launch", "--tower", w.tower, "--provider", "claude", "--root", w.dir, "--alias", "L"); err != nil {
		t.Fatalf("launch: %v %s", err, out)
	}
	first, b1 := w.session("L")
	if b1.NativeConversationID == "" {
		t.Fatal("launch did not bind the conversation")
	}
	refused := func(want string, args ...string) {
		t.Helper()
		if out, err := w.cli(append([]string{"session"}, args...)...); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%v: %v %s, want %s", args, err, out, want)
		}
	}
	refused("still runs", "resume", "--tower", w.tower, "--session", first.SessionID)
	refused("confirm", "restart", "--tower", w.tower, "--session", first.SessionID)
	refused("restart only at idle", "restart", "--tower", w.tower, "--session", first.SessionID, "--confirm")
	ref := controller.SessionRef{SessionID: first.SessionID, Epoch: first.Epoch}
	if _, err := w.d.Service().RecordObservation(ctx, w.tower, controller.Observation{Ref: ref, SourceEventID: "t-idle",
		Activity: controller.ActivityIdle}); err != nil {
		t.Fatal(err)
	}
	pending, err := w.d.Service().Register(ctx, w.tower, controller.InstructionRequest{Origin: controller.OriginUserDirect, Target: ref,
		Condition: controller.Immediate, Body: "이전 세대"})
	if err != nil {
		t.Fatal(err)
	}
	if out, err := w.cli("session", "restart", "--tower", w.tower, "--session", first.SessionID, "--confirm"); err != nil {
		t.Fatalf("restart: %v %s", err, out)
	}
	second, b2 := w.session("L")
	if second.Epoch != first.Epoch+1 || b2.NativeConversationID != b1.NativeConversationID || b2.AgentPID == b1.AgentPID {
		t.Fatalf("restart: epoch %d→%d, native %q→%q, pid %d→%d", first.Epoch, second.Epoch, b1.NativeConversationID,
			b2.NativeConversationID, b1.AgentPID, b2.AgentPID)
	}
	if proc.Started(ctx, b1.AgentPID) == b1.AgentStarted {
		t.Fatal("restart left the old CLI running")
	}
	// The CLI was the pane's own process: the restart keeps the pane and its place.
	if b2.PaneID != b1.PaneID || b2.PanePID == b1.PanePID {
		t.Fatalf("restart pane %s/%d → %s/%d, want the same pane with a new process", b1.PaneID, b1.PanePID, b2.PaneID, b2.PanePID)
	}
	if v := w.tmux("show-options", "-p", "-t", b2.PaneID, "-v", "remain-on-exit"); v == "on" {
		t.Fatal("remain-on-exit left on after the restart")
	}
	queue, err := w.d.Service().Queue(ctx, w.tower, first.SessionID)
	if err != nil || len(queue) != 1 || queue[0].ID != pending || queue[0].State != "waiting_target" {
		t.Fatalf("earlier epoch's instruction %+v %v", queue, err)
	}
	// The CLI exits on its own; resume opens the conversation again.
	syscall.Kill(b2.AgentPID, syscall.SIGTERM)
	for i := 0; i < 100 && proc.Started(ctx, b2.AgentPID) == b2.AgentStarted; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if out, err := w.cli("session", "resume", "--tower", w.tower, "--session", first.SessionID); err != nil {
		t.Fatalf("resume: %v %s", err, out)
	}
	third, b3 := w.session("L")
	if third.Epoch != second.Epoch+1 || b3.NativeConversationID != b1.NativeConversationID {
		t.Fatalf("resume: epoch %d, native %q", third.Epoch, b3.NativeConversationID)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(resumed) != 3 || resumed[0] || !resumed[1] || !resumed[2] {
		t.Fatalf("commands %v: want launch, then resume twice", resumed)
	}
}

func TestStructuredCommandsWorkWithoutTheMainAgent(t *testing.T) {
	w := newJoinWorld(t)
	pane := w.agent("codex", "WMUX_FAKE_AGENT=idle")
	if out, err := w.cli("session", "invite", "--tower", w.tower, "--pane", pane, "--alias", "A"); err != nil {
		t.Fatalf("invite: %v %s", err, out)
	}
	out, err := w.cli("send", "--tower", w.tower, "--to", "A", "테스트를", "작성해줘")
	if err != nil || !strings.Contains(out, "등록했습니다") {
		t.Fatalf("send: %v %s", err, out)
	}
	if _, err := w.cli("send", "--tower", w.tower, "--to", "A", "--when", "completion", "다음 일"); err == nil {
		t.Fatal("a rule on a session without a task was accepted")
	}
	if _, err := w.cli("send", "--tower", w.tower, "--to", "Z", "없음"); err == nil {
		t.Fatal("unknown alias accepted")
	}
	out, err = w.cli("queue", "--tower", w.tower, "--to", "A")
	if err != nil || !strings.Contains(out, "registered") || !strings.Contains(out, "테스트를 작성해줘") {
		t.Fatalf("queue: %v %s", err, out)
	}
	if all, err := w.cli("queue", "--tower", w.tower); err != nil || all != out {
		t.Fatalf("whole tower queue: %v %s", err, all)
	}
	out, err = w.cli("replies", "--tower", w.tower, "--to", "A")
	if err != nil || !strings.Contains(out, "저장된 답변이 없습니다") {
		t.Fatalf("replies: %v %s", err, out)
	}
	out, err = w.cli("ui", "--tower", w.tower, "--snapshot", "--width", "130", "--height", "30")
	if plain := ansi.Strip(out); err != nil || !strings.Contains(plain, "A  Codex") || !strings.Contains(plain, "A에게 지시") {
		t.Fatalf("ui snapshot: %v\n%s", err, out)
	}
	// With two towers, `wmux ui` without --tower opens the last entered tower recorded in last-tower.json.
	out2, err := w.cli("tower", "create", "두번째탑", "--tmux-socket", w.socket)
	if err != nil {
		t.Fatalf("second tower: %v %s", err, out2)
	}
	secondID := strings.Fields(out2)[0]
	if _, err := w.cli("ui", "--snapshot", "--width", "130", "--height", "30"); err == nil {
		t.Fatal("ui without --tower or last-tower succeeded with two towers")
	}
	tui.SaveLastTower(w.home, secondID)
	out, err = w.cli("ui", "--snapshot", "--width", "130", "--height", "30")
	if err != nil || !strings.Contains(out, "두번째탑") {
		t.Fatalf("ui without --tower did not restore last tower %s: %v\n%s", secondID, err, out)
	}
	// Exclude then remove session A, and delete the second tower via CLI.
	sa, _ := w.session("A")
	if out, err := w.cli("session", "exclude", "--tower", w.tower, "--session", sa.SessionID); err != nil {
		t.Fatalf("exclude A: %v %s", err, out)
	}
	if out, err := w.cli("session", "remove", "--tower", w.tower, "--session", sa.SessionID); err != nil || !strings.Contains(out, "삭제했습니다") {
		t.Fatalf("remove A: %v %s", err, out)
	}
	if out, err := w.cli("tower", "delete", secondID); err != nil || !strings.Contains(out, "삭제했습니다") {
		t.Fatalf("delete second tower: %v %s", err, out)
	}
	if tui.LoadLastTower(w.home) != "" {
		t.Fatalf("last-tower.json not cleared after tower delete: %q", tui.LoadLastTower(w.home))
	}
	if out, err := w.cli("tower", "list"); err != nil || strings.Contains(out, "두번째탑") || strings.Contains(out, "Codex") {
		t.Fatalf("deleted tower or removed session still listed:\n%s", out)
	}
}
