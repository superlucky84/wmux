package controller

import (
	"errors"
	"testing"

	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/fake"
)

func TestAntigravityReceivesOnlyInTheOptedInConversation(t *testing.T) {
	f := newFixture(t)
	tower := f.tower("관제")
	source := f.invite(tower, "1")
	target, err := f.svc.Invite(f.ctx, tower, "2", "antigravity", Binding{PaneID: "%2"})
	if err != nil {
		t.Fatal(err)
	}
	f.svc.Undeliverable = func(string) string { return "push unavailable" }
	request := InstructionRequest{Target: target, Origin: OriginUserDirect, Condition: Immediate, Body: "다음 작업"}
	if _, err := f.svc.Register(f.ctx, tower, request); !errors.Is(err, ErrUndeliverable) {
		t.Fatalf("plain pane accepted a push: %v", err)
	}
	if _, err := f.svc.Receive(f.ctx, tower, source, "conversation", ""); !errors.Is(err, ErrBindingChanged) {
		t.Fatalf("another provider opted in: %v", err)
	}
	receive := func(ack string) Received {
		t.Helper()
		item, err := f.svc.Receive(f.ctx, tower, target, "conversation", ack)
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	if item := receive(""); item.AttemptID != "" || item.Target != target {
		t.Fatalf("initial poll: %+v", item)
	}
	if out := f.propose(tower, Plan{Reply: "전달", Actions: []PlanAction{send("2", "정리해 줘", "now", "")}}); out.Proposal == nil {
		t.Fatalf("main plan refused receiver: %+v", out)
	}
	task := f.start(tower, source)
	rule := f.register(tower, InstructionRequest{Target: target, Origin: OriginUserRule, Condition: AfterTaskCompletion,
		Body: "이어서 진행", SourceTaskRunID: task})
	reply := f.capture(tower, task, "first", "고정된 한글 답변")
	if item := receive(""); item.AttemptID != "" {
		t.Fatal("completion rule released at response")
	}
	f.complete(tower, source, task, reply)
	for _, invalid := range []string{"other-conversation", ""} {
		if _, err := f.svc.Receive(f.ctx, tower, target, invalid, ""); !errors.Is(err, ErrBindingChanged) {
			t.Errorf("invalid conversation %q: %v", invalid, err)
		}
	}
	first := receive("")
	if first.Payload != PayloadWithSource("이어서 진행", "고정된 한글 답변", "1") || first.AttemptID == "" {
		t.Fatalf("wrong handoff: %+v", first)
	}
	relay := f.register(tower, InstructionRequest{Target: target, Origin: OriginUserRelay, Condition: Immediate, Body: "추가 메모", MaterialReplyID: reply})
	if item := receive(""); item.AttemptID != "" || f.instruction(tower, rule).State != "delivery_unknown" {
		t.Fatalf("unacknowledged output allowed another handoff: %+v", item)
	}
	receive(first.AttemptID)
	receive(first.AttemptID)
	second := receive("")
	if f.instruction(tower, rule).State != "accepted" || second.Payload != PayloadWithSource("추가 메모", "고정된 한글 답변", "1") {
		t.Fatalf("acknowledgement or relay failed: %+v", second)
	}
	receive(second.AttemptID)
	if receive("").AttemptID != "" || f.count("SELECT count(*) FROM dispatch_attempts WHERE instruction_id IN (?,?)", rule, relay) != 2 {
		t.Fatal("duplicate receipt or handoff")
	}
	if _, err := f.svc.Exclude(f.ctx, tower, target, "test"); err != nil {
		t.Fatal(err)
	}
	rejoined, err := f.svc.Rejoin(f.ctx, tower, target.SessionID, Binding{PaneID: "%2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Receive(f.ctx, tower, target, "conversation", ""); !errors.Is(err, ErrStaleMembership) {
		t.Fatalf("old receiver: %v", err)
	}
	request.Target = rejoined
	if _, err := f.svc.Register(f.ctx, tower, request); !errors.Is(err, ErrUndeliverable) {
		t.Fatalf("new epoch inherited opt-in: %v", err)
	}
}

func TestAntigravityReceiveRespectsAutomationPause(t *testing.T) {
	f := newFixture(t)
	tower := f.tower("pause")
	target, err := f.svc.Invite(f.ctx, tower, "2", "antigravity", Binding{})
	if err != nil {
		t.Fatal(err)
	}
	receive := func(ack string) Received {
		t.Helper()
		item, err := f.svc.Receive(f.ctx, tower, target, "c", ack)
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	receive("")
	req := InstructionRequest{Target: target, Origin: OriginUserDirect, Condition: Immediate, Body: "before pause"}
	f.register(tower, req)
	if err := f.svc.SetAutomationPaused(f.ctx, tower, true, "test"); err != nil {
		t.Fatal(err)
	}
	req.Body = "during pause"
	f.register(tower, req)
	item := receive("")
	if item.Payload != "during pause" {
		t.Fatalf("paused: %+v", item)
	}
	receive(item.AttemptID)
	if receive("").AttemptID != "" {
		t.Fatal("old instruction received while paused")
	}
	if err := f.svc.SetAutomationPaused(f.ctx, tower, false, "test"); err != nil {
		t.Fatal(err)
	}
	if item := receive(""); item.Payload != "before pause" {
		t.Fatalf("resume: %+v", item)
	}
}

func TestDispatcherYieldsWhenReceiveWaitingAndFallsBackWhenIdle(t *testing.T) {
	f := newFixture(t)
	tower := f.tower("hybrid")
	target, err := f.svc.Invite(f.ctx, tower, "G", "antigravity", Binding{PaneID: "%2"})
	if err != nil {
		t.Fatal(err)
	}
	// Opt in via wmux receive once so m.receive_conversation_id is set.
	if _, err := f.svc.Receive(f.ctx, tower, target, "conv-1", ""); err != nil {
		t.Fatal(err)
	}
	f.observe(tower, target, "idle-1", ActivityIdle, "", false)
	adapter := fake.New()
	adapter.SubmitLevel = providers.Limited
	waiting := true
	disp := f.svc.NewDispatcher(map[string]Adapter{"antigravity": adapter})
	disp.ReceiveWaiting = func(ref SessionRef) bool { return ref == target && waiting }

	insID := f.register(tower, InstructionRequest{
		Target:    target,
		Origin:    OriginUserDirect,
		Condition: Immediate,
		Body:      "하이브리드 지시",
	})

	// 1) While actively waiting in wmux receive, dispatcher yields and does NOT push.
	rep, err := disp.RunOnce(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Attempts) != 0 || rep.Waiting[insID] == "" {
		t.Fatalf("expected dispatcher to yield while receive-waiting: %+v", rep)
	}

	// 2) Once wmux receive is no longer waiting, dispatcher delivers via the adapter (guarded tmux fallback).
	waiting = false
	rep, err = disp.RunOnce(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Attempts) != 1 || rep.Attempts[0].State != "accepted" {
		t.Fatalf("expected direct fallback delivery when not receive-waiting: %+v", rep)
	}
}
