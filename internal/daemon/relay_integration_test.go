package daemon

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers"
)

// TestAutoRelayEndToEndProactiveAndReactive exercises a multi-hop A -> B -> C relay chain
// combining proactive drain timeout escalation, reactive limit-exceeded takeover, root_instruction_id tracking,
// and circuit-breaker enforcement once max_hops is reached.
func TestAutoRelayEndToEndProactiveAndReactive(t *testing.T) {
	clock := &relayTestClock{now: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}
	reset := clock.Now().Add(3 * time.Hour)
	var mu sync.Mutex
	var statuses []UsageStatus
	r, cid, a, b := setupRelayDaemon(t, clock, func(context.Context) []UsageStatus {
		mu.Lock()
		defer mu.Unlock()
		return statuses
	})
	ctx := context.Background()
	c, err := r.d.svc.Invite(ctx, cid, "C", "fake", controller.Binding{PaneID: "%3", NativeConversationID: "conv-c"})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = r.d.svc.RecordObservation(ctx, cid, controller.Observation{Ref: c, SourceEventID: "init-c", Activity: controller.ActivityIdle})

	if _, err := r.d.svc.ConfigureRelay(ctx, cid, controller.RelayConfigPatch{
		AutoRelay:       boolPtrD(true),
		ThresholdPct:    intPtrD(5),
		DrainTimeoutSec: intPtrD(10),
		MaxHops:         intPtrD(2),
		Order:           strsPtrD("B", "C"),
	}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)

	rootID, err := r.d.svc.Register(ctx, cid, controller.InstructionRequest{
		Origin:    controller.OriginUserDirect,
		Target:    a,
		Condition: controller.Immediate,
		Body:      "엔드투엔드 릴레이 기능 구현",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, rootID)
		return in.State == "accepted"
	}, "root dispatch on A")

	// Hop 1: A hits 4% -> drains -> times out -> emergency relay onto B.
	mu.Lock()
	statuses = []UsageStatus{{
		Provider: "fake",
		State:    providers.UsageOK,
		Accounts: []UsageAccount{
			{Sessions: []UsageSession{{SessionID: a.SessionID, Alias: "A"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 4, ResetsAt: &reset, ReadAt: clock.Now()}}, ReadAt: clock.Now()},
			{Sessions: []UsageSession{{SessionID: b.SessionID, Alias: "B"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 85, ResetsAt: &reset, ReadAt: clock.Now()}}, ReadAt: clock.Now()},
			{Sessions: []UsageSession{{SessionID: c.SessionID, Alias: "C"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 95, ResetsAt: &reset, ReadAt: clock.Now()}}, ReadAt: clock.Now()},
		},
	}}
	mu.Unlock()

	waitUntil(t, 2*time.Second, func() bool {
		st, _ := r.d.svc.RelayStatus(ctx, cid, 10)
		return st.ActiveDraining == 1
	}, "A draining")
	clock.Advance(15 * time.Second)

	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, rootID)
		return in.Handoff != nil && in.Handoff.SupersededBy != ""
	}, "hop 1 emergency relay A -> B")
	hop1InID := ""
	if in, _ := r.d.svc.InstructionByID(ctx, cid, rootID); in.Handoff != nil {
		hop1InID = in.Handoff.SupersededBy
	}
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, hop1InID)
		return in.State == "accepted"
	}, "hop 1 delivered to B")

	// Hop 2: B hits sudden rate limit signature -> reactive emergency relay onto C.
	r.d.RecordLimitSignalForTest(b, "rate limit exceeded")
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, hop1InID)
		return in.Handoff != nil && in.Handoff.SupersededBy != ""
	}, "hop 2 reactive relay B -> C")
	hop2InID := ""
	if in, _ := r.d.svc.InstructionByID(ctx, cid, hop1InID); in.Handoff != nil {
		hop2InID = in.Handoff.SupersededBy
	}
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, hop2InID)
		return in.State == "accepted"
	}, "hop 2 delivered to C")

	// Verify root_instruction_id continuity on hop 2.
	resolvedRoot, err := r.d.svc.ResolveRootInstructionID(ctx, cid, hop2InID)
	if err != nil || resolvedRoot != rootID {
		t.Fatalf("root mismatch: got %q want %q (err=%v)", resolvedRoot, rootID, err)
	}

	// Attempt 3: C hits limit -> max_hops (2) circuit breaker trips and halts safely.
	r.d.RecordLimitSignalForTest(c, "usage_limit_reached")
	waitUntil(t, 2*time.Second, func() bool {
		st, _ := r.d.svc.RelayStatus(ctx, cid, 10)
		return st.Config.HaltedReason != ""
	}, "circuit breaker halt at max_hops=2")

	st, _ := r.d.svc.RelayStatus(ctx, cid, 10)
	if !strings.Contains(st.Config.HaltedReason, "최대 릴레이 횟수") {
		t.Fatalf("unexpected halt reason: %q", st.Config.HaltedReason)
	}
}

