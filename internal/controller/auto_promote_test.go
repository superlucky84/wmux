package controller

import (
	"testing"
	"time"
)

func setupAutoPromoteChain(t *testing.T, withNext bool) (*dispatchFixture, *time.Time, string, SessionRef, SessionRef, string) {
	t.Helper()
	f := newDispatchFixture(t)
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	f.svc.SetNow(func() time.Time { return now })
	cid, a := f.auth, f.ref
	b := f.invite(cid, "B")
	f.svc.SetSharing(f.ctx, cid, true)
	if _, err := f.svc.ConfigureRelay(f.ctx, cid, RelayConfigPatch{
		AutoPromote:         boolPtr(true),
		AutoPromoteAfterSec: intPtr(10),
	}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Second)

	act := send("A", "구현 작업", "now", "")
	if withNext {
		act.Handoffs = []HandoffStep{{Target: "B", Body: "리뷰 작업"}}
	} else {
		// Final report only: register via Propose with no handoffs isn't a handoff instruction, so use A->B and test on B, or attach empty Handoff.
		act.Handoffs = []HandoffStep{{Target: "B", Body: "최종 정리"}}
	}
	p := f.propose(cid, Plan{Actions: []PlanAction{act}})
	if p.Proposal == nil {
		t.Fatalf("propose failed: %+v", p.Problems)
	}
	ids, err := f.svc.ConfirmProposal(f.ctx, cid, p.Proposal.ID)
	if err != nil || len(ids) != 1 {
		t.Fatalf("confirm: %v %v", ids, err)
	}
	f.idle()
	f.run()
	return f, &now, cid, a, b, ids[0]
}

