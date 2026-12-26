package daemon

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/fake"
)

func TestRelayHardeningDaemonRestartNoDuplicate(t *testing.T) {
	home := shortHome(t)
	clock := &relayTestClock{now: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}
	reset := clock.Now().Add(2 * time.Hour)
	var mu sync.Mutex
	var statuses []UsageStatus
	usageFn := func(context.Context) []UsageStatus {
		mu.Lock()
		defer mu.Unlock()
		return statuses
	}

	r1 := start(t, home, fake.New(), func(d *Daemon) {
		d.SkipTmuxCheck = true
		d.Interval = 15 * time.Millisecond
		d.Now = clock.Now
		d.RelayUsageOverride = usageFn
	})
	ctx := context.Background()
	tw, err := r1.d.svc.CreateController(ctx, controller.Controller{Name: "restart-tower"})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := r1.d.svc.Invite(ctx, tw.ID, "A", "fake", controller.Binding{PaneID: "%1", NativeConversationID: "conv-a"})
	b, _ := r1.d.svc.Invite(ctx, tw.ID, "B", "fake", controller.Binding{PaneID: "%2", NativeConversationID: "conv-b"})
	_, _ = r1.d.svc.RecordObservation(ctx, tw.ID, controller.Observation{Ref: a, SourceEventID: "a1", Activity: controller.ActivityIdle})
	_, _ = r1.d.svc.RecordObservation(ctx, tw.ID, controller.Observation{Ref: b, SourceEventID: "b1", Activity: controller.ActivityIdle})

	if _, err := r1.d.svc.ConfigureRelay(ctx, tw.ID, controller.RelayConfigPatch{
		AutoRelay:       boolPtrD(true),
		ThresholdPct:    intPtrD(5),
		DrainTimeoutSec: intPtrD(20),
		Order:           strsPtrD("B"),
	}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)

	srcID, _ := r1.d.svc.Register(ctx, tw.ID, controller.InstructionRequest{
		Origin: controller.OriginUserDirect, Target: a, Condition: controller.Immediate, Body: "재시작 중복 방지 작업",
	})
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r1.d.svc.InstructionByID(ctx, tw.ID, srcID)
		return in.State == "accepted"
	}, "initial dispatch")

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
		in, _ := r1.d.svc.InstructionByID(ctx, tw.ID, srcID)
		return in.Handoff != nil && in.Handoff.SupersededBy != ""
	}, "emergency relay before restart")
	firstRelayedID := ""
	if in, err := r1.d.svc.InstructionByID(ctx, tw.ID, srcID); err == nil && in.Handoff != nil {
		firstRelayedID = in.Handoff.SupersededBy
	}

	// Stop daemon and restart on the same SQLite state.
	r1.stop()
	clock.Advance(5 * time.Second)
	r2 := start(t, home, fake.New(), func(d *Daemon) {
		d.SkipTmuxCheck = true
		d.Interval = 15 * time.Millisecond
		d.Now = clock.Now
		d.RelayUsageOverride = usageFn
	})

	// Safety invariant: restart pauses automation; resuming must still not duplicate the already-relayed work.
	towers, err := r2.d.svc.Towers(ctx)
	if err != nil || len(towers) != 1 || !towers[0].AutomationPaused {
		t.Fatalf("expected automation paused after restart: %+v err=%v", towers, err)
	}
	if err := r2.d.svc.SetAutomationPaused(ctx, tw.ID, false, ""); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)

	st, err := r2.d.svc.RelayStatus(ctx, tw.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.RecentRuns) != 1 || st.RecentRuns[0].TargetInstructionID != firstRelayedID {
		t.Fatalf("expected single idempotent relay run after restart, got %+v", st.RecentRuns)
	}
}

func TestRelayHardeningSharedAccountNoPingPong(t *testing.T) {
	clock := &relayTestClock{now: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}
	reset := clock.Now().Add(90 * time.Minute)
	var mu sync.Mutex
	var statuses []UsageStatus
	r, cid, a, a2 := setupRelayDaemon(t, clock, func(context.Context) []UsageStatus {
		mu.Lock()
		defer mu.Unlock()
		return statuses
	})
	ctx := context.Background()
	if _, err := r.d.svc.ConfigureRelay(ctx, cid, controller.RelayConfigPatch{
		AutoRelay:    boolPtrD(true),
		ThresholdPct: intPtrD(5),
	}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)

	srcID, _ := r.d.svc.Register(ctx, cid, controller.InstructionRequest{
		Origin: controller.OriginUserDirect, Target: a, Condition: controller.Immediate, Body: "같은 계정 핑퐁 방지",
	})
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, srcID)
		return in.State == "accepted"
	}, "initial dispatch")

	// Both A and B(a2) share the same exhausted account -> must halt with no_candidate and reset time, NOT ping-pong.
	mu.Lock()
	statuses = []UsageStatus{{
		Provider: "fake",
		State:    providers.UsageOK,
		Accounts: []UsageAccount{
			{
				Sessions: []UsageSession{{SessionID: a.SessionID, Alias: "A"}, {SessionID: a2.SessionID, Alias: "B"}},
				Windows:  []providers.LimitWindow{{Window: "5h", Remaining: 0, ResetsAt: &reset, ReadAt: clock.Now()}},
				ReadAt:   clock.Now(),
			},
		},
	}}
	mu.Unlock()

	waitUntil(t, 2*time.Second, func() bool {
		st, _ := r.d.svc.RelayStatus(ctx, cid, 10)
		return st.Config.HaltedReason != ""
	}, "halt when only peer shares exhausted account")

	st, _ := r.d.svc.RelayStatus(ctx, cid, 10)
	if !strings.Contains(st.Config.HaltedReason, "가장 빠른 초기화") {
		t.Fatalf("expected earliest reset hint in halted reason, got %q", st.Config.HaltedReason)
	}
	in, _ := r.d.svc.InstructionByID(ctx, cid, srcID)
	if in.Handoff != nil && in.Handoff.SupersededBy != "" {
		t.Fatalf("must not relay onto same exhausted account: %+v", in.Handoff)
	}
}

