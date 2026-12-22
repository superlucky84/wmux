package controller

import (
	"errors"
	"strings"
	"testing"
)

func TestReplyAsksUserReadsOnlyTheEnding(t *testing.T) {
	for _, c := range []struct {
		reply string
		want  bool
	}{
		// The reply that was flagged as a missed report on 2026-12-22: it ends by asking which way to go.
		{"1~2단계는 로컬에서만 바뀌니까 바로 해도 됩니다.\n\n`v0.3.1` 태그를 푸시해서 npm에 배포할까요? 아니면 로컬 준비까지만 할까요?", true},
		{"준비가 끝났습니다.\n\n**배포까지 진행할까요?**", true},
		{"검토를 마쳤습니다. 수정안 A와 B 중 하나를 골라 주세요.", true},
		{"Tests pass.\n\nShould I push the tag now", true},
		{"구현을 마쳤고 테스트 12개가 통과했습니다.", false},
		{"정리했습니다. 문제가 생기면 알려 주세요.", false},
		{"Done. Let me know if you need anything else.", false},
		// A question quoted early in a finished report does not count.
		{"사용자가 \"배포할까요?\"라고 물었던 부분을 반영했습니다.\n\n변경 3건을 커밋했습니다.\n테스트도 모두 통과했습니다.", false},
		{"", false},
	} {
		if got := ReplyAsksUser(c.reply); got != c.want {
			t.Fatalf("ReplyAsksUser(%q) = %v, want %v", c.reply, got, c.want)
		}
	}
}

// DC-61: a holder that stops to ask the user is not shown as a missed handoff; the promote preview names the reply
// it would use and refuses a stale one; a report the user promoted gives way once to the holder's own report, while
// a promoted handoff refuses a second handoff with a hint to use wmux tell.
func TestAskingHandoffPreviewAndPromotedReportReplacement(t *testing.T) {
	f := newDispatchFixture(t)
	ctx, cid, a := f.ctx, f.auth, f.ref
	b := f.invite(cid, "B")
	f.svc.SetSharing(ctx, cid, true)
	plan := Plan{Actions: []PlanAction{{Type: "send", Target: "A", Body: "구현", When: "now", Handoffs: []HandoffStep{{Target: "B", Body: "이어서 진행"}}}}}
	ids, err := f.svc.ConfirmProposal(ctx, cid, f.propose(cid, plan).Proposal.ID)
	if err != nil || len(ids) != 1 {
		t.Fatal(ids, err)
	}
	id := ids[0]
	f.idle()
	f.run()

	// A ends its turn asking the user: soft state, not missed.
	task := f.start(cid, a)
	f.observe(cid, a, "work-1", ActivityWorking, task, false)
	askID := f.capture(cid, task, "r-a1", "준비는 끝났습니다.\n\n배포까지 진행할까요?")
	f.idle()
	snap, err := f.svc.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sa := snap.Towers[0].Sessions[0]
	if sa.MissedHandoff || !sa.HandoffAsking || sa.Attention != 1 || len(sa.HandoffAskingIDs) != 1 || !snap.Instructions[0].HandoffAsking || snap.Instructions[0].MissedHandoff {
		t.Fatalf("asking holder should be HandoffAsking, not missed: sess=%+v ins=%+v", sa, snap.Instructions[0])
	}
	if m, ok := PickAttentionSession(snap.Towers, cid); !ok || m.Kind != "handoff_asking" || m.Reason != "응답 대기?" {
		t.Fatalf("attention for asking: %+v %v", m, ok)
	}
	if line := AttributeWait(snap.Instructions[0], "A"); line.Owner != "human" || !strings.Contains(line.Line, "묻고 멈춤") || !strings.Contains(line.Line, "→ B") {
		t.Fatalf("wait line for asking: %+v", line)
	}
	pv, err := f.svc.PreviewPromote(ctx, cid, id)
	if err != nil || pv.ReplyID != askID || !pv.Asking || pv.Report || pv.ToAlias != "B" || !strings.Contains(pv.Body, "배포까지") {
		t.Fatalf("preview: %+v %v", pv, err)
	}

	// The user answers in A's pane; A finishes with a plain result and still does not hand off: missed, toward B.
	task2 := f.start(cid, a)
	f.observe(cid, a, "work-2", ActivityWorking, task2, true)
	doneID := f.capture(cid, task2, "r-a2", "배포까지 마쳤습니다. v0.3.1이 올라갔습니다.")
	f.idle()
	snap, _ = f.svc.Snapshot(ctx)
	if sa := snap.Towers[0].Sessions[0]; !sa.MissedHandoff || sa.HandoffAsking || sa.MissedHandoffTo != "B" {
		t.Fatalf("finished holder without handoff should be missed toward B: %+v", sa)
	}
	// The preview the user saw is stale now: nothing is promoted.
	if _, err := f.svc.PromoteReply(ctx, cid, id, pv.ReplyID); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale preview must be refused, got %v", err)
	}
	if f.instruction(cid, id).Handoff.Next != "" {
		t.Fatal("stale promote changed the instruction")
	}
	pv, _ = f.svc.PreviewPromote(ctx, cid, id)
	if pv.ReplyID != doneID || pv.Asking {
		t.Fatalf("fresh preview: %+v", pv)
	}
	promoted, err := f.svc.PromoteReply(ctx, cid, id, pv.ReplyID)
	if err != nil || promoted.ToAlias != "B" {
		t.Fatalf("promote: %+v %v", promoted, err)
	}
	// A's own late handoff is refused, and told how to add something instead of handing off twice.
	_, err = f.svc.Advance(ctx, cid, a, id, "늦은 인계", false)
	var aErr *AgentError
	if !errors.As(err, &aErr) || aErr.ErrorCode != "already_completed" || !strings.Contains(aErr.SuggestedAction, "wmux tell B") {
		t.Fatalf("late handoff after promote: %v", err)
	}

	// B asks the user, the user promotes that as the report anyway, then B finishes and reports for real.
	next := promoted.NextInstructionID
	if inbox, err := f.svc.Inbox(ctx, cid, b); err != nil || len(inbox) != 1 {
		t.Fatalf("B inbox: %+v %v", inbox, err)
	}
	bTask := f.start(cid, b)
	f.capture(cid, bTask, "r-b1", "인계받았습니다. 계속 진행할까요?")
	if _, err := f.svc.PromoteHandoff(ctx, cid, next); err != nil {
		t.Fatal(err)
	}
	if h := f.instruction(cid, next).Handoff; !h.Promoted || !strings.Contains(h.Report, "계속 진행할까요") {
		t.Fatalf("promoted report: %+v", h)
	}
	if _, err := f.svc.Advance(ctx, cid, b, next, "검토와 배포를 모두 마쳤습니다.", true); err != nil {
		t.Fatalf("holder's own report should replace the promoted one: %v", err)
	}
	if h := f.instruction(cid, next).Handoff; h.Promoted || h.Report != "검토와 배포를 모두 마쳤습니다." {
		t.Fatalf("report not replaced: %+v", h)
	}
	// Only once: a further report is refused as before.
	if _, err := f.svc.Advance(ctx, cid, b, next, "또 보고", true); !errors.As(err, &aErr) || aErr.ErrorCode != "already_completed" {
		t.Fatalf("second report must be refused: %v", err)
	}
}
