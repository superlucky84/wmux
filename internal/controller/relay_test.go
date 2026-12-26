package controller

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
)

func boolPtr(v bool) *bool        { return &v }
func intPtr(v int) *int           { return &v }
func strsPtr(v ...string) *[]string { return &v }

func TestRelayDefaultsOffAndNonRetroactive(t *testing.T) {
	f := newDispatchFixture(t)
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	f.svc.SetNow(func() time.Time { return now })

	cfg, err := f.svc.RelayConfig(f.ctx, f.auth)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AutoRelay || cfg.AutoPromote || cfg.AutoLaunch || cfg.ThresholdPct != DefaultRelayThresholdPct ||
		cfg.DrainTimeoutSec != DefaultRelayDrainTimeoutSec || cfg.MaxHops != DefaultRelayMaxHops ||
		cfg.MaxDurationMin != DefaultRelayMaxDurationMin || cfg.MaxFailures != DefaultRelayMaxFailures ||
		cfg.AutoPromoteAfterSec != DefaultAutoPromoteAfterSec {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	// Out-of-range values are rejected.
	if _, err := f.svc.ConfigureRelay(f.ctx, f.auth, RelayConfigPatch{ThresholdPct: intPtr(0)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("threshold 0: %v", err)
	}
	if _, err := f.svc.ConfigureRelay(f.ctx, f.auth, RelayConfigPatch{ThresholdPct: intPtr(31)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("threshold 31: %v", err)
	}
	if _, err := f.svc.ConfigureRelay(f.ctx, f.auth, RelayConfigPatch{LaunchProviders: strsPtr("unknown")}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid provider: %v", err)
	}

	// Enable auto_relay and auto_promote: enabled_at stamps are recorded.
	updated, err := f.svc.ConfigureRelay(f.ctx, f.auth, RelayConfigPatch{
		AutoRelay:       boolPtr(true),
		ThresholdPct:    intPtr(8),
		Order:           strsPtr(" A ", "B", "A", ""),
		AutoPromote:     boolPtr(true),
		LaunchProviders: strsPtr("Codex", "claude", "codex"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !updated.AutoRelay || !updated.AutoPromote || updated.ThresholdPct != 8 || updated.AutoRelayEnabledAt == "" || updated.AutoPromoteEnabledAt == "" {
		t.Fatalf("unexpected updated config: %+v", updated)
	}
	if strings.Join(updated.Order, ",") != "A,B" || strings.Join(updated.LaunchProviders, ",") != "codex,claude" {
		t.Fatalf("order/providers not normalized: %+v", updated)
	}
	firstEnabledAt := updated.AutoRelayEnabledAt

	// Updating while already enabled keeps the original enabled_at stamp.
	now = now.Add(5 * time.Minute)
	again, err := f.svc.ConfigureRelay(f.ctx, f.auth, RelayConfigPatch{
		AutoRelay:    boolPtr(true),
		ThresholdPct: intPtr(6),
	})
	if err != nil {
		t.Fatal(err)
	}
	if again.AutoRelayEnabledAt != firstEnabledAt {
		t.Fatalf("enabled_at changed on re-enable: got %q want %q", again.AutoRelayEnabledAt, firstEnabledAt)
	}

	// Snapshot exposes relay summary fields.
	towers, err := f.svc.Towers(f.ctx)
	if err != nil || len(towers) == 0 {
		t.Fatalf("towers: %v", err)
	}
	var found *TowerSummary
	for i := range towers {
		if towers[i].ID == f.auth {
			found = &towers[i]
		}
	}
	if found == nil || !found.AutoRelay || found.RelayThresholdPct != 6 || !found.AutoPromote {
		t.Fatalf("snapshot missing relay fields: %+v", found)
	}

	// Turning off clears enabled_at.
	off, err := f.svc.ConfigureRelay(f.ctx, f.auth, RelayConfigPatch{AutoRelay: boolPtr(false), AutoPromote: boolPtr(false)})
	if err != nil {
		t.Fatal(err)
	}
	if off.AutoRelay || off.AutoRelayEnabledAt != "" || off.AutoPromote || off.AutoPromoteEnabledAt != "" {
		t.Fatalf("expected cleared timestamps: %+v", off)
	}
}

func TestRelayCandidateSkipsSameExhaustedAccount(t *testing.T) {
	source := SessionSummary{SessionID: "s1", Alias: "claude-1", Provider: "claude", Role: "impl", ProjectRoot: "/proj", Epoch: 1, Activity: ActivityIdle}
	sameAcct := SessionSummary{SessionID: "s2", Alias: "claude-2", Provider: "claude", Role: "impl", ProjectRoot: "/proj", Epoch: 1, Activity: ActivityIdle}
	busyCodex := SessionSummary{SessionID: "s3", Alias: "codex-busy", Provider: "codex", Role: "impl", ProjectRoot: "/proj", Epoch: 1, Activity: ActivityWorking}
	lowCodex := SessionSummary{SessionID: "s4", Alias: "codex-low", Provider: "codex", Role: "impl", ProjectRoot: "/proj", Epoch: 1, Activity: ActivityIdle}
	goodCodex := SessionSummary{SessionID: "s5", Alias: "codex-ok", Provider: "codex", Role: "impl", ProjectRoot: "/proj", Epoch: 1, Activity: ActivityIdle}
	unknownAgy := SessionSummary{SessionID: "s6", Alias: "agy-1", Provider: "antigravity", Role: "review", ProjectRoot: "/other", Epoch: 1, Activity: ActivityIdle}

	tower := TowerSummary{Sessions: []SessionSummary{source, sameAcct, busyCodex, lowCodex, goodCodex, unknownAgy}}
	cfg := RelayConfig{ThresholdPct: 5}
	hints := map[string]SessionUsageHint{
		"s1": {SessionID: "s1", AccountKey: "claude:acct-1", Known: true, MinRemaining: 3, Exhausted: false},
		"s2": {SessionID: "s2", AccountKey: "claude:acct-1", Known: true, MinRemaining: 80}, // same account must be skipped
		"s3": {SessionID: "s3", AccountKey: "codex:acct-1", Known: true, MinRemaining: 90},
		"s4": {SessionID: "s4", AccountKey: "codex:acct-2", Known: true, MinRemaining: 10}, // <= max(5+5,10) = 10 -> skipped
		"s5": {SessionID: "s5", AccountKey: "codex:acct-3", Known: true, MinRemaining: 55},
		"s6": {SessionID: "s6", Known: false},
	}

	got := SelectRelayCandidate(tower, source, cfg, hints, nil)
	if !got.Found || got.Candidate.SessionID != "s5" {
		t.Fatalf("got %+v, want s5 (codex-ok)", got)
	}
	if got.SkipReasons["claude-2"] != "same_exhausted_account" {
		t.Fatalf("expected same_exhausted_account skip reason, got %+v", got.SkipReasons)
	}
	if got.SkipReasons["codex-busy"] != "not_idle:working" {
		t.Fatalf("expected not_idle skip reason, got %+v", got.SkipReasons)
	}
	if !strings.HasPrefix(got.SkipReasons["codex-low"], "low_quota:") {
		t.Fatalf("expected low_quota skip reason, got %+v", got.SkipReasons)
	}

	// Explicit relay_order can pick an unobserved candidate on a different provider (DC-69 #4).
	cfgExplicit := RelayConfig{ThresholdPct: 5, Order: []string{"agy-1", "codex-ok"}}
	gotExplicit := SelectRelayCandidate(tower, source, cfgExplicit, hints, nil)
	if !gotExplicit.Found || gotExplicit.Candidate.SessionID != "s6" {
		t.Fatalf("explicit order different provider: got %+v, want s6", gotExplicit)
	}

	// Without explicit relay_order, unknown quota is not guessed.
	towerOnlyUnknown := TowerSummary{Sessions: []SessionSummary{source, unknownAgy}}
	gotNone := SelectRelayCandidate(towerOnlyUnknown, source, cfg, hints, nil)
	if gotNone.Found || gotNone.SkipReasons["agy-1"] != "usage_unknown" {
		t.Fatalf("implicit unknown candidate should be skipped: %+v", gotNone)
	}
}

func TestRelayCircuitBreakerMaxHops(t *testing.T) {
	f := newDispatchFixture(t)
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	f.svc.SetNow(func() time.Time { return now })

	cfg, err := f.svc.ConfigureRelay(f.ctx, f.auth, RelayConfigPatch{
		AutoRelay: boolPtr(true),
		MaxHops:   intPtr(2),
	})
	if err != nil {
		t.Fatal(err)
	}

	for i, srcID := range []string{"ins_root", "ins_hop1"} {
		now = now.Add(time.Minute)
		_, created, err := f.svc.RecordRelayRun(f.ctx, RecordRelayRunRequest{
			ControllerID:        f.auth,
			RootInstructionID:   "ins_root",
			SourceInstructionID: srcID,
			SourceSessionID:     f.ref.SessionID,
			TriggerKind:         RelayTriggerReactiveZero,
			TriggerKey:          "zero:" + srcID,
			State:               RelayStateRelayed,
		})
		if err != nil || !created {
			t.Fatalf("hop %d: created=%v err=%v", i+1, created, err)
		}
	}

	cb, err := f.svc.CheckCircuitBreaker(f.ctx, f.auth, "ins_root", cfg, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if !cb.Tripped || cb.Reason != "max_hops" || cb.Hops != 2 {
		t.Fatalf("expected max_hops trip, got %+v", cb)
	}

	// HaltRelay records tower halted reason, ResetRelay clears it.
	if err := f.svc.HaltRelay(f.ctx, f.auth, "", "max_hops", "최대 릴레이 횟수(2회)에 도달했습니다"); err != nil {
		t.Fatal(err)
	}
	st, err := f.svc.RelayStatus(f.ctx, f.auth, 10)
	if err != nil || st.Config.HaltedReason == "" {
		t.Fatalf("expected halted reason: %+v err=%v", st, err)
	}
	if err := f.svc.ResetRelay(f.ctx, f.auth); err != nil {
		t.Fatal(err)
	}
	st2, err := f.svc.RelayStatus(f.ctx, f.auth, 10)
	if err != nil || st2.Config.HaltedReason != "" {
		t.Fatalf("expected cleared halted reason: %+v err=%v", st2, err)
	}
}

func TestRelayCircuitBreakerMaxDurationAndMaxFailures(t *testing.T) {
	f := newDispatchFixture(t)
	start := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	now := start
	f.svc.SetNow(func() time.Time { return now })

	cfg, err := f.svc.ConfigureRelay(f.ctx, f.auth, RelayConfigPatch{
		AutoRelay:      boolPtr(true),
		MaxHops:        intPtr(10),
		MaxDurationMin: intPtr(30),
		MaxFailures:    intPtr(3),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Two failures, then one success resets consecutive failures.
	for i, state := range []RelayState{RelayStateFailed, RelayStateFailed, RelayStateRelayed, RelayStateFailed, RelayStateFailed} {
		now = now.Add(time.Minute)
		_, _, err := f.svc.RecordRelayRun(f.ctx, RecordRelayRunRequest{
			ControllerID:        f.auth,
			RootInstructionID:   "ins_dur",
			SourceInstructionID: "ins_dur",
			SourceSessionID:     f.ref.SessionID,
			TriggerKind:         RelayTriggerReactiveLimitError,
			TriggerKey:          "k" + string(rune('a'+i)),
			State:               state,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	cb, err := f.svc.CheckCircuitBreaker(f.ctx, f.auth, "ins_dur", cfg, now.Add(time.Minute))
	if err != nil || cb.Tripped || cb.ConsecutiveFailures != 2 {
		t.Fatalf("expected 2 consecutive failures (not tripped), got %+v err=%v", cb, err)
	}

	// Third consecutive failure trips max_failures.
	now = now.Add(time.Minute)
	if _, _, err := f.svc.RecordRelayRun(f.ctx, RecordRelayRunRequest{
		ControllerID:        f.auth,
		RootInstructionID:   "ins_dur",
		SourceInstructionID: "ins_dur",
		SourceSessionID:     f.ref.SessionID,
		TriggerKind:         RelayTriggerReactiveLimitError,
		TriggerKey:          "kf",
		State:               RelayStateFailed,
	}); err != nil {
		t.Fatal(err)
	}
	cbFail, err := f.svc.CheckCircuitBreaker(f.ctx, f.auth, "ins_dur", cfg, now)
	if err != nil || !cbFail.Tripped || cbFail.Reason != "max_failures" {
		t.Fatalf("expected max_failures trip, got %+v err=%v", cbFail, err)
	}

	// Duration limit trips max_duration on a chain without consecutive failures.
	if _, _, err := f.svc.RecordRelayRun(f.ctx, RecordRelayRunRequest{
		ControllerID:        f.auth,
		RootInstructionID:   "ins_time",
		SourceInstructionID: "ins_time",
		SourceSessionID:     f.ref.SessionID,
		TriggerKind:         RelayTriggerReactiveZero,
		TriggerKey:          "kt1",
		State:               RelayStateRelayed,
	}); err != nil {
		t.Fatal(err)
	}
	cbDur, err := f.svc.CheckCircuitBreaker(f.ctx, f.auth, "ins_time", cfg, now.Add(31*time.Minute))
	if err != nil || !cbDur.Tripped || cbDur.Reason != "max_duration" {
		t.Fatalf("expected max_duration trip, got %+v err=%v", cbDur, err)
	}
}

func TestRelayIdempotentAcrossRestartsAndLimitedDispatch(t *testing.T) {
	f := newDispatchFixture(t)
	ctx, cid, a := f.ctx, f.auth, f.ref
	b := f.invite(cid, "B")
	c := f.invite(cid, "C")
	_ = c

	// Configure sharing + auto_relay and start an approved handoff chain on A (next: C).
	f.svc.SetSharing(ctx, cid, true)
	if _, err := f.svc.ConfigureRelay(ctx, cid, RelayConfigPatch{AutoRelay: boolPtr(true)}); err != nil {
		t.Fatal(err)
	}
	act := send("A", "인증 모듈 구현", "now", "")
	act.Handoffs = []HandoffStep{{Target: "C", Body: "리뷰 진행"}}
	plan := Plan{Actions: []PlanAction{act}}
	p := f.propose(cid, plan)
	if p.Proposal == nil {
		t.Fatalf("propose failed: %+v", p.Problems)
	}
	ids, err := f.svc.ConfirmProposal(ctx, cid, p.Proposal.ID)
	if err != nil || len(ids) != 1 {
		t.Fatalf("confirm: %v %v", ids, err)
	}
	srcID := ids[0]
	f.idle()
	f.run()

	// ExecuteEmergencyRelay moves work from A to B and inherits C as the remaining handoff step.
	res1, err := f.svc.ExecuteEmergencyRelay(ctx, EmergencyRelayRequest{
		ControllerID:        cid,
		SourceInstructionID: srcID,
		Source:              a,
		TargetAlias:         "B",
		TriggerKind:         RelayTriggerReactiveZero,
		TriggerKey:          "zero:5h",
		TriggerDetail:       "5h 0%",
		Body:                "[자동 릴레이] A 한도 소진 → B 이어받기",
	})
	if err != nil || !res1.Created || res1.NewInstructionID == "" {
		t.Fatalf("first relay failed: %+v err=%v", res1, err)
	}

	// Repeating the same relay (e.g. after daemon restart) is idempotent and creates no duplicate instruction.
	res2, err := f.svc.ExecuteEmergencyRelay(ctx, EmergencyRelayRequest{
		ControllerID:        cid,
		SourceInstructionID: srcID,
		Source:              a,
		TargetAlias:         "B",
		TriggerKind:         RelayTriggerReactiveZero,
		TriggerKey:          "zero:5h",
		TriggerDetail:       "5h 0%",
		Body:                "[자동 릴레이] A 한도 소진 → B 이어받기",
	})
	if err != nil || res2.Created || !res2.AlreadySuperseded || res2.NewInstructionID != res1.NewInstructionID {
		t.Fatalf("second relay should be idempotent: %+v err=%v", res2, err)
	}
	if got := f.count("SELECT count(*) FROM instructions"); got != 2 {
		t.Fatalf("instruction count = %d, want 2", got)
	}

	// Verify relayed instruction carries Approved=true, Relayed=true, RelayID, and inherited Steps=[C].
	relayedIn := f.instruction(cid, res1.NewInstructionID)
	if relayedIn.Handoff == nil || !relayedIn.Handoff.Approved || !relayedIn.Handoff.Relayed ||
		relayedIn.Handoff.RelayID != res1.RelayRun.RelayID || len(relayedIn.Handoff.Steps) != 1 || relayedIn.Handoff.Steps[0].Target != "C" {
		t.Fatalf("unexpected relayed handoff: %+v", relayedIn.Handoff)
	}

	// Exhausted source session A trying to call handoff late is rejected with already_relayed.
	_, err = f.svc.Advance(ctx, cid, a, srcID, "늦은 인계", false)
	var aErr *AgentError
	if !errors.As(err, &aErr) || aErr.ErrorCode != "already_relayed" {
		t.Fatalf("expected already_relayed AgentError, got %v", err)
	}

	// Relayed instruction passes through a limited delivery path without manual confirm (DC-70 #5).
	f.provider.SubmitLevel = providers.Limited
	f.observe(cid, b, "idle-b", ActivityIdle, "", false)
	f.run()
	if got := f.instruction(cid, res1.NewInstructionID).State; got != "accepted" {
		t.Fatalf("relayed instruction on limited path state = %q, want accepted", got)
	}
}

func TestRelayResetClearsCircuitBreakerWindow(t *testing.T) {
	f := newDispatchFixture(t)
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	f.svc.SetNow(func() time.Time { return now })

	cfg, err := f.svc.ConfigureRelay(f.ctx, f.auth, RelayConfigPatch{
		AutoRelay:   boolPtr(true),
		MaxHops:     intPtr(2),
		MaxFailures: intPtr(2),
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, srcID := range []string{"ins_r1", "ins_r2"} {
		now = now.Add(time.Second)
		if _, _, err := f.svc.RecordRelayRun(f.ctx, RecordRelayRunRequest{
			ControllerID:        f.auth,
			RootInstructionID:   "ins_r1",
			SourceInstructionID: srcID,
			SourceSessionID:     f.ref.SessionID,
			TriggerKind:         RelayTriggerReactiveZero,
			TriggerKey:          "zero:" + srcID,
			State:               RelayStateRelayed,
		}); err != nil {
			t.Fatal(err)
		}
	}
	cb, err := f.svc.CheckCircuitBreaker(f.ctx, f.auth, "ins_r1", cfg, now.Add(time.Second))
	if err != nil || !cb.Tripped || cb.Reason != "max_hops" {
		t.Fatalf("expected max_hops trip before reset: %+v err=%v", cb, err)
	}

	// HaltRelayFor records a state='halted' audit row in relay_runs (H1).
	now = now.Add(time.Second)
	if err := f.svc.HaltRelayFor(f.ctx, HaltRelayRequest{
		ControllerID:        f.auth,
		RootInstructionID:   "ins_r1",
		SourceInstructionID: "ins_r2",
		SourceSessionID:     f.ref.SessionID,
		TriggerKind:         RelayTriggerReactiveZero,
		HaltReason:          "max_hops",
		Detail:              "최대 릴레이 횟수 도달",
	}); err != nil {
		t.Fatal(err)
	}
	st, err := f.svc.RelayStatus(f.ctx, f.auth, 10)
	if err != nil || len(st.RecentRuns) == 0 || st.RecentRuns[0].State != RelayStateHalted {
		t.Fatalf("expected state='halted' run recorded, got %+v err=%v", st.RecentRuns, err)
	}

	// ResetRelay records relay_reset_at and clears prior hops & failures from the breaker window (H1).
	now = now.Add(time.Second)
	if err := f.svc.ResetRelay(f.ctx, f.auth); err != nil {
		t.Fatal(err)
	}
	cfgAfter, err := f.svc.RelayConfig(f.ctx, f.auth)
	if err != nil || cfgAfter.HaltedReason != "" {
		t.Fatalf("expected cleared halt after reset: %+v err=%v", cfgAfter, err)
	}
	cbAfter, err := f.svc.CheckCircuitBreaker(f.ctx, f.auth, "ins_r1", cfgAfter, now.Add(time.Second))
	if err != nil || cbAfter.Tripped || cbAfter.Hops != 0 || cbAfter.ConsecutiveFailures != 0 {
		t.Fatalf("circuit breaker must be clear after ResetRelay: %+v err=%v", cbAfter, err)
	}

	// Same check for consecutive failures: 2 failures trip max_failures, ResetRelay clears them.
	for i := 0; i < 2; i++ {
		now = now.Add(time.Second)
		if _, _, err := f.svc.RecordRelayRun(f.ctx, RecordRelayRunRequest{
			ControllerID:        f.auth,
			RootInstructionID:   "ins_fail",
			SourceInstructionID: "ins_fail",
			SourceSessionID:     f.ref.SessionID,
			TriggerKind:         RelayTriggerReactiveLimitError,
			TriggerKey:          "fail:" + string(rune('a'+i)),
			State:               RelayStateFailed,
		}); err != nil {
			t.Fatal(err)
		}
	}
	cbFail, err := f.svc.CheckCircuitBreaker(f.ctx, f.auth, "ins_fail", cfgAfter, now.Add(time.Second))
	if err != nil || !cbFail.Tripped || cbFail.Reason != "max_failures" {
		t.Fatalf("expected max_failures trip: %+v err=%v", cbFail, err)
	}
	now = now.Add(time.Second)
	if err := f.svc.ResetRelay(f.ctx, f.auth); err != nil {
		t.Fatal(err)
	}
	cbFailAfter, err := f.svc.CheckCircuitBreaker(f.ctx, f.auth, "ins_fail", cfgAfter, now.Add(time.Second))
	if err != nil || cbFailAfter.Tripped || cbFailAfter.ConsecutiveFailures != 0 {
		t.Fatalf("expected failures cleared after ResetRelay: %+v err=%v", cbFailAfter, err)
	}
}

func TestRelayEmergencyConsumesNextStepAndRespectsSharingOff(t *testing.T) {
	f := newDispatchFixture(t)
	ctx, cid, a := f.ctx, f.auth, f.ref
	b := f.invite(cid, "B")
	c := f.invite(cid, "C")

	// Case 1: sharing_enabled = 0, non-handoff user_direct relayed A -> B must NOT attach Handoff (no spurious ⚠ 보고 누락?, C2).
	if _, err := f.svc.ConfigureRelay(ctx, cid, RelayConfigPatch{AutoRelay: boolPtr(true)}); err != nil {
		t.Fatal(err)
	}
	plainID, err := f.svc.Register(ctx, cid, InstructionRequest{
		Origin: OriginUserDirect, Target: a, Condition: Immediate, Body: "공유 꺼짐 일반 지시",
	})
	if err != nil {
		t.Fatal(err)
	}
	f.idle()
	f.run()
	resPlain, err := f.svc.ExecuteEmergencyRelay(ctx, EmergencyRelayRequest{
		ControllerID:        cid,
		SourceInstructionID: plainID,
		Source:              a,
		TargetAlias:         "B",
		TriggerKind:         RelayTriggerReactiveZero,
		TriggerKey:          "zero:plain",
		TriggerDetail:       "5h 0%",
		Body:                "[자동 릴레이] 공유 꺼짐 일반 지시",
	})
	if err != nil || !resPlain.Created {
		t.Fatalf("plain relay failed: %+v err=%v", resPlain, err)
	}
	relayedPlain := f.instruction(cid, resPlain.NewInstructionID)
	if relayedPlain.Handoff != nil {
		t.Fatalf("sharing=off non-handoff relay must have Handoff==nil, got %+v", relayedPlain.Handoff)
	}
	if srcPlain := f.instruction(cid, plainID); srcPlain.Handoff == nil || srcPlain.Handoff.SupersededBy != resPlain.NewInstructionID {
		t.Fatalf("source instruction missing SupersededBy: %+v", srcPlain.Handoff)
	}

	// Case 2: sharing_enabled = 1, A -> C approved handoff relayed onto C consumes Steps[0] so C reports instead of self-handoff deadlock (C2).
	f.svc.SetSharing(ctx, cid, true)
	act := send("A", "결제 구현", "now", "")
	act.Handoffs = []HandoffStep{{Target: "C", Body: "리뷰"}}
	p := f.propose(cid, Plan{Actions: []PlanAction{act}})
	if p.Proposal == nil {
		t.Fatalf("propose failed: %+v", p.Problems)
	}
	ids, err := f.svc.ConfirmProposal(ctx, cid, p.Proposal.ID)
	if err != nil || len(ids) != 1 {
		t.Fatalf("confirm: %v %v", ids, err)
	}
	f.idle()
	f.run()

	resFold, err := f.svc.ExecuteEmergencyRelay(ctx, EmergencyRelayRequest{
		ControllerID:        cid,
		SourceInstructionID: ids[0],
		Source:              a,
		TargetAlias:         "C",
		TriggerKind:         RelayTriggerReactiveZero,
		TriggerKey:          "zero:fold",
		TriggerDetail:       "5h 0%",
		Body:                "[자동 릴레이] C가 바로 이어받음",
	})
	if err != nil || !resFold.Created {
		t.Fatalf("fold relay failed: %+v err=%v", resFold, err)
	}
	relayedC := f.instruction(cid, resFold.NewInstructionID)
	if relayedC.Handoff == nil || !relayedC.Handoff.Approved || len(relayedC.Handoff.Steps) != 0 {
		t.Fatalf("expected Steps[0] consumed when relaying onto next-step member C, got %+v", relayedC.Handoff)
	}
	f.observe(cid, c, "idle-c", ActivityIdle, "", false)
	f.run()
	if _, err := f.svc.Advance(ctx, cid, c, relayedC.ID, "구현 및 리뷰 완료", true); err != nil {
		t.Fatalf("C should complete folded chain via report: %v", err)
	}
	_ = b
}

func TestRelayActiveInstructionsExcludeDrainPromptAndCompletedTasks(t *testing.T) {
	f := newDispatchFixture(t)
	ctx, cid, a := f.ctx, f.auth, f.ref
	_ = f.invite(cid, "B")
	if _, err := f.svc.ConfigureRelay(ctx, cid, RelayConfigPatch{AutoRelay: boolPtr(true)}); err != nil {
		t.Fatal(err)
	}

	srcID, err := f.svc.Register(ctx, cid, InstructionRequest{
		Origin: OriginUserDirect, Target: a, Condition: Immediate, Body: "원본 작업",
	})
	if err != nil {
		t.Fatal(err)
	}
	f.idle()
	f.run()

	// Register a proactive drain prompt on A; ActiveRelayInstructions must exclude the drain prompt itself (C1).
	run, created, err := f.svc.RecordRelayRun(ctx, RecordRelayRunRequest{
		ControllerID:        cid,
		RootInstructionID:   srcID,
		SourceInstructionID: srcID,
		SourceSessionID:     a.SessionID,
		TargetSessionID:     "sess-b",
		TriggerKind:         RelayTriggerProactiveThreshold,
		TriggerKey:          "drain:" + srcID,
		TriggerDetail:       "5h 4%",
		State:               RelayStateDraining,
	})
	if err != nil || !created || run.RelayID == "" {
		t.Fatalf("RecordRelayRun drain: run=%+v created=%v err=%v", run, created, err)
	}
	promptID, err := f.svc.RegisterDrainPrompt(ctx, cid, a, run.RelayID, srcID, "B", "5h 4%")
	if err != nil || promptID == "" {
		t.Fatalf("RegisterDrainPrompt: promptID=%q err=%v", promptID, err)
	}
	f.run()

	active, err := f.svc.ActiveRelayInstructions(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || active[0].ID != srcID {
		t.Fatalf("ActiveRelayInstructions should return only original srcID=%s (not drain prompt %s), got %+v", srcID, promptID, active)
	}

	// Once A's task completes, non-handoff user_direct instruction must no longer appear as active relay work (C1).
	task := f.start(cid, a)
	replyID := f.capture(cid, task, "r-done", "완료했습니다.")
	f.observe(cid, a, "idle-after-done", ActivityIdle, "", false)
	if err := f.svc.Complete(ctx, cid, task, Completion{Basis: BasisReport, ReplyID: replyID, BackgroundClear: true}); err != nil {
		t.Fatal(err)
	}
	activeAfter, err := f.svc.ActiveRelayInstructions(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	if len(activeAfter) != 0 {
		t.Fatalf("completed task must not remain eligible for relay: %+v", activeAfter)
	}
}
