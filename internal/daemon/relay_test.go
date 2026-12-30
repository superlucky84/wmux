package daemon

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/fake"
)

func boolPtrD(v bool) *bool        { return &v }
func intPtrD(v int) *int           { return &v }
func strsPtrD(v ...string) *[]string { return &v }

func TestBuildRelayPackBudgetAndSections(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-b", "feat/relay-test")
	if err := os.WriteFile(filepath.Join(dir, "app.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "app.go")
	run("commit", "-m", "init")
	if err := os.WriteFile(filepath.Join(dir, "app.go"), []byte("package app\nfunc X() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("SUPER_SECRET_TOKEN=do_not_leak_me\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	pack := BuildRelayPack(context.Background(), RelayPackInput{
		SourceAlias:         "claude-1",
		SourceProvider:      "claude",
		TriggerDetail:       "5h 0%",
		SourceInstructionID: "ins_100",
		OriginalBody:        strings.Repeat("한글 원래 지시 내용 ", 400),
		ProjectRoot:         dir,
		LatestReply:         strings.Repeat("이전 진행 로그\n", 400) + "마지막 결론: 테스트 2건 남음",
		HopNumber:           2,
		MaxHops:             5,
		NextHandoffTarget:   "reviewer",
		NextHandoffBody:     "최종 리뷰",
	})

	if len(pack) > controller.MaxPlanBody {
		t.Fatalf("pack exceeded MaxPlanBody: %d > %d", len(pack), controller.MaxPlanBody)
	}
	if !utf8.ValidString(pack) {
		t.Fatal("pack is not valid UTF-8")
	}
	for _, want := range []string{"#2/5", "claude-1(claude)", "feat/relay-test", "app.go", "마지막 결론: 테스트 2건 남음", "reviewer"} {
		if !strings.Contains(pack, want) {
			t.Fatalf("pack missing %q:\n%s", want, pack)
		}
	}
	if strings.Contains(pack, "do_not_leak_me") {
		t.Fatalf("pack leaked .env secret content:\n%s", pack)
	}
}

func TestBuildRelayPackWithoutGitRepo(t *testing.T) {
	dir := t.TempDir()
	pack := BuildRelayPack(context.Background(), RelayPackInput{
		SourceAlias:         "A",
		SourceProvider:      "codex",
		TriggerDetail:       "rate_limit",
		SourceInstructionID: "ins_1",
		OriginalBody:        "버그 수정",
		ProjectRoot:         dir,
		LatestReply:         "원인 파악 완료",
		HopNumber:           1,
		MaxHops:             5,
	})
	if !strings.Contains(pack, "git 저장소 아님") || !strings.Contains(pack, "버그 수정") || !strings.Contains(pack, "원인 파악 완료") {
		t.Fatalf("unexpected non-git pack:\n%s", pack)
	}
}

type relayTestClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *relayTestClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *relayTestClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func setupRelayDaemon(t *testing.T, clock *relayTestClock, usageFn func(context.Context) []UsageStatus) (*running, string, controller.SessionRef, controller.SessionRef) {
	t.Helper()
	prov := fake.New()
	r := start(t, shortHome(t), prov, func(d *Daemon) {
		d.SkipTmuxCheck = true
		d.Interval = 15 * time.Millisecond
		d.Now = clock.Now
		d.RelayUsageOverride = usageFn
	})
	ctx := context.Background()
	tw, err := r.d.svc.CreateController(ctx, controller.Controller{Name: "relay-tower"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.d.svc.SetSharing(ctx, tw.ID, true); err != nil {
		t.Fatal(err)
	}
	a, err := r.d.svc.Invite(ctx, tw.ID, "A", "fake", controller.Binding{PaneID: "%1", NativeConversationID: "conv-a"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.d.svc.Invite(ctx, tw.ID, "B", "fake", controller.Binding{PaneID: "%2", NativeConversationID: "conv-b"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.d.svc.RecordObservation(ctx, tw.ID, controller.Observation{Ref: a, SourceEventID: "init-a", Activity: controller.ActivityIdle}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.d.svc.RecordObservation(ctx, tw.ID, controller.Observation{Ref: b, SourceEventID: "init-b", Activity: controller.ActivityIdle}); err != nil {
		t.Fatal(err)
	}
	return r, tw.ID, a, b
}

func waitUntil(t *testing.T, timeout time.Duration, check func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestRelayProactiveDrainThenGracefulHandoff(t *testing.T) {
	clock := &relayTestClock{now: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}
	var mu sync.Mutex
	var statuses []UsageStatus
	r, cid, a, b := setupRelayDaemon(t, clock, func(context.Context) []UsageStatus {
		mu.Lock()
		defer mu.Unlock()
		return statuses
	})
	ctx := context.Background()
	if _, err := r.d.svc.ConfigureRelay(ctx, cid, controller.RelayConfigPatch{
		AutoRelay:       boolPtrD(true),
		ThresholdPct:    intPtrD(5),
		DrainTimeoutSec: intPtrD(45),
		Order:           strsPtrD("B"),
	}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)

	// Start an approved handoff instruction on A -> B.
	p, err := r.d.svc.Propose(ctx, cid, controller.Plan{
		Reply: "A가 구현 후 B에게 인계",
		Actions: []controller.PlanAction{{
			Type:     "send",
			Target:   "A",
			Body:     "결제 모듈 작성",
			When:     "now",
			Handoffs: []controller.HandoffStep{{Target: "B", Body: "이어서 마무리"}},
		}},
	})
	if err != nil || p.Proposal == nil {
		t.Fatalf("propose: %+v %v", p, err)
	}
	ids, err := r.d.svc.ConfirmProposal(ctx, cid, p.Proposal.ID)
	if err != nil || len(ids) != 1 {
		t.Fatalf("confirm: %v %v", ids, err)
	}
	srcID := ids[0]
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, srcID)
		return in.State == "accepted"
	}, "initial dispatch to A")

	// Drop A's remaining quota to 4% (<= 5% threshold), B has 80%.
	reset := clock.Now().Add(2 * time.Hour)
	mu.Lock()
	statuses = []UsageStatus{{
		Provider: "fake",
		State:    providers.UsageOK,
		Accounts: []UsageAccount{
			{Sessions: []UsageSession{{SessionID: a.SessionID, Alias: "A"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 4, ResetsAt: &reset, ReadAt: clock.Now()}}, ReadAt: clock.Now()},
			{Sessions: []UsageSession{{SessionID: b.SessionID, Alias: "B"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 80, ResetsAt: &reset, ReadAt: clock.Now()}}, ReadAt: clock.Now()},
		},
	}}
	mu.Unlock()

	waitUntil(t, 2*time.Second, func() bool {
		st, _ := r.d.svc.RelayStatus(ctx, cid, 10)
		return len(st.RecentRuns) == 1 && st.RecentRuns[0].State == controller.RelayStateDraining
	}, "proactive draining run")

	// A hands off cleanly via Advance; daemon marks the drain completed_graceful.
	if _, err := r.d.svc.Advance(ctx, cid, a, srcID, "진행 정리 완료", false); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		st, _ := r.d.svc.RelayStatus(ctx, cid, 10)
		return len(st.RecentRuns) == 1 && st.RecentRuns[0].State == controller.RelayStateCompletedGraceful
	}, "graceful drain completion")
}

func TestRelayProactiveTimeoutEscalatesToEmergency(t *testing.T) {
	clock := &relayTestClock{now: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}
	var mu sync.Mutex
	var statuses []UsageStatus
	r, cid, a, b := setupRelayDaemon(t, clock, func(context.Context) []UsageStatus {
		mu.Lock()
		defer mu.Unlock()
		return statuses
	})
	ctx := context.Background()
	if _, err := r.d.svc.ConfigureRelay(ctx, cid, controller.RelayConfigPatch{
		AutoRelay:       boolPtrD(true),
		ThresholdPct:    intPtrD(5),
		DrainTimeoutSec: intPtrD(15),
		Order:           strsPtrD("B"),
	}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)

	srcID, err := r.d.svc.Register(ctx, cid, controller.InstructionRequest{
		Origin:    controller.OriginUserDirect,
		Target:    a,
		Condition: controller.Immediate,
		Body:      "로그인 화면 개선",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, srcID)
		return in.State == "accepted"
	}, "initial dispatch")

	reset := clock.Now().Add(2 * time.Hour)
	mu.Lock()
	statuses = []UsageStatus{{
		Provider: "fake",
		State:    providers.UsageOK,
		Accounts: []UsageAccount{
			{Sessions: []UsageSession{{SessionID: a.SessionID, Alias: "A"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 3, ResetsAt: &reset, ReadAt: clock.Now()}}, ReadAt: clock.Now()},
			{Sessions: []UsageSession{{SessionID: b.SessionID, Alias: "B"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 75, ResetsAt: &reset, ReadAt: clock.Now()}}, ReadAt: clock.Now()},
		},
	}}
	mu.Unlock()

	waitUntil(t, 2*time.Second, func() bool {
		st, _ := r.d.svc.RelayStatus(ctx, cid, 10)
		return len(st.RecentRuns) == 1 && st.RecentRuns[0].State == controller.RelayStateDraining
	}, "proactive drain started")

	// Advance clock past drain timeout (15s) without A handing off -> escalates to emergency relay on B.
	clock.Advance(20 * time.Second)
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, srcID)
		return in.Handoff != nil && in.Handoff.SupersededBy != ""
	}, "emergency relay escalation on drain timeout")

	srcIn, _ := r.d.svc.InstructionByID(ctx, cid, srcID)
	relayedIn, err := r.d.svc.InstructionByID(ctx, cid, srcIn.Handoff.SupersededBy)
	if err != nil || relayedIn.Target.SessionID != b.SessionID || !strings.Contains(relayedIn.Body, "로그인 화면 개선") {
		t.Fatalf("unexpected relayed instruction: %+v err=%v", relayedIn, err)
	}
}

func TestRelayReactiveOnLimitSignature(t *testing.T) {
	clock := &relayTestClock{now: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}
	var mu sync.Mutex
	var statuses []UsageStatus
	r, cid, a, b := setupRelayDaemon(t, clock, func(context.Context) []UsageStatus {
		mu.Lock()
		defer mu.Unlock()
		return statuses
	})
	ctx := context.Background()
	// Publish B's quota before enabling relay. A tick that sampled an empty
	// snapshot can otherwise see the later limit signal and halt for no candidate.
	reset := clock.Now().Add(2 * time.Hour)
	mu.Lock()
	statuses = []UsageStatus{{
		Provider: "fake",
		State:    providers.UsageOK,
		Accounts: []UsageAccount{
			{Sessions: []UsageSession{{SessionID: b.SessionID, Alias: "B"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 90, ResetsAt: &reset, ReadAt: clock.Now()}}, ReadAt: clock.Now()},
		},
	}}
	mu.Unlock()

	if _, err := r.d.svc.ConfigureRelay(ctx, cid, controller.RelayConfigPatch{
		AutoRelay: boolPtrD(true),
		Order:     strsPtrD("B"),
	}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)

	srcID, err := r.d.svc.Register(ctx, cid, controller.InstructionRequest{
		Origin:    controller.OriginUserDirect,
		Target:    a,
		Condition: controller.Immediate,
		Body:      "캐시 레이어 리팩터링",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, srcID)
		return in.State == "accepted"
	}, "initial dispatch")

	// Sudden limit-exceeded error observed even though A's quota was not polled yet.
	r.d.RecordLimitSignalForTest(a, "Error: You've hit your limit for Claude 5h window")

	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, srcID)
		return in.Handoff != nil && in.Handoff.SupersededBy != ""
	}, "reactive emergency relay on limit signature")

	srcIn, _ := r.d.svc.InstructionByID(ctx, cid, srcID)
	relayedIn, _ := r.d.svc.InstructionByID(ctx, cid, srcIn.Handoff.SupersededBy)
	if relayedIn.Target.SessionID != b.SessionID || !strings.Contains(relayedIn.Body, "hit_your_limit") {
		t.Fatalf("unexpected reactive relay instruction: %+v", relayedIn)
	}
}

