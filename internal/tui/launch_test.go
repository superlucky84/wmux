package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/transport"
)

func TestLaunchFromInviteModalAndCodexPairing(t *testing.T) {
	m, f := newTestTower(t, 120, 32)
	f.candidates = []inviteCandidate{} // empty candidate list should still offer n -> new session launch
	f.snap.Towers[0].Sessions[0].ProjectRoot = "/tmp/demo-proj"
	m.applySnapshot(f.snap)
	typeText(m, "보존할 초안")

	// Ctrl+N opens invite modal; pressing n (or Korean ㅜ) switches to launch modal while preserving draft.
	ctrl(m, 'n')
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "새 세션 실행") {
		t.Fatalf("empty invite screen missing launch hint:\n%s", screen)
	}
	letter(m, 'ㅜ')
	if m.invite != nil || m.launch == nil {
		t.Fatalf("expected invite closed and launch opened: invite=%v launch=%v", m.invite, m.launch)
	}
	if m.launch.projectRoot.Value() != "/tmp/demo-proj" {
		t.Fatalf("default project root = %q, want /tmp/demo-proj", m.launch.projectRoot.Value())
	}
	if m.launch.alias.Value() != "demo-proj" {
		t.Fatalf("default suggested alias = %q, want demo-proj", m.launch.alias.Value())
	}

	// Switch provider to Codex (key '2'), move to placement (Tab x3) and toggle split ('2'), then submit.
	letter(m, '2')
	key(m, tea.KeyTab) // focus 1: projectRoot
	key(m, tea.KeyTab) // focus 2: alias
	key(m, tea.KeyTab) // focus 3: placement
	letter(m, '2')
	key(m, tea.KeyEnter)

	calls := f.called("session.launch")
	if len(calls) != 1 {
		t.Fatalf("expected 1 session.launch call, got %+v", calls)
	}
	got := calls[0].params
	if got["provider"] != "codex" || got["project_root"] != "/tmp/demo-proj" || got["alias"] != "demo-proj" || got["placement"] != "split" {
		t.Fatalf("unexpected launch params: %+v", got)
	}
	// Codex launch with pairing_code keeps modal open on pairing screen.
	if m.launch == nil || m.launch.pairingCode != "LAUNCH-CODE" {
		t.Fatalf("expected Codex pairing screen, got %+v", m.launch)
	}
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "!wmux join --code LAUNCH-CODE") {
		t.Fatalf("pairing screen missing join command:\n%s", screen)
	}

	// Once snapshot reports pairing completed, the pairing screen closes automatically.
	f.snap.Towers[0].Sessions = append(f.snap.Towers[0].Sessions, controller.SessionSummary{
		SessionID: "launched-1", Alias: "demo-proj", Provider: "codex", Epoch: 1, Activity: controller.ActivityIdle, PairingPending: false,
	})
	m.applySnapshot(f.snap)
	if m.launch != nil {
		t.Fatalf("expected launch pairing overlay to auto-close after pairing: %+v", m.launch)
	}
	if m.input.Value() != "보존할 초안" {
		t.Fatalf("draft changed: %q", m.input.Value())
	}
}

func TestLaunchSlashValidationAndHomeExpansion(t *testing.T) {
	m, f := newTestTower(t, 120, 32)
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no home dir")
	}

	// Unknown provider on /launch rejects cleanly.
	typeText(m, "/launch bogus")
	key(m, tea.KeyEnter)
	if m.launch != nil || !m.noticeErr {
		t.Fatalf("expected error notice for unknown provider: launch=%v notice=%q", m.launch, m.notice)
	}
	m.input.Reset()

	// /launch claude opens launch modal with claude preselected and alias focused.
	typeText(m, "/launch claude")
	key(m, tea.KeyEnter)
	if m.launch == nil || m.launch.selectedProvider() != "claude" || m.launch.focus != 2 {
		t.Fatalf("unexpected /launch claude state: %+v", m.launch)
	}

	// Relative path is rejected before calling daemon.
	run(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}) // focus 1: projectRoot
	m.launch.projectRoot.SetValue("relative/path")
	key(m, tea.KeyEnter)
	if len(f.called("session.launch")) != 0 || !strings.Contains(m.launch.err, "절대 경로") {
		t.Fatalf("expected relative path rejection: calls=%d err=%q", len(f.called("session.launch")), m.launch.err)
	}

	// Tilde path expands cleanly via PasteMsg and submits.
	m.launch.projectRoot.SetValue("")
	run(m, tea.PasteMsg{Content: "~/my-app"})
	key(m, tea.KeyTab) // focus 2: alias
	m.launch.alias.SetValue("bad alias")
	key(m, tea.KeyEnter)
	if len(f.called("session.launch")) != 0 || !strings.Contains(m.launch.err, "공백 없는") {
		t.Fatalf("expected whitespace alias rejection: calls=%d err=%q", len(f.called("session.launch")), m.launch.err)
	}
	m.launch.alias.SetValue("myapp")
	key(m, tea.KeyEnter)

	calls := f.called("session.launch")
	if len(calls) != 1 {
		t.Fatalf("expected 1 launch call, got %d", len(calls))
	}
	wantRoot := filepath.Join(home, "my-app")
	if calls[0].params["project_root"] != wantRoot || calls[0].params["alias"] != "myapp" || calls[0].params["placement"] != "window" {
		t.Fatalf("unexpected launch params: %+v (want root %s)", calls[0].params, wantRoot)
	}
	if m.launch != nil {
		t.Fatalf("claude launch should close modal on success: %+v", m.launch)
	}
}

