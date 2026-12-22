package tui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
)

func TestMissedHandoffBadgeUnifiedWaitLineAndOneKeyPromote(t *testing.T) {
	// Width 120 with LastReplyAt + UnreadReply exercises the narrowest wide-layout session column (~28 cols).
	m, f := newTestTower(t, 120, 34)
	f.snap.Towers[0].Sessions[0].MissedHandoff = true
	f.snap.Towers[0].Sessions[0].MissedHandoffIDs = []string{"ins-ho-1"}
	f.snap.Towers[0].Sessions[0].MissedHandoffTo = "B"
	f.snap.Towers[0].Sessions[0].PendingHandoffIDs = []string{"ins-ho-1"}
	f.snap.Towers[0].Sessions[0].LastReplyID = "r-a"
	f.snap.Towers[0].Sessions[0].LastReplyAt = time.Now().Format(time.RFC3339Nano)
	f.snap.Towers[0].Sessions[0].UnreadReply = true
	f.snap.Towers[0].Sessions[0].Attention = 1
	f.snap.Instructions = append(f.snap.Instructions,
		controller.Instruction{
			ID:            "ins-ho-1",
			ControllerID:  "c1",
			Origin:        controller.OriginMainPlan,
			Target:        controller.SessionRef{SessionID: "sa", Epoch: 1},
			Condition:     controller.Immediate,
			State:         "started",
			Body:          "구현 완료 후 B에게 인계",
			MissedHandoff: true,
			Handoff: &controller.Handoff{
				Steps:    []controller.ResolvedStep{{HandoffStep: controller.HandoffStep{Target: "B", Body: "리뷰"}}},
				Approved: true,
			},
		},
		controller.Instruction{
			ID:           "ins-plain-1",
			ControllerID: "c1",
			Origin:       controller.OriginUserDirect,
			Target:       controller.SessionRef{SessionID: "sa", Epoch: 1},
			Condition:    controller.Immediate,
			State:        "registered",
			Body:         "일반 지시",
			WaitReason:   "automation paused: only what the user sends after the pause is delivered",
		},
	)
	m.applySnapshot(f.snap)

	// 1. Session card shows BOTH `⚠ 인계 누락? → B` (on its own sub-line) AND `주의 1` unclipped even with `★ 새 응답 · 방금`.
	screen := ansi.Strip(m.Render())
	if !strings.Contains(screen, "⚠ 인계 누락? → B") || !strings.Contains(screen, "주의 1") {
		t.Fatalf("session card clipped missed-handoff badge or attention:\n%s", screen)
	}

	// 2. Detail queue shows unified wait attribution (single line, no duplicate `보내지 않은 이유:` for paused registered item) and `p 마지막 답변 승격`.
	key(m, tea.KeyTab) // sessions (A selected)
	key(m, tea.KeyTab) // detail
	letter(m, '2')     // queue
	qScreen := ansi.Strip(m.Render())
	if !strings.Contains(qScreen, "에이전트 A 인계 누락") || !strings.Contains(qScreen, "마지막 답변 승격") {
		t.Fatalf("queue missing unified missed-handoff line or p footer:\n%s", qScreen)
	}
	if !strings.Contains(qScreen, "사용자 확인 필요: 자동 전달") || strings.Contains(qScreen, "보내지 않은 이유: automation paused") {
		t.Fatalf("registered paused item should show single unified wait line without duplicate raw reason:\n%s", qScreen)
	}

	// 3. Pressing 'p' first shows what would be promoted (DC-61); Enter then promotes exactly that reply.
	letter(m, 'p')
	if len(f.called("instruction.promote_handoff")) != 0 || m.overlay != overlayPromote {
		t.Fatalf("p must open the preview before promoting: overlay=%v calls=%d", m.overlay, len(f.called("instruction.promote_handoff")))
	}
	pScreen := ansi.Strip(m.Render())
	if !strings.Contains(pScreen, "A의 마지막 답변을 B에게 인계로 넘길까요?") || !strings.Contains(pScreen, "테스트 12개가 통과했습니다") ||
		strings.Contains(pScreen, "묻는 말로 끝납니다") {
		t.Fatalf("promote preview missing target or reply, or warns wrongly:\n%s", pScreen)
	}
	key(m, tea.KeyEnter)
	calls := f.called("instruction.promote_handoff")
	if len(calls) != 1 || calls[0].params["instruction_id"] != "ins-ho-1" || calls[0].params["reply_id"] != "r-last" {
		t.Fatalf("expected instruction.promote_handoff RPC with the previewed reply, got %+v", calls)
	}
	if m.noticeErr || !strings.Contains(m.notice, "A의 마지막 답변으로 B에게 인계를 승격했습니다") {
		t.Fatalf("unexpected promote notice: err=%v notice=%q", m.noticeErr, m.notice)
	}

	// 4. Pressing 'p' on non-handoff instruction refuses cleanly without calling RPC.
	key(m, tea.KeyDown) // select ins-plain-1
	letter(m, 'p')
	if len(f.called("instruction.promote_handoff")) != 1 || !m.noticeErr || !strings.Contains(m.notice, "인계 또는 보고 대기 중인 지시") {
		t.Fatalf("expected non-handoff promote refusal: calls=%d err=%v notice=%q", len(f.called("instruction.promote_handoff")), m.noticeErr, m.notice)
	}

	// 5. Activity log formats promoted handoff & report events clearly.
	body, _ := json.Marshal(map[string]string{"instruction_id": "ins-ho-1", "promoted_reply_id": "r-last"})
	line := m.names.describe(controller.Event{Kind: "handoff.registered", Subject: "ins-ho-1", Body: body})
	if !strings.Contains(line, "(마지막 답변 승격)") {
		t.Fatalf("expected promoted label in handoff.registered, got %q", line)
	}
	repLine := m.names.describe(controller.Event{Kind: "handoff.reported", Subject: "ins-ho-1", Body: body})
	if !strings.Contains(repLine, "(마지막 답변 승격)") {
		t.Fatalf("expected promoted label in handoff.reported, got %q", repLine)
	}
}