func TestRelayIgnoresUnclearAndStaleUsage(t *testing.T) {
	clock := &relayTestClock{now: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}
	staleAt := clock.Now().Add(-35 * time.Minute)
	reset := clock.Now().Add(2 * time.Hour)
	var mu sync.Mutex
	var statuses []UsageStatus
	r, cid, a, b := setupRelayDaemon(t, clock, func(context.Context) []UsageStatus {
		mu.Lock()
		defer mu.Unlock()
		return statuses
	})
	ctx := context.Background()
	if _, err := r.d.svc.ConfigureRelay(ctx, cid, controller.RelayConfigPatch{
		AutoRelay:    boolPtrD(true),
		ThresholdPct: intPtrD(5),
		Order:        strsPtrD("B"),
	}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)

	srcID, err := r.d.svc.Register(ctx, cid, controller.InstructionRequest{
		Origin:    controller.OriginUserDirect,
		Target:    a,
		Condition: controller.Immediate,
		Body:      "안전성 확인 작업",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, srcID)
		return in.State == "accepted"
	}, "initial dispatch")

	// Stale (35m old) 2% reading on A and unclear session must NOT trigger proactive relay (DC-69 #5).
	mu.Lock()
	statuses = []UsageStatus{{
		Provider: "fake",
		State:    providers.UsageOK,
		Accounts: []UsageAccount{
			{Sessions: []UsageSession{{SessionID: a.SessionID, Alias: "A"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 2, ResetsAt: &reset, ReadAt: staleAt}}, ReadAt: staleAt},
			{Sessions: []UsageSession{{SessionID: b.SessionID, Alias: "B"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 80, ResetsAt: &reset, ReadAt: clock.Now()}}, ReadAt: clock.Now()},
		},
	}}
	mu.Unlock()

	time.Sleep(150 * time.Millisecond)
	st, err := r.d.svc.RelayStatus(ctx, cid, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.RecentRuns) != 0 {
		t.Fatalf("expected no relay on stale usage, got %+v", st.RecentRuns)
	}
}