func TestResumeAndRestartConfirmationFlows(t *testing.T) {
	m, f := newTestTower(t, 120, 32)
	f.snap.Towers[0].Sessions[0].ProjectRoot = "/tmp/repo-a"
	f.snap.Towers[0].Sessions[1].Epoch = 0 // B is excluded
	f.snap.Towers[0].Sessions[1].ProjectRoot = "/tmp/repo-b"
	m.applySnapshot(f.snap)

	// 1. /restart on excluded session B refuses and suggests /resume.
	typeText(m, "/restart B")
	key(m, tea.KeyEnter)
	if m.cont != nil || !m.noticeErr || !strings.Contains(m.notice, "/resume") {
		t.Fatalf("expected excluded restart refusal, cont=%v notice=%q", m.cont, m.notice)
	}

	// 2. /resume B opens resume modal (B is Codex with recorded ProjectRoot shown read-only) and submits session.resume with confirm=false.
	typeText(m, "/resume B")
	key(m, tea.KeyEnter)
	if m.cont == nil || m.cont.restart || m.cont.sessionID != "sb" || !m.cont.hasRecordedRoot {
		t.Fatalf("unexpected resume modal: %+v", m.cont)
	}
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "기록된 경로 사용") {
		t.Fatalf("recorded project root should be read-only:\n%s", screen)
	}
	// Tab must keep focus on placement/confirm when ProjectRoot is already recorded.
	key(m, tea.KeyTab)
	if m.cont.focus != 1 {
		t.Fatalf("focus moved off placement when hasRecordedRoot=true: %d", m.cont.focus)
	}
	key(m, tea.KeyEnter)
	if calls := f.called("session.resume"); len(calls) != 1 || calls[0].params["session_id"] != "sb" || calls[0].params["confirm"] != false {
		t.Fatalf("unexpected session.resume calls: %+v", calls)
	}
	// Codex resume returns pairing_code; stale snapshot from old epoch (0) MUST NOT close the pairing modal!
	if m.cont == nil || m.cont.pairingCode != "CONT-CODE" || m.cont.newEpoch != 2 {
		t.Fatalf("expected Codex continue pairing screen, got %+v", m.cont)
	}
	m.applySnapshot(f.snap) // stale snapshot still has sb at Epoch 0, PairingPending=false
	if m.cont == nil || m.cont.pairingCode != "CONT-CODE" {
		t.Fatalf("stale-epoch snapshot prematurely closed continue pairing modal: %+v", m.cont)
	}
	// New-epoch snapshot with PairingPending=false auto-closes the pairing modal cleanly.
	f.snap.Towers[0].Sessions[1].Epoch = 2
	f.snap.Towers[0].Sessions[1].PairingPending = false
	m.applySnapshot(f.snap)
	if m.cont != nil {
		t.Fatalf("new-epoch paired snapshot did not close continue pairing modal: %+v", m.cont)
	}

	// 3. /restart A MUST open explicit confirmation modal without calling session.restart yet.
	// Clear A's ProjectRoot to also verify editable path input when !hasRecordedRoot.
	f.snap.Towers[0].Sessions[0].ProjectRoot = ""
	m.applySnapshot(f.snap)
	typeText(m, "/restart A")
	key(m, tea.KeyEnter)
	if m.cont == nil || !m.cont.restart || m.cont.sessionID != "sa" || m.cont.hasRecordedRoot {
		t.Fatalf("expected restart confirm modal with editable path: %+v", m.cont)
	}
	if len(f.called("session.restart")) != 0 {
		t.Fatalf("session.restart fired without confirmation: %+v", f.called("session.restart"))
	}
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "종료 신호(SIGTERM)") {
		t.Fatalf("restart confirmation modal missing SIGTERM warning:\n%s", screen)
	}

	// Editing path (focus 0) when !hasRecordedRoot must allow typing 'y' / 'n' / 'q' without confirming or cancelling!
	run(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}) // focus 0: projectRoot
	letter(m, 'y')
	letter(m, 'n')
	if m.cont == nil || len(f.called("session.restart")) != 0 || !strings.HasSuffix(m.cont.projectRoot.Value(), "yn") {
		t.Fatalf("typing y/n in path input triggered confirm/cancel: cont=%+v calls=%d", m.cont, len(f.called("session.restart")))
	}
	// Cancel from focus 1 with 'n' never calls session.restart.
	key(m, tea.KeyTab)
	letter(m, 'n')
	if m.cont != nil || len(f.called("session.restart")) != 0 {
		t.Fatalf("cancel failed: cont=%v calls=%d", m.cont, len(f.called("session.restart")))
	}

	// 4. Re-open restart via session list (select A with '1', then Shift+U) and confirm with 'y'.
	f.snap.Towers[0].Sessions[0].ProjectRoot = "/tmp/repo-a"
	m.applySnapshot(f.snap)
	key(m, tea.KeyEscape) // focusSessions
	letter(m, '1')        // select A (active)
	run(m, tea.KeyPressMsg{Code: 'U', Text: "U", Mod: tea.ModShift})
	if m.cont == nil || !m.cont.restart {
		t.Fatalf("Shift+U in session list did not open restart modal: %+v", m.cont)
	}
	letter(m, 'y')
	calls := f.called("session.restart")
	if len(calls) != 1 || calls[0].params["session_id"] != "sa" || calls[0].params["confirm"] != true {
		t.Fatalf("unexpected session.restart calls: %+v", calls)
	}
	if m.cont != nil {
		t.Fatalf("restart modal should close on success: %+v", m.cont)
	}
}

