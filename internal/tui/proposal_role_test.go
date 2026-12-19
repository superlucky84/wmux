package tui

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
)

func TestProposalPartialApprovalAndInlineEditTUI(t *testing.T) {
	m, f := newTestTower(t, 130, 36)
	m.proposal = &controller.Proposal{
		ID:           "prp-multi",
		ControllerID: "c1",
		State:        "proposed",
		Actions: []controller.ResolvedAction{
			{Type: "send", Target: controller.SessionRef{SessionID: "sa", Epoch: 1}, TargetAlias: "A", Condition: controller.Immediate, Body: "원본 작업 1"},
			{Type: "send", Target: controller.SessionRef{SessionID: "sb", Epoch: 1}, TargetAlias: "B", Condition: controller.Immediate, Body: "제외할 작업 2"},
		},
	}
	m.overlay = overlayProposal

	screen := ansi.Strip(m.Render())
	for _, want := range []string{"선택한 동작 2/2개", "[x] 1. A에 보내기", "[x] 2. B에 보내기"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("proposal screen missing %q:\n%s", want, screen)
		}
	}

	// Move to action #2 and exclude it with Space.
	key(m, tea.KeyDown)
	letter(m, ' ')
	screen = ansi.Strip(m.Render())
	if !strings.Contains(screen, "선택한 동작 1/2개") || !strings.Contains(screen, "[ ] 2. B에 보내기 (제외됨)") {
		t.Fatalf("expected action #2 excluded:\n%s", screen)
	}

	// Move back to action #1 and test inline edit (cancel with Esc first, then real edit + Enter save).
	key(m, tea.KeyUp)
	letter(m, 'e')
	if !m.proposalEditing() {
		t.Fatal("expected inline proposal edit mode")
	}
	key(m, tea.KeyEsc)
	if m.proposalEditing() || m.overlay != overlayProposal {
		t.Fatalf("Esc during edit should return to proposal overlay: editing=%v overlay=%v", m.proposalEditing(), m.overlay)
	}

	letter(m, 'e')
	// Long body (>400 runes) must NOT be truncated by textarea CharLimit, and PasteMsg / Shift+Enter work without submitting.
	longBody := strings.Repeat("가나다라마바사아자차", 50) // 500 runes
	m.propState.input.SetValue(longBody)
	run(m, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift})
	run(m, tea.PasteMsg{Content: "추가붙여넣기"})
	if !m.proposalEditing() {
		t.Fatal("Shift+Enter or PasteMsg unexpectedly closed inline editor")
	}
	key(m, tea.KeyEnter)
	if m.proposalEditing() {
		t.Fatal("Enter should save inline edit")
	}
	if got := m.propState.edits[0]; !strings.HasPrefix(got, longBody) || !strings.Contains(got, "\n추가붙여넣기") {
		t.Fatalf("long/multiline edited body truncated or lost: len=%d", len([]rune(got)))
	}
	// Set a concise body for subsequent assertions.
	letter(m, 'e')
	m.propState.input.SetValue("인라인으로 수정한 작업 1")
	key(m, tea.KeyEnter)
	screen = ansi.Strip(m.Render())
	if !strings.Contains(screen, "수정됨") || !strings.Contains(screen, "인라인으로 수정한 작업 1") {
		t.Fatalf("expected edited badge and body:\n%s", screen)
	}

	// Hide with 'n' and reopen with /proposal: partial selection and edits must be preserved.
	letter(m, 'n')
	if m.overlay != overlayNone {
		t.Fatal("expected overlay closed on 'n'")
	}
	typeText(m, "/proposal")
	key(m, tea.KeyEnter)
	if m.overlay != overlayProposal || m.proposalSelectedCount() != 1 || m.propState.edits[0] != "인라인으로 수정한 작업 1" {
		t.Fatalf("proposal state lost across reopen: overlay=%v state=%+v", m.overlay, m.propState)
	}

	// Excluding all actions prevents Enter approval and shows an error without calling main.confirm.
	letter(m, ' ')
	key(m, tea.KeyEnter)
	if len(f.called("main.confirm")) != 0 || m.overlay != overlayProposal || !strings.Contains(ansi.Strip(m.Render()), "하나 이상 선택") {
		t.Fatalf("0-selected proposal should not confirm: calls=%d overlay=%v", len(f.called("main.confirm")), m.overlay)
	}

	// Recoverable main.confirm failure preserves inline edits and keeps overlay open with error.
	letter(m, ' ')
	f.fail["main.confirm"] = errors.New("첨부한 지시가 64 KiB를 넘습니다")
	key(m, tea.KeyEnter)
	if m.overlay != overlayProposal || m.propState == nil || m.propState.edits[0] != "인라인으로 수정한 작업 1" || !strings.Contains(m.propState.err, "64 KiB") {
		t.Fatalf("recoverable confirm error should keep overlay & edits: overlay=%v state=%+v", m.overlay, m.propState)
	}
	delete(f.fail, "main.confirm")

	// Retry Enter -> succeeds and sends actions override containing edited action #1 only.
	key(m, tea.KeyEnter)
	calls := f.called("main.confirm")
	if len(calls) != 2 || calls[1].params["proposal_id"] != "prp-multi" {
		t.Fatalf("unexpected main.confirm calls: %+v", calls)
	}
	raw, _ := json.Marshal(calls[1].params["actions"])
	var overrides []controller.ActionOverride
	_ = json.Unmarshal(raw, &overrides)
	if len(overrides) != 1 || overrides[0].Index != 0 || !overrides[0].EditBody || overrides[0].Body != "인라인으로 수정한 작업 1" {
		t.Fatalf("unexpected confirmed action overrides: %+v", overrides)
	}
}