func TestRelayRPCStatusConfigReset(t *testing.T) {
	clock := &relayTestClock{now: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}
	r, cid, _, _ := setupRelayDaemon(t, clock, nil)
	c, _ := dial(t, r.d.Home)

	var cfg controller.RelayConfig
	if err := call(t, c, "relay.config", map[string]any{
		"controller_id": cid,
		"auto_relay":    true,
		"threshold_pct": 8,
		"order":         []string{"B", "A"},
		"auto_promote":  true,
	}, &cfg); err != nil {
		t.Fatalf("relay.config: %v", err)
	}
	if !cfg.AutoRelay || cfg.ThresholdPct != 8 || !cfg.AutoPromote || len(cfg.Order) != 2 {
		t.Fatalf("unexpected relay.config response: %+v", cfg)
	}

	if err := r.d.svc.HaltRelay(context.Background(), cid, "", "no_candidate", "후보 없음"); err != nil {
		t.Fatal(err)
	}
	var st controller.RelayStatus
	if err := call(t, c, "relay.status", map[string]any{"controller_id": cid, "limit": 5}, &st); err != nil {
		t.Fatalf("relay.status: %v", err)
	}
	if st.Config.HaltedReason != "후보 없음" {
		t.Fatalf("expected halted reason, got %+v", st)
	}

	var resetRes map[string]any
	if err := call(t, c, "relay.reset", map[string]any{"controller_id": cid}, &resetRes); err != nil {
		t.Fatalf("relay.reset: %v", err)
	}
	if err := call(t, c, "relay.status", map[string]any{"controller_id": cid, "limit": 5}, &st); err != nil {
		t.Fatal(err)
	}
	if st.Config.HaltedReason != "" {
		t.Fatalf("expected halted reason cleared after reset: %+v", st)
	}
}