func TestResumeAgentRunningSwitchesToRestartConfirmationWithoutAutoSubmit(t *testing.T) {
	m, f := newTestTower(t, 120, 32)
	f.snap.Towers[0].Sessions[0].ProjectRoot = "/tmp/repo-a"
	m.applySnapshot(f.snap)
	f.fail["session.resume"] = &transport.Error{Code: "agent_running", Message: "CLI still runs"}

	// Open resume from session list ('u' key) and submit -> gets agent_running.
	key(m, tea.KeyEscape) // focusSessions
	letter(m, 'u')
	if m.cont == nil || m.cont.restart {
		t.Fatalf("u key did not open resume modal: %+v", m.cont)
	}
	key(m, tea.KeyEnter)
	if m.cont == nil || m.cont.errCode != "agent_running" {
		t.Fatalf("expected agent_running error state, got %+v", m.cont)
	}
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "R 키로") {
		t.Fatalf("missing switch-to-restart hint:\n%s", screen)
	}

	// Press 'r' to switch to restart confirmation modal — must NOT auto-call session.restart.
	letter(m, 'r')
	if m.cont == nil || !m.cont.restart || m.cont.err != "" || len(f.called("session.restart")) != 0 {
		t.Fatalf("switch to restart should require explicit confirmation: cont=%+v calls=%d", m.cont, len(f.called("session.restart")))
	}

	// If restart fails with agent_gone, 'u' switches back to resume.
	f.fail["session.restart"] = &transport.Error{Code: "agent_gone", Message: "CLI not running"}
	letter(m, 'y')
	if m.cont == nil || m.cont.errCode != "agent_gone" {
		t.Fatalf("expected agent_gone state, got %+v", m.cont)
	}
	letter(m, 'u')
	if m.cont == nil || m.cont.restart || m.cont.err != "" {
		t.Fatalf("u key did not switch back to resume: %+v", m.cont)
	}

	// Background launch error when modal already closed surfaces via notice.
	key(m, tea.KeyEscape)
	form := &launchForm{}
	m.Update(launchedMsg{form: form, alias: "X", provider: "claude", err: errors.New("boom")})
	if !m.noticeErr || !strings.Contains(m.notice, "boom") {
		t.Fatalf("expected background launch error in notice, got %q (err=%v)", m.notice, m.noticeErr)
	}
}