func TestSessionRoleModalSlashCommandAndCardDisplay(t *testing.T) {
	m, f := newTestTower(t, 140, 34)
	f.snap.Towers[0].Sessions[0].Role = "backend"
	m.applySnapshot(f.snap)

	// Session card and detail title render [backend].
	m.detailHidden = false
	screen := ansi.Strip(m.Render())
	if !strings.Contains(screen, "[backend]") {
		t.Fatalf("expected [backend] tag on session card/detail:\n%s", screen)
	}

	// Slash command `/role B reviewer` calls session.role for B.
	typeText(m, "/role B reviewer")
	key(m, tea.KeyEnter)
	calls := f.called("session.role")
	if len(calls) != 1 || calls[0].params["session_id"] != "sb" || calls[0].params["role"] != "reviewer" {
		t.Fatalf("unexpected session.role call for /role B reviewer: %+v", calls)
	}

	// Slash command `/role A clear` clears A's role.
	typeText(m, "/role A clear")
	key(m, tea.KeyEnter)
	calls = f.called("session.role")
	if len(calls) != 2 || calls[1].params["session_id"] != "sa" || calls[1].params["role"] != "" {
		t.Fatalf("unexpected session.role clear call: %+v", calls)
	}

	// Explicit unknown !alias in /role is rejected without calling backend.
	typeText(m, "/role !missing backend")
	key(m, tea.KeyEnter)
	if !m.noticeErr || len(f.called("session.role")) != 2 {
		t.Fatalf("expected /role !missing to fail cleanly: err=%v calls=%d", m.noticeErr, len(f.called("session.role")))
	}

	// Session list 'e' opens role modal; Enter saves new role.
	key(m, tea.KeyTab) // focus sessions (A selected)
	letter(m, 'e')
	if m.role == nil || m.role.sessionID != "sa" {
		t.Fatalf("expected role modal for A, got %+v", m.role)
	}
	m.role.input.SetValue("api-architect")
	key(m, tea.KeyEnter)
	calls = f.called("session.role")
	if len(calls) != 3 || calls[2].params["role"] != "api-architect" {
		t.Fatalf("role modal submit failed: %+v", calls)
	}

	// Activity log formats session.role_updated and partial/edited main.confirmed.
	names := eventNames{aliases: map[string]string{"sa": "A"}}
	stamp := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC).Format(controller.StampFormat)
	roleLine := names.describe(controller.Event{
		Kind: "session.role_updated", Subject: "sa",
		Body: json.RawMessage(`{"session_id":"sa","alias":"A","role":"backend"}`), CreatedAt: stamp,
	})
	if !strings.Contains(roleLine, "A 역할 설정: [backend]") {
		t.Fatalf("role_updated format = %q", roleLine)
	}
	confLine := names.describe(controller.Event{
		Kind: "main.confirmed", Subject: "prp-1",
		Body: json.RawMessage(`{"proposal_id":"prp-1","selected_count":1,"total_count":3,"edited":true}`), CreatedAt: stamp,
	})
	if !strings.Contains(confLine, "1/3개 선택") || !strings.Contains(confLine, "수정 포함") {
		t.Fatalf("main.confirmed partial format = %q", confLine)
	}
}