func TestRelayNotificationsExcludeReplyBody(t *testing.T) {
	clock := &relayTestClock{now: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}
	r, cid, _, _ := setupRelayDaemon(t, clock, nil)
	ctx := context.Background()
	cases := []struct {
		ev       controller.Event
		wantKind string
		wantSub  string
	}{
		{
			ev:       controller.Event{ControllerID: cid, Kind: "relay.draining", Body: []byte(`{"source_alias":"A","target_alias":"B","detail":"5h 4%"}`)},
			wantKind: "report", wantSub: "A 한도 임계값 도달",
		},
		{
			ev:       controller.Event{ControllerID: cid, Kind: "relay.completed", Body: []byte(`{"source_alias":"A","target_alias":"B","hop_number":1}`)},
			wantKind: "report", wantSub: "A → B 토큰 한도 자동 릴레이 완료",
		},
		{
			ev:       controller.Event{ControllerID: cid, Kind: "relay.halted", Body: []byte(`{"halt_reason":"max_hops","detail":"최대 릴레이 횟수 도달"}`)},
			wantKind: "error", wantSub: "자동 릴레이 정지",
		},
		{
			ev:       controller.Event{ControllerID: cid, Kind: "handoff.auto_promoted", Body: []byte(`{"from_alias":"A","to_alias":"B","secret_reply":"SECRET_BODY"}`)},
			wantKind: "report", wantSub: "A → B 인계 자동 승격 완료",
		},
	}
	for _, tc := range cases {
		n, ok := r.d.notice(ctx, tc.ev)
		if !ok || n.Kind != tc.wantKind || !strings.Contains(n.Text, tc.wantSub) {
			t.Fatalf("%s: got ok=%v notice=%+v", tc.ev.Kind, ok, n)
		}
		if strings.Contains(n.Text, "SECRET_BODY") {
			t.Fatalf("notification leaked reply body: %+v", n)
		}
	}
}