func TestLaunchResumeRestartPaletteAndSessionListShortcuts(t *testing.T) {
	m, _ := newTestTower(t, 100, 18) // also exercises compact height
	typeText(m, "유지되는 초안")

	// Ctrl+K palette exposes /launch, /resume, /restart.
	ctrl(m, 'k')
	typeText(m, "/launch")
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "새 에이전트 세션 실행") {
		t.Fatalf("palette missing /launch:\n%s", screen)
	}
	key(m, tea.KeyEnter)
	if m.launch == nil {
		t.Fatal("palette /launch did not open launch modal")
	}
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "새 세션 실행") || !strings.Contains(screen, "Claude") {
		t.Fatalf("compact launch render missing content:\n%s", screen)
	}
	key(m, tea.KeyEscape)
	if m.input.Value() != "유지되는 초안" {
		t.Fatalf("palette launch altered draft: %q", m.input.Value())
	}

	// Session list 'l' key opens launch modal without touching draft.
	key(m, tea.KeyEscape) // focusSessions
	letter(m, 'l')
	if m.launch == nil {
		t.Fatal("session list 'l' did not open launch modal")
	}
	key(m, tea.KeyEscape)

	// Return to input, test Korean slash commands (/실행, /재개, /재시작).
	letter(m, ' ') // focusInput
	m.input.Reset()
	typeText(m, "/실행")
	key(m, tea.KeyEnter)
	if m.launch == nil {
		t.Fatal("/실행 did not open launch modal")
	}
	key(m, tea.KeyEscape)

	typeText(m, "/재개 A")
	key(m, tea.KeyEnter)
	if m.cont == nil || m.cont.restart || m.cont.sessionID != "sa" {
		t.Fatalf("/재개 A failed: %+v", m.cont)
	}
	key(m, tea.KeyEscape)

	typeText(m, "/재시작 A")
	key(m, tea.KeyEnter)
	if m.cont == nil || !m.cont.restart || m.cont.sessionID != "sa" {
		t.Fatalf("/재시작 A failed: %+v", m.cont)
	}
	key(m, tea.KeyEscape)
}

func TestLaunchSplitTargetGuardPairingKeysAndCompactHeightErrors(t *testing.T) {
	// 1. Split target propagates CurrentPane() only when socket matches tower's tmux server.
	m, f := newTestTower(t, 100, 17) // minimum height 17 exercises compact rendering
	m.Home = t.TempDir()
	f.snap.Towers[0].TmuxServer = "/tmp/tower-sock"
	f.snap.Towers[0].Sessions[0].ProjectRoot = "/tmp/demo"
	f.snap.Towers[0].Sessions[0].Activity = controller.ActivityWorking
	m.applySnapshot(f.snap)

	t.Setenv("TMUX", "/tmp/other-sock,123,0")
	t.Setenv("TMUX_PANE", "%99")
	typeText(m, "/launch codex")
	key(m, tea.KeyEnter)
	key(m, tea.KeyTab) // focus 3: placement
	letter(m, '2')     // split
	key(m, tea.KeyEnter)
	calls := f.called("session.launch")
	if len(calls) != 1 || calls[0].params["target"] != "" {
		t.Fatalf("mismatched tmux server should not forward local pane ID: %+v", calls)
	}

	// Test pairing screen c (copy) and g (copy + jump) keys.
	var copied []string
	var jumped []string
	origCopier, origJump := Copier, jumpTo
	t.Cleanup(func() { Copier, jumpTo = origCopier, origJump })
	Copier = func(ctx context.Context, text string) (string, error) {
		copied = append(copied, text)
		return "test-clip", nil
	}
	jumpTo = func(ctx context.Context, socket, pane, home, target string) error {
		jumped = append(jumped, target)
		return nil
	}
	letter(m, 'c')
	if len(copied) != 1 || copied[0] != "!wmux join --code LAUNCH-CODE" {
		t.Fatalf("pairing c key copy failed: %+v", copied)
	}
	letter(m, 'g')
	if m.launch != nil || len(jumped) != 1 || jumped[0] != "session:launched-1" {
		t.Fatalf("pairing g key failed: launch=%v jumped=%+v", m.launch, jumped)
	}

	// Matching tmux socket propagates TMUX_PANE as split target.
	t.Setenv("TMUX", "/tmp/tower-sock,123,0")
	t.Setenv("TMUX_PANE", "%42")
	typeText(m, "/launch claude")
	key(m, tea.KeyEnter)
	key(m, tea.KeyTab) // placement
	letter(m, '2')     // split
	key(m, tea.KeyEnter)
	calls = f.called("session.launch")
	if len(calls) != 2 || calls[1].params["target"] != "%42" {
		t.Fatalf("matching tmux server should propagate pane target %%42: %+v", calls)
	}

	// 2. Compact 17-row height keeps error + recovery hint visible on restart modal with non-idle warning.
	f.fail["session.restart"] = &transport.Error{Code: "agent_gone", Message: "CLI not running"}
	typeText(m, "/restart A")
	key(m, tea.KeyEnter)
	letter(m, 'y')
	compactScreen := ansi.Strip(m.Render())
	if !strings.Contains(compactScreen, "CLI not running") || !strings.Contains(compactScreen, "u 키로") {
		t.Fatalf("compact 17-row restart modal clipped error or recovery hint:\n%s", compactScreen)
	}
}