// TestAutoPromoteEndToEndWithRelay verifies an unattended pipeline where A hits quota limit,
// relays to B while preserving C as the next handoff step, and after B finishes without calling wmux handoff,
// AutoPromoteReady automatically advances the chain to C.
func TestAutoPromoteEndToEndWithRelay(t *testing.T) {
	clock := &relayTestClock{now: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}
	reset := clock.Now().Add(2 * time.Hour)
	var mu sync.Mutex
	var statuses []UsageStatus
	r, cid, a, b := setupRelayDaemon(t, clock, func(context.Context) []UsageStatus {
		mu.Lock()
		defer mu.Unlock()
		return statuses
	})
	ctx := context.Background()
	c, err := r.d.svc.Invite(ctx, cid, "C", "fake", controller.Binding{PaneID: "%3", NativeConversationID: "conv-c"})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = r.d.svc.RecordObservation(ctx, cid, controller.Observation{Ref: c, SourceEventID: "init-c", Activity: controller.ActivityIdle})

	if _, err := r.d.svc.ConfigureRelay(ctx, cid, controller.RelayConfigPatch{
		AutoRelay:           boolPtrD(true),
		Order:               strsPtrD("B"),
		AutoPromote:         boolPtrD(true),
		AutoPromoteAfterSec: intPtrD(5),
	}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)

	// Approved chain: A implements -> hands off to C for review.
	p, err := r.d.svc.Propose(ctx, cid, controller.Plan{
		Reply: "A 구현 후 C 리뷰",
		Actions: []controller.PlanAction{{
			Type:     "send",
			Target:   "A",
			Body:     "신규 API 구현",
			When:     "now",
			Handoffs: []controller.HandoffStep{{Target: "C", Body: "보안 리뷰"}},
		}},
	})
	if err != nil || p.Proposal == nil {
		t.Fatalf("propose: %+v %v", p, err)
	}
	ids, _ := r.d.svc.ConfirmProposal(ctx, cid, p.Proposal.ID)
	srcID := ids[0]
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, srcID)
		return in.State == "accepted"
	}, "initial dispatch to A")

	// A hits quota exhaustion -> B takes over with C still queued as next handoff step.
	mu.Lock()
	statuses = []UsageStatus{{
		Provider: "fake",
		State:    providers.UsageOK,
		Accounts: []UsageAccount{
			{Sessions: []UsageSession{{SessionID: a.SessionID, Alias: "A"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 0, ResetsAt: &reset, ReadAt: clock.Now()}}, ReadAt: clock.Now()},
			{Sessions: []UsageSession{{SessionID: b.SessionID, Alias: "B"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 90, ResetsAt: &reset, ReadAt: clock.Now()}}, ReadAt: clock.Now()},
		},
	}}
	mu.Unlock()

	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, srcID)
		return in.Handoff != nil && in.Handoff.SupersededBy != ""
	}, "relay A -> B")
	bInID := ""
	if in, _ := r.d.svc.InstructionByID(ctx, cid, srcID); in.Handoff != nil {
		bInID = in.Handoff.SupersededBy
	}
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, bInID)
		return in.State == "accepted"
	}, "relayed instruction delivered to B")

	// B finishes its work with a normal reply, forgets to call `wmux handoff`, and stays idle.
	clock.Advance(time.Second)
	taskB, err := r.d.svc.StartTask(ctx, cid, b, "turn-b-1")
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)
	if _, err := r.d.svc.CaptureReply(ctx, cid, taskB, controller.Reply{ID: "rep-b-1", Content: "신규 API 구현과 단위 테스트를 모두 완료했습니다."}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)
	if _, err := r.d.svc.RecordObservation(ctx, cid, controller.Observation{Ref: b, SourceEventID: "b-idle-done", Activity: controller.ActivityIdle}); err != nil {
		t.Fatal(err)
	}

	// After 5s idle grace, AutoPromoteReady automatically advances B -> C!
	clock.Advance(8 * time.Second)
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, bInID)
		return in.Handoff != nil && in.Handoff.Next != ""
	}, "auto-promote B -> C")

	bIn, _ := r.d.svc.InstructionByID(ctx, cid, bInID)
	cIn, err := r.d.svc.InstructionByID(ctx, cid, bIn.Handoff.Next)
	if err != nil || cIn.Target.SessionID != c.SessionID {
		t.Fatalf("expected auto-promoted handoff to C, got %+v err=%v", cIn, err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, cIn.ID)
		return in.State == "accepted"
	}, "auto-promoted instruction delivered to C")
}