func TestAutoPromoteAdvancesChainWhenIdle(t *testing.T) {
	f, now, cid, a, _, id := setupAutoPromoteChain(t, true)
	*now = now.Add(time.Second)
	task := f.start(cid, a)
	*now = now.Add(time.Second)
	f.capture(cid, task, "r1", "모든 구현과 테스트를 완료했습니다.")
	*now = now.Add(time.Second)
	f.observe(cid, a, "idle-after-r1", ActivityIdle, "", false)

	// Too early (only 5s elapsed < 10s).
	*now = now.Add(5 * time.Second)
	if n, err := f.svc.AutoPromoteReady(f.ctx, *now, ""); err != nil || n != 0 {
		t.Fatalf("too early: n=%d err=%v", n, err)
	}

	// After 10s unbroken idle: automatically promotes to B.
	*now = now.Add(6 * time.Second)
	n, err := f.svc.AutoPromoteReady(f.ctx, *now, "")
	if err != nil || n != 1 {
		t.Fatalf("expected 1 auto-promote, got n=%d err=%v", n, err)
	}
	in := f.instruction(cid, id)
	if in.Handoff == nil || in.Handoff.Next == "" || !in.Handoff.Promoted {
		t.Fatalf("expected promoted handoff with next instruction: %+v", in.Handoff)
	}
	events, err := f.svc.EventsAfter(f.ctx, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	foundEvent := false
	for _, ev := range events {
		if ev.Kind == "handoff.auto_promoted" && ev.Subject == id {
			foundEvent = true
		}
	}
	if !foundEvent {
		t.Fatal("expected handoff.auto_promoted event")
	}
}

func TestAutoPromoteSkipsWhenAskingUser(t *testing.T) {
	f, now, cid, a, _, id := setupAutoPromoteChain(t, true)
	*now = now.Add(time.Second)
	task := f.start(cid, a)
	*now = now.Add(time.Second)
	f.capture(cid, task, "r-ask", "마이그레이션까지 바로 실행할까요?")
	*now = now.Add(time.Second)
	f.observe(cid, a, "idle-after-ask", ActivityIdle, "", false)

	*now = now.Add(60 * time.Second)
	n, err := f.svc.AutoPromoteReady(f.ctx, *now, "")
	if err != nil || n != 0 {
		t.Fatalf("asking reply must not auto-promote: n=%d err=%v", n, err)
	}
	if !f.instruction(cid, id).AwaitingHandoff() {
		t.Fatal("instruction should still await handoff")
	}
}

func TestAutoPromoteSkipsOnPermissionOrError(t *testing.T) {
	f, now, cid, a, _, _ := setupAutoPromoteChain(t, true)
	*now = now.Add(time.Second)
	task := f.start(cid, a)
	*now = now.Add(time.Second)
	f.capture(cid, task, "r-ok", "작업 완료했습니다.")
	*now = now.Add(time.Second)
	f.observe(cid, a, "idle-1", ActivityIdle, "", false)
	*now = now.Add(time.Second)
	f.observe(cid, a, "perm-1", ActivityWaitingPermission, "", false)

	*now = now.Add(60 * time.Second)
	if n, err := f.svc.AutoPromoteReady(f.ctx, *now, ""); err != nil || n != 0 {
		t.Fatalf("permission wait must not auto-promote: n=%d err=%v", n, err)
	}

	f.observe(cid, a, "err-1", ActivityError, "", false)
	*now = now.Add(60 * time.Second)
	if n, err := f.svc.AutoPromoteReady(f.ctx, *now, ""); err != nil || n != 0 {
		t.Fatalf("error state must not auto-promote: n=%d err=%v", n, err)
	}
}

func TestAutoPromoteRespectsEnabledAt(t *testing.T) {
	f := newDispatchFixture(t)
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	f.svc.SetNow(func() time.Time { return now })
	cid, a := f.auth, f.ref
	_ = f.invite(cid, "B")
	f.svc.SetSharing(f.ctx, cid, true)

	act := send("A", "이전 작업", "now", "")
	act.Handoffs = []HandoffStep{{Target: "B", Body: "리뷰"}}
	p := f.propose(cid, Plan{Actions: []PlanAction{act}})
	ids, _ := f.svc.ConfirmProposal(f.ctx, cid, p.Proposal.ID)
	f.idle()
	f.run()

	// Reply arrives BEFORE auto_promote is turned on.
	now = now.Add(time.Second)
	task := f.start(cid, a)
	now = now.Add(time.Second)
	f.capture(cid, task, "r-old", "이미 끝난 이전 답변입니다.")
	now = now.Add(time.Second)
	f.observe(cid, a, "idle-old", ActivityIdle, "", false)

	// Enable auto_promote afterwards -> must NOT retroactively promote old reply.
	now = now.Add(5 * time.Second)
	if _, err := f.svc.ConfigureRelay(f.ctx, cid, RelayConfigPatch{
		AutoPromote:         boolPtr(true),
		AutoPromoteAfterSec: intPtr(5),
	}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(60 * time.Second)
	if n, err := f.svc.AutoPromoteReady(f.ctx, now, ""); err != nil || n != 0 {
		t.Fatalf("retroactive auto-promote occurred: n=%d err=%v (id=%s)", n, err, ids[0])
	}
}

func TestAutoPromotedReportReplacedOnce(t *testing.T) {
	f, now, cid, a, b, id := setupAutoPromoteChain(t, false)
	// First advance A -> B manually so B holds the final-report instruction.
	*now = now.Add(time.Second)
	told, err := f.svc.Advance(f.ctx, cid, a, id, "A 구현 완료", false)
	if err != nil {
		t.Fatal(err)
	}
	bid := told.InstructionID
	f.observe(cid, b, "b-idle-0", ActivityIdle, "", false)
	f.run()

	// B finishes with a reply and stays idle -> auto-promoted as final report.
	*now = now.Add(time.Second)
	taskB := f.start(cid, b)
	*now = now.Add(time.Second)
	f.capture(cid, taskB, "rb-1", "임시 정리 완료했습니다.")
	*now = now.Add(time.Second)
	f.observe(cid, b, "b-idle-1", ActivityIdle, "", false)
	*now = now.Add(15 * time.Second)
	n, err := f.svc.AutoPromoteReady(f.ctx, *now, "")
	if err != nil || n != 1 {
		t.Fatalf("expected auto-promote final report, got n=%d err=%v", n, err)
	}

	// B later sends its real `wmux report --for` -> replaces promoted report once (DC-61, DC-72 #4).
	if _, err := f.svc.Advance(f.ctx, cid, b, bid, "진짜 최종 보고서", true); err != nil {
		t.Fatalf("real report should replace auto-promoted report once: %v", err)
	}
	if got := f.instruction(cid, bid).Handoff.Report; got != "진짜 최종 보고서" {
		t.Fatalf("report = %q, want 진짜 최종 보고서", got)
	}
	// A second real report is still rejected.
	if _, err := f.svc.Advance(f.ctx, cid, b, bid, "중복 보고", true); err == nil {
		t.Fatal("second report should be rejected")
	}
}

func TestAutoPromoteCapsOnePerSessionPerPass(t *testing.T) {
	f, now, cid, a, _, id1 := setupAutoPromoteChain(t, true)
	// Register a second approved handoff instruction on the same session A.
	act2 := send("A", "두 번째 작업", "now", "")
	act2.Handoffs = []HandoffStep{{Target: "B", Body: "두 번째 리뷰"}}
	p2 := f.propose(cid, Plan{Actions: []PlanAction{act2}})
	if p2.Proposal == nil {
		t.Fatalf("propose2 failed: %+v", p2.Problems)
	}
	ids2, err := f.svc.ConfirmProposal(f.ctx, cid, p2.Proposal.ID)
	if err != nil || len(ids2) != 1 {
		t.Fatalf("confirm2: %v %v", ids2, err)
	}
	id2 := ids2[0]
	f.idle()
	f.run()

	*now = now.Add(time.Second)
	task := f.start(cid, a)
	*now = now.Add(time.Second)
	f.capture(cid, task, "r-shared", "작업 마쳤습니다.")
	*now = now.Add(time.Second)
	f.observe(cid, a, "idle-shared", ActivityIdle, "", false)

	// One pass must promote at most 1 instruction for session A (H6).
	*now = now.Add(15 * time.Second)
	n, err := f.svc.AutoPromoteReady(f.ctx, *now, "")
	if err != nil || n != 1 {
		t.Fatalf("expected 1 auto-promote per session per pass, got n=%d err=%v", n, err)
	}
	a1 := f.instruction(cid, id1).AwaitingHandoff()
	a2 := f.instruction(cid, id2).AwaitingHandoff()
	if a1 == a2 {
		t.Fatalf("expected exactly one of (%s, %s) promoted, got awaiting=(%v, %v)", id1, id2, a1, a2)
	}
}