func TestRelayHardeningTargetExcludedMidDrainAndLateHandoffBlocked(t *testing.T) {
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
	_, _ = r.d.svc.RecordObservation(ctx, cid, controller.Observation{Ref: c, SourceEventID: "c-idle", Activity: controller.ActivityIdle})

	if _, err := r.d.svc.ConfigureRelay(ctx, cid, controller.RelayConfigPatch{
		AutoRelay:       boolPtrD(true),
		ThresholdPct:    intPtrD(5),
		DrainTimeoutSec: intPtrD(10),
		Order:           strsPtrD("B", "C"),
	}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)

	p, err := r.d.svc.Propose(ctx, cid, controller.Plan{
		Reply: "A 구현 후 C 리뷰",
		Actions: []controller.PlanAction{{
			Type:     "send",
			Target:   "A",
			Body:     "결제 정산 로직",
			When:     "now",
			Handoffs: []controller.HandoffStep{{Target: "C", Body: "리뷰"}},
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
	}, "initial dispatch")

	mu.Lock()
	statuses = []UsageStatus{{
		Provider: "fake",
		State:    providers.UsageOK,
		Accounts: []UsageAccount{
			{Sessions: []UsageSession{{SessionID: a.SessionID, Alias: "A"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 4, ResetsAt: &reset, ReadAt: clock.Now()}}, ReadAt: clock.Now()},
			{Sessions: []UsageSession{{SessionID: b.SessionID, Alias: "B"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 80, ResetsAt: &reset, ReadAt: clock.Now()}}, ReadAt: clock.Now()},
			{Sessions: []UsageSession{{SessionID: c.SessionID, Alias: "C"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 70, ResetsAt: &reset, ReadAt: clock.Now()}}, ReadAt: clock.Now()},
		},
	}}
	mu.Unlock()

	waitUntil(t, 2*time.Second, func() bool {
		st, _ := r.d.svc.RelayStatus(ctx, cid, 10)
		return len(st.RecentRuns) == 1 && st.RecentRuns[0].State == controller.RelayStateDraining
	}, "drain started targeting B")

	// Exclude B mid-drain -> on timeout, emergency relay falls back safely to C.
	if _, err := r.d.svc.Exclude(ctx, cid, b, "test"); err != nil {
		t.Fatal(err)
	}
	clock.Advance(15 * time.Second)
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, srcID)
		return in.Handoff != nil && in.Handoff.SupersededBy != ""
	}, "fallback emergency relay to C")

	srcIn, _ := r.d.svc.InstructionByID(ctx, cid, srcID)
	relayedIn, _ := r.d.svc.InstructionByID(ctx, cid, srcIn.Handoff.SupersededBy)
	if relayedIn.Target.SessionID != c.SessionID {
		t.Fatalf("expected fallback target C, got %+v", relayedIn.Target)
	}
	if relayedIn.Handoff == nil || len(relayedIn.Handoff.Steps) != 0 {
		t.Fatalf("expected next step C consumed on fallback to C (no self-handoff deadlock), got %+v", relayedIn.Handoff)
	}

	// Late handoff from exhausted A is rejected with already_relayed.
	_, err = r.d.svc.Advance(ctx, cid, a, srcID, "뒤늦은 인계", false)
	var aErr *controller.AgentError
	if !errors.As(err, &aErr) || aErr.ErrorCode != "already_relayed" {
		t.Fatalf("expected already_relayed error, got %v", err)
	}

	// C can cleanly finish the folded chain via report.
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, relayedIn.ID)
		return in.State == "accepted"
	}, "relayed instruction accepted on C")
	if _, err := r.d.svc.Advance(ctx, cid, c, relayedIn.ID, "결제 정산 구현 및 리뷰 완료", true); err != nil {
		t.Fatalf("C report after folded relay failed: %v", err)
	}
}

func TestRelayHardeningHugeMultibytePackAndUTF8(t *testing.T) {
	hugeOrig := strings.Repeat("🚀한글요구사항설명1234567890", 3000)
	hugeReply := strings.Repeat("중간로그🔥가나다라마바사\n", 4000) + "최종핵심결론:남은테스트1건"
	pack := BuildRelayPack(context.Background(), RelayPackInput{
		SourceAlias:         "claude-kr",
		SourceProvider:      "claude",
		TriggerDetail:       "weekly 0%",
		SourceInstructionID: "ins_huge",
		OriginalBody:        hugeOrig,
		ProjectRoot:         t.TempDir(),
		LatestReply:         hugeReply,
		HopNumber:           3,
		MaxHops:             5,
	})
	if len(pack) > controller.MaxPlanBody {
		t.Fatalf("pack bytes %d > MaxPlanBody %d", len(pack), controller.MaxPlanBody)
	}
	if !utf8.ValidString(pack) {
		t.Fatal("pack broke UTF-8 boundary")
	}
	if !strings.Contains(pack, "최종핵심결론:남은테스트1건") {
		t.Fatalf("tail of latest reply was not preserved:\n%s", pack[max(0, len(pack)-400):])
	}
}