func TestRelayAutoLaunchFallbackWhenNoIdlePeer(t *testing.T) {
	clock := &relayTestClock{now: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}
	prov := fake.New()
	var launchedMu sync.Mutex
	var launchedParams launchParams
	var r *running
	r = start(t, shortHome(t), prov, func(d *Daemon) {
		d.SkipTmuxCheck = true
		d.Interval = 15 * time.Millisecond
		d.Now = clock.Now
		d.RelayLauncher = func(ctx context.Context, p launchParams) (AttachResult, error) {
			launchedMu.Lock()
			launchedParams = p
			launchedMu.Unlock()
			ref, err := d.svc.Invite(ctx, p.ControllerID, p.Alias, "fake", controller.Binding{PaneID: "%9", NativeConversationID: "conv-launched"})
			if err != nil {
				return AttachResult{}, err
			}
			_, _ = d.svc.RecordObservation(ctx, p.ControllerID, controller.Observation{Ref: ref, SourceEventID: "launched-idle", Activity: controller.ActivityIdle})
			return AttachResult{SessionRef: ref, Provider: p.Provider}, nil
		}
	})
	ctx := context.Background()
	tw, err := r.d.svc.CreateController(ctx, controller.Controller{Name: "launch-tower"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.d.svc.Invite(ctx, tw.ID, "A", "fake", controller.Binding{PaneID: "%1", NativeConversationID: "conv-a"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.d.svc.SetProjectRoot(ctx, a.SessionID, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	_, _ = r.d.svc.RecordObservation(ctx, tw.ID, controller.Observation{Ref: a, SourceEventID: "a-idle", Activity: controller.ActivityIdle})

	// Configure auto_relay + auto_launch with no peer sessions present.
	if _, err := r.d.svc.ConfigureRelay(ctx, tw.ID, controller.RelayConfigPatch{
		AutoRelay:       boolPtrD(true),
		AutoLaunch:      boolPtrD(true),
		LaunchProviders: strsPtrD("codex", "claude"),
	}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)

	srcID, err := r.d.svc.Register(ctx, tw.ID, controller.InstructionRequest{
		Origin:    controller.OriginUserDirect,
		Target:    a,
		Condition: controller.Immediate,
		Body:      "자동 기동 릴레이 테스트",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, tw.ID, srcID)
		return in.State == "accepted"
	}, "initial dispatch on A")

	r.d.RecordLimitSignalForTest(a, "quota exhausted")

	waitUntil(t, 3*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, tw.ID, srcID)
		return in.Handoff != nil && in.Handoff.SupersededBy != ""
	}, "auto-launched session receives emergency relay")

	launchedMu.Lock()
	lp := launchedParams
	launchedMu.Unlock()
	if lp.Provider != "codex" || !strings.HasPrefix(lp.Alias, "relay-codex-") {
		t.Fatalf("unexpected launch params: %+v", lp)
	}
}

func TestRelayAutoLaunchFailureCountsTowardCircuitBreaker(t *testing.T) {
	clock := &relayTestClock{now: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}
	prov := fake.New()
	r := start(t, shortHome(t), prov, func(d *Daemon) {
		d.SkipTmuxCheck = true
		d.Interval = 15 * time.Millisecond
		d.Now = clock.Now
		d.RelayLauncher = func(context.Context, launchParams) (AttachResult, error) {
			return AttachResult{}, os.ErrNotExist
		}
	})
	ctx := context.Background()
	tw, err := r.d.svc.CreateController(ctx, controller.Controller{Name: "launch-fail-tower"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.d.svc.Invite(ctx, tw.ID, "A", "fake", controller.Binding{PaneID: "%1", NativeConversationID: "conv-a"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.d.svc.SetProjectRoot(ctx, a.SessionID, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	_, _ = r.d.svc.RecordObservation(ctx, tw.ID, controller.Observation{Ref: a, SourceEventID: "a-idle", Activity: controller.ActivityIdle})
	if _, err := r.d.svc.ConfigureRelay(ctx, tw.ID, controller.RelayConfigPatch{
		AutoRelay:       boolPtrD(true),
		AutoLaunch:      boolPtrD(true),
		LaunchProviders: strsPtrD("codex"),
	}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)

	srcID, _ := r.d.svc.Register(ctx, tw.ID, controller.InstructionRequest{
		Origin:    controller.OriginUserDirect,
		Target:    a,
		Condition: controller.Immediate,
		Body:      "기동 실패 시 정지 확인",
	})
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, tw.ID, srcID)
		return in.State == "accepted"
	}, "initial dispatch")

	r.d.RecordLimitSignalForTest(a, "usage_limit_reached")

	waitUntil(t, 3*time.Second, func() bool {
		st, _ := r.d.svc.RelayStatus(ctx, tw.ID, 10)
		if st.Config.HaltedReason == "" {
			return false
		}
		for _, run := range st.RecentRuns {
			if run.State == controller.RelayStateFailed {
				return true
			}
		}
		return false
	}, "launch failure recorded and tower halted")
}

func TestRelayAutoLaunchAsyncFallbackToSecondProviderAndRejectsEmptyProjectRoot(t *testing.T) {
	// Part 1: empty ProjectRoot refuses auto_launch without invoking launcher (H3).
	t.Run("rejects_empty_project_root", func(t *testing.T) {
		clock := &relayTestClock{now: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}
		called := false
		r := start(t, shortHome(t), fake.New(), func(d *Daemon) {
			d.SkipTmuxCheck = true
			d.Interval = 15 * time.Millisecond
			d.Now = clock.Now
			d.RelayLauncher = func(context.Context, launchParams) (AttachResult, error) {
				called = true
				return AttachResult{}, nil
			}
		})
		ctx := context.Background()
		tw, _ := r.d.svc.CreateController(ctx, controller.Controller{Name: "empty-root-tower"})
		a, _ := r.d.svc.Invite(ctx, tw.ID, "A", "fake", controller.Binding{PaneID: "%1", NativeConversationID: "conv-a"})
		_, _ = r.d.svc.RecordObservation(ctx, tw.ID, controller.Observation{Ref: a, SourceEventID: "a-idle", Activity: controller.ActivityIdle})
		_, _ = r.d.svc.ConfigureRelay(ctx, tw.ID, controller.RelayConfigPatch{
			AutoRelay:       boolPtrD(true),
			AutoLaunch:      boolPtrD(true),
			LaunchProviders: strsPtrD("codex"),
		})
		clock.Advance(time.Second)
		srcID, _ := r.d.svc.Register(ctx, tw.ID, controller.InstructionRequest{
			Origin: controller.OriginUserDirect, Target: a, Condition: controller.Immediate, Body: "빈 경로 거부",
		})
		waitUntil(t, 2*time.Second, func() bool {
			in, _ := r.d.svc.InstructionByID(ctx, tw.ID, srcID)
			return in.State == "accepted"
		}, "initial dispatch")
		r.d.RecordLimitSignalForTest(a, "quota exhausted")
		waitUntil(t, 2*time.Second, func() bool {
			st, _ := r.d.svc.RelayStatus(ctx, tw.ID, 10)
			return st.Config.HaltedReason != ""
		}, "halt on empty project_root")
		if called {
			t.Fatal("RelayLauncher must not be called when source ProjectRoot is empty")
		}
	})

	// Part 2: first provider fails asynchronously -> falls back to second provider and relays cleanly (H3).
	t.Run("falls_back_to_second_provider", func(t *testing.T) {
		clock := &relayTestClock{now: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}
		var mu sync.Mutex
		var attempts []string
		r := start(t, shortHome(t), fake.New(), func(d *Daemon) {
			d.SkipTmuxCheck = true
			d.Interval = 15 * time.Millisecond
			d.Now = clock.Now
			d.RelayLauncher = func(ctx context.Context, p launchParams) (AttachResult, error) {
				mu.Lock()
				attempts = append(attempts, p.Provider)
				mu.Unlock()
				time.Sleep(25 * time.Millisecond)
				if p.Provider == "codex" {
					return AttachResult{}, os.ErrNotExist
				}
				ref, err := d.svc.Invite(ctx, p.ControllerID, p.Alias, "fake", controller.Binding{PaneID: "%9", NativeConversationID: "conv-claude-launched"})
				if err != nil {
					return AttachResult{}, err
				}
				_, _ = d.svc.RecordObservation(ctx, p.ControllerID, controller.Observation{Ref: ref, SourceEventID: "launched-idle", Activity: controller.ActivityIdle})
				return AttachResult{SessionRef: ref, Provider: p.Provider}, nil
			}
		})
		ctx := context.Background()
		tw, _ := r.d.svc.CreateController(ctx, controller.Controller{Name: "multi-launch-tower"})
		a, _ := r.d.svc.Invite(ctx, tw.ID, "A", "fake", controller.Binding{PaneID: "%1", NativeConversationID: "conv-a"})
		_ = r.d.svc.SetProjectRoot(ctx, a.SessionID, t.TempDir())
		_, _ = r.d.svc.RecordObservation(ctx, tw.ID, controller.Observation{Ref: a, SourceEventID: "a-idle", Activity: controller.ActivityIdle})
		_, _ = r.d.svc.ConfigureRelay(ctx, tw.ID, controller.RelayConfigPatch{
			AutoRelay:       boolPtrD(true),
			AutoLaunch:      boolPtrD(true),
			LaunchProviders: strsPtrD("codex", "claude"),
		})
		clock.Advance(time.Second)
		srcID, _ := r.d.svc.Register(ctx, tw.ID, controller.InstructionRequest{
			Origin: controller.OriginUserDirect, Target: a, Condition: controller.Immediate, Body: "다중 서비스 폴백",
		})
		waitUntil(t, 2*time.Second, func() bool {
			in, _ := r.d.svc.InstructionByID(ctx, tw.ID, srcID)
			return in.State == "accepted"
		}, "initial dispatch")
		r.d.RecordLimitSignalForTest(a, "quota exhausted")
		waitUntil(t, 3*time.Second, func() bool {
			in, _ := r.d.svc.InstructionByID(ctx, tw.ID, srcID)
			return in.Handoff != nil && in.Handoff.SupersededBy != ""
		}, "fallback provider claude completes relay")
		mu.Lock()
		got := append([]string(nil), attempts...)
		mu.Unlock()
		if strings.Join(got, ",") != "codex,claude" {
			t.Fatalf("expected attempts [codex, claude], got %v", got)
		}
	})
}

func TestRelayLimitBannerIgnoresProseAndMatchesShortBanner(t *testing.T) {
	// Normal prose discussing rate limits or quota errors must NOT trigger DetectLimitBanner (C3).
	prose := "I refactored the HTTP client in internal/api/client.go so it retries when the server responds with rate limit exceeded, usage_limit_reached, or quota exhausted. All unit tests pass now."
	if sig, ok := DetectLimitBanner(prose); ok || sig != "" {
		t.Fatalf("prose reply falsely triggered DetectLimitBanner: %q (ok=%v)", sig, ok)
	}
	multiLine := "Summary of changes:\n- Added handling for rate limit exceeded\n- Updated docs\n- Added tests\n- Verified build\n- Cleaned up logs"
	if sig, ok := DetectLimitBanner(multiLine); ok || sig != "" {
		t.Fatalf("multi-line reply falsely triggered DetectLimitBanner: %q (ok=%v)", sig, ok)
	}

	// Short anchored CLI limit banners MUST match DetectLimitBanner (C3).
	if sig, ok := DetectLimitBanner("You've hit your limit · resets 5pm (UTC)"); !ok || sig != "hit_your_limit" {
		t.Fatalf("short banner got %q (ok=%v), want hit_your_limit", sig, ok)
	}
	// Explicit error strings match DetectLimitSignature.
	if sig, ok := DetectLimitSignature("Error: usage_limit_reached for workspace"); !ok || sig != "usage_limit_reached" {
		t.Fatalf("explicit error got %q (ok=%v), want usage_limit_reached", sig, ok)
	}
}

func TestRelayIgnoresUsageFailedAndBusyPeerDuringProactiveDrain(t *testing.T) {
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
	_, _ = r.d.svc.ConfigureRelay(ctx, cid, controller.RelayConfigPatch{
		AutoRelay:    boolPtrD(true),
		ThresholdPct: intPtrD(5),
		Order:        strsPtrD("B"),
	})
	clock.Advance(time.Second)

	srcID, _ := r.d.svc.Register(ctx, cid, controller.InstructionRequest{
		Origin: controller.OriginUserDirect, Target: a, Condition: controller.Immediate, Body: "한도 실패·바쁜 후보 안전성",
	})
	waitUntil(t, 2*time.Second, func() bool {
		in, _ := r.d.svc.InstructionByID(ctx, cid, srcID)
		return in.State == "accepted"
	}, "initial dispatch")

	// 1. UsageFailed with 0% and zero ReadAt must both be treated as unknown (H5).
	mu.Lock()
	statuses = []UsageStatus{{
		Provider: "fake",
		State:    providers.UsageFailed,
		Accounts: []UsageAccount{
			{Sessions: []UsageSession{{SessionID: a.SessionID, Alias: "A"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 0, ResetsAt: &reset, ReadAt: clock.Now()}}, ReadAt: clock.Now()},
			{Sessions: []UsageSession{{SessionID: b.SessionID, Alias: "B"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 90, ResetsAt: &reset, ReadAt: clock.Now()}}, ReadAt: clock.Now()},
		},
	}}
	mu.Unlock()
	time.Sleep(100 * time.Millisecond)
	if st, _ := r.d.svc.RelayStatus(ctx, cid, 10); len(st.RecentRuns) != 0 || st.Config.HaltedReason != "" {
		t.Fatalf("UsageFailed must not trigger relay: %+v", st)
	}

	mu.Lock()
	statuses = []UsageStatus{{
		Provider: "fake",
		State:    providers.UsageOK,
		Accounts: []UsageAccount{
			{Sessions: []UsageSession{{SessionID: a.SessionID, Alias: "A"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 0, ResetsAt: &reset}}}, // zero ReadAt
		},
	}}
	mu.Unlock()
	time.Sleep(100 * time.Millisecond)
	if st, _ := r.d.svc.RelayStatus(ctx, cid, 10); len(st.RecentRuns) != 0 || st.Config.HaltedReason != "" {
		t.Fatalf("zero ReadAt must not trigger relay: %+v", st)
	}

	// 2. Proactive drain at 4% while only peer B is busy (ActivityWorking) must wait, NOT prematurely halt (H5).
	_, _ = r.d.svc.RecordObservation(ctx, cid, controller.Observation{Ref: b, SourceEventID: "b-busy", Activity: controller.ActivityWorking})
	mu.Lock()
	statuses = []UsageStatus{{
		Provider: "fake",
		State:    providers.UsageOK,
		Accounts: []UsageAccount{
			{Sessions: []UsageSession{{SessionID: a.SessionID, Alias: "A"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 4, ResetsAt: &reset, ReadAt: clock.Now()}}, ReadAt: clock.Now()},
			{Sessions: []UsageSession{{SessionID: b.SessionID, Alias: "B"}}, Windows: []providers.LimitWindow{{Window: "5h", Remaining: 90, ResetsAt: &reset, ReadAt: clock.Now()}}, ReadAt: clock.Now()},
		},
	}}
	mu.Unlock()
	time.Sleep(120 * time.Millisecond)
	if st, _ := r.d.svc.RelayStatus(ctx, cid, 10); st.Config.HaltedReason != "" {
		t.Fatalf("proactive drain with temporarily busy peer must not halt tower: %+v", st.Config.HaltedReason)
	}
}

func TestRelayGracefulDrainOnNonHandoffAutonomousHandoff(t *testing.T) {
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
	_, _ = r.d.svc.ConfigureRelay(ctx, cid, controller.RelayConfigPatch{
		AutoRelay:       boolPtrD(true),
		ThresholdPct:    intPtrD(5),
		DrainTimeoutSec: intPtrD(45),
		Order:           strsPtrD("B"),
	})
	clock.Advance(time.Second)

	// Non-handoff user_direct instruction on A.
	srcID, err := r.d.svc.Register(ctx, cid, controller.InstructionRequest{
		Origin: controller.OriginUserDirect, Target: a, Condition: controller.Immediate, Body: "일반 지시 선제 인계",
	})
	if err != nil {
		t.Fatal(err)
	}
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
		},
	}}
	mu.Unlock()

	waitUntil(t, 2*time.Second, func() bool {
		st, _ := r.d.svc.RelayStatus(ctx, cid, 10)
		return len(st.RecentRuns) == 1 && st.RecentRuns[0].State == controller.RelayStateDraining
	}, "drain started on non-handoff instruction")

	// A responds to the drain prompt via autonomous `wmux handoff B "..."` -> closes as completed_graceful (C1).
	clock.Advance(time.Second)
	if _, err := r.d.svc.Handoff(ctx, cid, a, "B", "현재 상태 정리해 넘깁니다"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		st, _ := r.d.svc.RelayStatus(ctx, cid, 10)
		return len(st.RecentRuns) == 1 && st.RecentRuns[0].State == controller.RelayStateCompletedGraceful
	}, "graceful drain completion via autonomous handoff")
}