// A handoff whose holder stopped to ask the user is shown softly, and promoting warns that the reply is a question
// (DC-61). Esc closes the preview without promoting.
func TestAskingHandoffIsSoftAndPromoteWarns(t *testing.T) {
	m, f := newTestTower(t, 120, 34)
	f.promoteAsks = true
	f.snap.Towers[0].Sessions[0].HandoffAsking = true
	f.snap.Towers[0].Sessions[0].HandoffAskingIDs = []string{"ins-rep-1"}
	f.snap.Towers[0].Sessions[0].PendingHandoffIDs = []string{"ins-rep-1"}
	f.snap.Towers[0].Sessions[0].Attention = 1
	f.snap.Instructions = append(f.snap.Instructions, controller.Instruction{
		ID: "ins-rep-1", ControllerID: "c1", Origin: controller.OriginAutonomous,
		Target: controller.SessionRef{SessionID: "sa", Epoch: 1}, Condition: controller.Immediate,
		State: "started", Body: "이어서 진행하고 끝나면 보고", HandoffAsking: true,
		Handoff: &controller.Handoff{Approved: true},
	})
	m.applySnapshot(f.snap)
	screen := ansi.Strip(m.Render())
	if !strings.Contains(screen, "? 응답 대기") || strings.Contains(screen, "누락?") {
		t.Fatalf("asking handoff should show the soft line, not a missed warning:\n%s", screen)
	}
	key(m, tea.KeyTab)
	key(m, tea.KeyTab)
	letter(m, '2')
	if q := ansi.Strip(m.Render()); !strings.Contains(q, "? 에이전트 A가 사용자에게 묻고") {
		t.Fatalf("queue should say the agent asked the user and what follows:\n%s", q)
	}
	letter(m, 'p')
	pScreen := ansi.Strip(m.Render())
	if !strings.Contains(pScreen, "최종 보고로 등록할까요?") || !strings.Contains(pScreen, "묻는 말로 끝납니다") || !strings.Contains(pScreen, "배포까지 진행할까요?") {
		t.Fatalf("promote preview should warn about a question reply:\n%s", pScreen)
	}
	key(m, tea.KeyEscape)
	if m.overlay != overlayNone || len(f.called("instruction.promote_handoff")) != 0 {
		t.Fatalf("Esc must close the preview without promoting: overlay=%v calls=%d", m.overlay, len(f.called("instruction.promote_handoff")))
	}
}