func TestBuildRelayPackPreservesFooterWhenAllSectionsMaxed(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-b", "feat/max-budget-test")
	for i := 0; i < 40; i++ {
		name := filepath.Join(dir, "long_untracked_file_name_for_budget_pressure_"+strings.Repeat("x", 20)+string(rune('a'+(i%26)))+string(rune('0'+(i/26)))+".txt")
		_ = os.WriteFile(name, []byte("hello"), 0o644)
	}
	pack := BuildRelayPack(context.Background(), RelayPackInput{
		SourceAlias:         "claude-long-alias",
		SourceProvider:      "claude",
		TriggerDetail:       "5h 0% (resets 2026-12-26T12:00:00Z)",
		SourceInstructionID: "ins_maxbudget_001",
		OriginalBody:        strings.Repeat("원래 지시 내용이 매우 길어 예산을 가득 채웁니다. ", 600),
		ProjectRoot:         dir,
		LatestReply:         strings.Repeat("직전 세션 로그가 매우 길어 예산을 가득 채웁니다.\n", 600) + "TAIL_MARKER_OK",
		HopNumber:           3,
		MaxHops:             5,
		NextHandoffTarget:   "reviewer-final",
		NextHandoffBody:     "최종 배포 검증",
	})
	if len(pack) > controller.MaxPlanBody {
		t.Fatalf("pack exceeded MaxPlanBody: %d > %d", len(pack), controller.MaxPlanBody)
	}
	if !utf8.ValidString(pack) {
		t.Fatal("pack is not valid UTF-8")
	}
	for _, want := range []string{"## 이어받기 안내", "reviewer-final", "최종 배포 검증", "TAIL_MARKER_OK"} {
		if !strings.Contains(pack, want) {
			t.Fatalf("footer/tail clipped when all sections maxed, missing %q (len=%d)", want, len(pack))
		}
	}
}

func TestRelayDefaultTowerNotificationUsesMemberSocketFallback(t *testing.T) {
	clock := &relayTestClock{now: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}
	r := start(t, shortHome(t), fake.New(), func(d *Daemon) {
		d.SkipTmuxCheck = true
		d.Interval = 50 * time.Millisecond
		d.Now = clock.Now
	})
	ctx := context.Background()
	tw, err := r.d.svc.CreateController(ctx, controller.Controller{Name: "default-tower"}) // empty TmuxServer
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.d.svc.Invite(ctx, tw.ID, "A", "fake", controller.Binding{
		TmuxServer:           "/tmp/tmux-test.sock|999",
		PaneID:               "%1",
		NativeConversationID: "conv-a",
	})
	if err != nil {
		t.Fatal(err)
	}
	if sock := r.d.towerMemberSocket(ctx, tw.ID); sock != "/tmp/tmux-test.sock" {
		t.Fatalf("towerMemberSocket = %q, want /tmp/tmux-test.sock", sock)
	}
	ev := controller.Event{
		ControllerID: tw.ID,
		Kind:         "relay.completed",
		Body:         []byte(`{"source_session_id":"` + a.SessionID + `","source_alias":"A","target_alias":"B","graceful":true}`),
	}
	n, ok := r.d.notice(ctx, ev)
	if !ok || n.session != a.SessionID || !strings.Contains(n.Text, "A → B") {
		t.Fatalf("unexpected graceful relay.completed notice: ok=%v notice=%+v", ok, n)
	}
}


