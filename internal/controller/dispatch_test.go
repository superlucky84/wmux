package controller

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/fake"
	"github.com/superlucky84/wmux/internal/store"
)

type dispatchFixture struct {
	*fixture
	provider *fake.Provider
	sender   *Dispatcher
	auth     string
	ref      SessionRef
	events   int
}

func newDispatchFixture(t *testing.T) *dispatchFixture {
	f := &dispatchFixture{fixture: newFixture(t), provider: fake.New()}
	f.sender = f.svc.NewDispatcher(map[string]Adapter{"fake": f.provider})
	f.sender.Timeout = 200 * time.Millisecond
	f.auth = f.tower("auth")
	f.ref = f.invite(f.auth, "A")
	return f
}

func (f *dispatchFixture) idle() {
	f.t.Helper()
	f.events++
	f.observe(f.auth, f.ref, "idle-"+string(rune('a'+f.events)), ActivityIdle, "", false)
}

func (f *dispatchFixture) direct(body string) string {
	return f.register(f.auth, InstructionRequest{Origin: OriginUserDirect, Target: f.ref, Condition: Immediate, Body: body})
}

func (f *dispatchFixture) run() DispatchReport {
	f.t.Helper()
	report, err := f.sender.RunOnce(f.ctx)
	if err != nil {
		f.t.Fatalf("dispatch: %v", err)
	}
	return report
}

func (f *dispatchFixture) state(id string) string {
	return f.instruction(f.auth, id).State
}

func TestReadyInstructionIsHandedOnceWithAReceipt(t *testing.T) {
	f := newDispatchFixture(t)
	id := f.direct("테스트 실행해")
	f.idle()
	report := f.run()
	if len(report.Attempts) != 1 || report.Attempts[0].State != "accepted" || report.Attempts[0].ReceiptID == "" {
		t.Fatalf("report %+v", report)
	}
	calls := f.provider.Calls()
	if len(calls) != 1 || calls[0].Payload != "테스트 실행해" || calls[0].PayloadSHA256 != digest([]byte("테스트 실행해")) ||
		calls[0].Target != (providers.Target{SessionID: f.ref.SessionID, Epoch: 1, NativeID: "native-1"}) {
		t.Fatalf("calls %+v", calls)
	}
	if f.state(id) != "accepted" {
		t.Fatalf("state %s", f.state(id))
	}
	f.run()
	if len(f.provider.Calls()) != 1 {
		t.Fatal("accepted instruction submitted again")
	}
}

func TestPendingPairingExplainsTheWaitAndReleasesTheRegisteredInstruction(t *testing.T) {
	f := newFixture(t)
	tower := f.tower("test")
	ref, err := f.svc.Invite(f.ctx, tower, "C", "codex", Binding{TmuxServer: "srv", PaneID: "%3", PanePID: 300, PaneStarted: "s3"})
	if err != nil {
		t.Fatal(err)
	}
	code, err := f.svc.IssuePairing(f.ctx, tower, ref)
	if err != nil {
		t.Fatal(err)
	}
	id := f.register(tower, InstructionRequest{Origin: OriginUserDirect, Target: ref, Condition: Immediate, Body: "test"})
	provider := fake.New()
	dispatcher := f.svc.NewDispatcher(map[string]Adapter{"codex": provider})
	checkWaiting := func() {
		t.Helper()
		towers, err := f.svc.Towers(f.ctx)
		if err != nil || !towers[0].Sessions[0].PairingPending {
			t.Fatalf("pairing status %+v: %v", towers, err)
		}
		report, err := dispatcher.RunOnce(f.ctx)
		if err != nil || report.Waiting[id] != PairingWaitReason || len(report.Attempts) != 0 || len(provider.Calls()) != 0 {
			t.Fatalf("pending pairing: %+v, %v", report, err)
		}
	}
	checkWaiting()
	claim, err := f.svc.ClaimPairing(f.ctx, code, "thread-1")
	if err != nil {
		t.Fatal(err)
	}
	checkWaiting()
	if err := f.svc.SettlePairing(f.ctx, claim, true, "test"); err != nil {
		t.Fatal(err)
	}
	f.observe(tower, ref, "first-idle", ActivityIdle, "", false)
	report, err := dispatcher.RunOnce(f.ctx)
	if err != nil || len(report.Attempts) != 1 || report.Attempts[0].InstructionID != id || report.Attempts[0].State != "accepted" {
		t.Fatalf("after pairing and observation: %+v, %v", report, err)
	}
	towers, err := f.svc.Towers(f.ctx)
	if err != nil || towers[0].Sessions[0].PairingPending {
		t.Fatalf("pairing status after binding %+v: %v", towers, err)
	}
}

func TestNothingIsSentWithoutAFreshIdleOrWhileTheUserIsTyping(t *testing.T) {
	f := newDispatchFixture(t)
	id := f.direct("지시")
	f.run()
	f.observe(f.auth, f.ref, "busy", ActivityWorking, "", false)
	f.run()
	f.observe(f.auth, f.ref, "question", ActivityWaitingInput, "", false)
	f.run()
	f.idle()
	f.provider.SetReady(f.ref.SessionID, false, "draft in the CLI input box")
	if report := f.run(); report.Waiting[id] == "" {
		t.Fatalf("not reported as waiting: %+v", report)
	}
	if len(f.provider.Calls()) != 0 || f.state(id) != "registered" || f.count("SELECT count(*) FROM dispatch_attempts") != 0 {
		t.Fatal("sent while the target was not ready")
	}
	f.provider.SetReady(f.ref.SessionID, true, "")
	f.run()
	if f.state(id) != "accepted" {
		t.Fatalf("state %s", f.state(id))
	}
}

func TestNextInstructionWaitsForANewIdleAfterTheLastDelivery(t *testing.T) {
	f := newDispatchFixture(t)
	first, second := f.direct("첫째"), f.direct("둘째")
	f.idle()
	f.run()
	f.run()
	if f.state(first) != "accepted" || f.state(second) != "registered" {
		t.Fatal("second instruction sent on the idle seen before the first delivery")
	}
	f.observe(f.auth, f.ref, "working", ActivityWorking, "", false)
	f.idle()
	f.run()
	calls := f.provider.Calls()
	if f.state(second) != "accepted" || len(calls) != 2 || calls[0].Payload != "첫째" || calls[1].Payload != "둘째" {
		t.Fatalf("order %+v", calls)
	}
}

func TestPausedTowerAndEndedMembershipSendNothing(t *testing.T) {
	f := newDispatchFixture(t)
	id := f.direct("지시")
	f.idle()
	f.svc.SetAutomationPaused(f.ctx, f.auth, true, "user")
	f.run()
	if len(f.provider.Calls()) != 0 {
		t.Fatal("sent while paused")
	}
	f.svc.Exclude(f.ctx, f.auth, f.ref, "user")
	fresh, _ := f.svc.Rejoin(f.ctx, f.auth, f.ref.SessionID, Binding{})
	f.svc.SetAutomationPaused(f.ctx, f.auth, false, "")
	f.ref = fresh
	f.idle()
	f.run()
	if len(f.provider.Calls()) != 0 || f.state(id) != "waiting_target" {
		t.Fatalf("instruction of the old membership sent: %s", f.state(id))
	}
}

func TestRefusedInstructionIsRetriedOnlyOnRequest(t *testing.T) {
	f := newDispatchFixture(t)
	f.provider.Script(fake.Refuse)
	id := f.direct("지시")
	f.idle()
	f.run()
	f.idle()
	f.run()
	if f.state(id) != "not_sent" || len(f.provider.Calls()) != 1 {
		t.Fatalf("state %s calls %d", f.state(id), len(f.provider.Calls()))
	}
	if err := f.svc.Retry(f.ctx, f.auth, id, 1); err != nil {
		t.Fatal(err)
	}
	f.run()
	if f.state(id) != "accepted" || len(f.provider.Calls()) != 2 || f.count("SELECT count(*) FROM dispatch_attempts WHERE instruction_id = ?", id) != 2 {
		t.Fatal("retry did not make one new attempt")
	}
}

func TestUnknownOutcomesAreNeverResent(t *testing.T) {
	for _, step := range []fake.Step{fake.Unknown, fake.Fail, fake.TakeThenFail, fake.Hang, fake.AcceptWithoutReceipt} {
		t.Run(string(step), func(t *testing.T) {
			f := newDispatchFixture(t)
			other := f.invite(f.auth, "B")
			f.provider.Script(step)
			id, next := f.direct("첫째"), f.direct("둘째")
			blocked := f.register(f.auth, InstructionRequest{Origin: OriginUserDirect, Target: other, Condition: Immediate, Body: "B에게"})
			f.idle()
			f.observe(f.auth, other, "b-idle", ActivityIdle, "", false)
			f.run()
			for i := 0; i < 3; i++ {
				f.idle()
				f.run()
			}
			if f.state(id) != "delivery_unknown" || f.state(next) != "registered" {
				t.Fatalf("states %s %s", f.state(id), f.state(next))
			}
			if f.state(blocked) != "accepted" {
				t.Fatal("an unknown delivery to A blocked another target")
			}
			if got := len(f.provider.Calls()); got != 2 {
				t.Fatalf("submissions %d, want 2 (A once, B once)", got)
			}
		})
	}
}

func TestUserResolutionOfAnUnknownDelivery(t *testing.T) {
	f := newDispatchFixture(t)
	f.provider.Script(fake.Fail)
	id, next := f.direct("첫째"), f.direct("둘째")
	f.idle()
	f.run()
	if err := f.svc.ResolveUnknown(f.ctx, f.auth, id, ResolvedNotReceived); err != nil {
		t.Fatal(err)
	}
	if f.state(id) != "not_sent" {
		t.Fatalf("state %s", f.state(id))
	}
	f.idle()
	f.run()
	if f.state(next) != "accepted" {
		t.Fatal("queue stayed blocked after the user resolved the unknown delivery")
	}
	if err := f.svc.ResolveUnknown(f.ctx, f.auth, id, ResolvedReceived); !errors.Is(err, ErrInvalid) {
		t.Fatalf("resolving a settled instruction: %v", err)
	}
}

func TestEditAfterClaimIsRefused(t *testing.T) {
	f := newDispatchFixture(t)
	id := f.direct("v1")
	f.idle()
	list, err := f.sender.candidates(f.ctx, map[string]string{})
	if err != nil || len(list) != 1 {
		t.Fatalf("candidates %v %v", list, err)
	}
	if _, err := f.sender.claim(f.ctx, list[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Edit(f.ctx, f.auth, id, 1, "v2"); !errors.Is(err, ErrAlreadyHanded) {
		t.Fatalf("edit after claim: %v", err)
	}
}

func TestCandidateEditedBeforeClaimIsNotSent(t *testing.T) {
	f := newDispatchFixture(t)
	id := f.direct("w1")
	f.idle()
	list, err := f.sender.candidates(f.ctx, map[string]string{})
	if err != nil || len(list) != 1 {
		t.Fatalf("candidates %v %v", list, err)
	}
	if _, err := f.svc.Edit(f.ctx, f.auth, id, 1, "w2"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.sender.claim(f.ctx, list[0]); !errors.Is(err, errNotReady) {
		t.Fatalf("claim of an edited instruction: %v", err)
	}
	f.run()
	if calls := f.provider.Calls(); len(calls) != 1 || calls[0].Payload != "w2" || calls[0].Revision != 2 {
		t.Fatalf("calls %+v", calls)
	}
}

func TestConcurrentPassesSubmitEachInstructionOnce(t *testing.T) {
	f := newDispatchFixture(t)
	f.svc.newID = randomID
	var refs []SessionRef
	for _, alias := range []string{"B", "C", "D"} {
		refs = append(refs, f.invite(f.auth, alias))
	}
	refs = append(refs, f.ref)
	for i, ref := range refs {
		f.register(f.auth, InstructionRequest{Origin: OriginUserDirect, Target: ref, Condition: Immediate, Body: "x"})
		f.observe(f.auth, ref, "idle-"+string(rune('a'+i)), ActivityIdle, "", false)
	}
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.sender.RunOnce(f.ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got := len(f.provider.Calls()); got != 4 {
		t.Fatalf("submissions %d, want 4", got)
	}
}

// crash leaves an attempt dispatching as if the daemon stopped between claim and outcome.
func (f *dispatchFixture) crash(afterSubmit bool) string {
	f.t.Helper()
	list, err := f.sender.candidates(f.ctx, map[string]string{})
	if err != nil || len(list) != 1 {
		f.t.Fatalf("candidates %v %v", list, err)
	}
	request, err := f.sender.claim(f.ctx, list[0])
	if err != nil {
		f.t.Fatal(err)
	}
	if afterSubmit {
		f.provider.Submit(f.ctx, request)
	}
	return list[0].instructionID
}

func TestRecoveryPausesAndNeverResubmits(t *testing.T) {
	cases := []struct {
		name        string
		afterSubmit bool
		lookup      bool
		want        string
		received    int
	}{
		{"stopped before submit, no lookup", false, false, "delivery_unknown", 0},
		{"stopped before submit, lookup finds nothing", false, true, "delivery_unknown", 0},
		{"stopped after submit, no lookup", true, false, "delivery_unknown", 1},
		{"stopped after submit, lookup matches", true, true, "accepted", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newDispatchFixture(t)
			f.provider.Lookup = c.lookup
			f.direct("지시")
			f.idle()
			id := f.crash(c.afterSubmit)
			home := filepath.Dir(f.db.Path())
			f.db.Close()
			reopened, err := store.Open(context.Background(), home)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			f.db, f.svc = reopened, New(reopened.DB())
			report, err := f.svc.Recover(f.ctx, map[string]Adapter{"fake": f.provider})
			if err != nil {
				t.Fatal(err)
			}
			if report.PausedControllers != 1 || len(report.Attempts) != 1 || report.Attempts[0].State != c.want {
				t.Fatalf("report %+v", report)
			}
			f.sender = f.svc.NewDispatcher(map[string]Adapter{"fake": f.provider})
			f.idle()
			f.run()
			f.svc.SetAutomationPaused(f.ctx, f.auth, false, "user resumed")
			f.idle()
			f.run()
			if f.state(id) != c.want || f.provider.Received() != c.received {
				t.Fatalf("state %s received %d", f.state(id), f.provider.Received())
			}
			if calls := len(f.provider.Calls()); calls != c.received {
				t.Fatalf("submissions %d after recovery", calls)
			}
		})
	}
}

func TestRulesAndQueueAreRestoredFromTheDatabaseAlone(t *testing.T) {
	f := newDispatchFixture(t)
	target := f.invite(f.auth, "B")
	task := f.start(f.auth, f.ref)
	rule := f.register(f.auth, InstructionRequest{Origin: OriginUserRule, Target: target, Condition: AfterTaskCompletion, SourceTaskRunID: task, Body: "검토"})
	direct := f.register(f.auth, InstructionRequest{Origin: OriginUserDirect, Target: target, Condition: Immediate, Body: "먼저"})
	home := filepath.Dir(f.db.Path())
	f.db.Close()
	reopened, err := store.Open(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	f.db, f.svc = reopened, New(reopened.DB())
	if _, err := f.svc.Recover(f.ctx, nil); err != nil {
		t.Fatal(err)
	}
	if f.state(rule) != "waiting_condition" || f.state(direct) != "registered" {
		t.Fatal("queue not restored")
	}
	f.svc.SetAutomationPaused(f.ctx, f.auth, false, "user resumed")
	f.sender = f.svc.NewDispatcher(map[string]Adapter{"fake": f.provider})
	// The waiting rule, registered first, does not hold back the later immediate instruction.
	f.observe(f.auth, target, "b-idle", ActivityIdle, "", false)
	f.run()
	if f.state(direct) != "accepted" || f.state(rule) != "waiting_condition" {
		t.Fatal("immediate instruction blocked by a waiting rule")
	}
	f.complete(f.auth, f.ref, task, f.capture(f.auth, task, "r1", "결과"))
	if in := f.instruction(f.auth, rule); in.State != "registered" || in.MaterialReplyID != "r1" {
		t.Fatalf("rule after restart: %+v", in)
	}
	f.observe(f.auth, target, "b-busy", ActivityWorking, "", false)
	f.observe(f.auth, target, "b-idle2", ActivityIdle, "", false)
	f.run()
	calls := f.provider.Calls()
	if len(calls) != 2 || calls[0].Payload != "먼저" || calls[1].Payload != PayloadWithSource("검토", "결과", "A") ||
		calls[1].Meta.SourceAlias != "A" || calls[1].Meta.TargetAlias != "B" || calls[1].Meta.TowerName != "auth" {
		t.Fatalf("calls %+v", calls)
	}
}

func TestReadyInstructionsGoInRegistrationOrder(t *testing.T) {
	f := newDispatchFixture(t)
	target := f.invite(f.auth, "B")
	task := f.start(f.auth, f.ref)
	f.register(f.auth, InstructionRequest{Origin: OriginUserRule, Target: target, Condition: AfterTaskCompletion, SourceTaskRunID: task, Body: "규칙"})
	f.register(f.auth, InstructionRequest{Origin: OriginUserDirect, Target: target, Condition: Immediate, Body: "즉시"})
	f.complete(f.auth, f.ref, task, f.capture(f.auth, task, "r1", "자료"))
	f.observe(f.auth, target, "b-idle", ActivityIdle, "", false)
	f.run()
	if calls := f.provider.Calls(); len(calls) != 1 || calls[0].Payload != PayloadWithSource("규칙", "자료", "A") {
		t.Fatalf("calls %+v", calls)
	}
}

func TestDispatchMetadataProjectRootAndTowerWideReplies(t *testing.T) {
	f := newDispatchFixture(t)
	b := f.invite(f.auth, "B")
	if err := f.svc.SetProjectRoot(f.ctx, f.ref.SessionID, "/Users/dev/proj-a"); err != nil {
		t.Fatal(err)
	}
	towers, err := f.svc.Towers(f.ctx)
	if err != nil || towers[0].Sessions[0].ProjectRoot != "/Users/dev/proj-a" {
		t.Fatalf("project root missing from snapshot: %+v %v", towers, err)
	}
	task := f.start(f.auth, f.ref)
	repID := f.capture(f.auth, task, "rep-a", "A의 답변 원문")
	allReplies, err := f.svc.RecentReplies(f.ctx, f.auth, "", 10)
	if err != nil || len(allReplies) != 1 || allReplies[0].ReplyID != repID || allReplies[0].SessionID != f.ref.SessionID {
		t.Fatalf("tower-wide replies: %+v %v", allReplies, err)
	}
	f.svc.SetSharing(f.ctx, f.auth, true)
	f.register(f.auth, InstructionRequest{Origin: OriginUserRelay, Target: b, Condition: Immediate, MaterialReplyID: repID, Body: "검토해 줘"})
	f.observe(f.auth, b, "b-idle", ActivityIdle, "", false)
	f.run()
	calls := f.provider.Calls()
	if len(calls) != 1 || calls[0].Payload != PayloadWithSource("검토해 줘", "A의 답변 원문", "A") ||
		calls[0].Meta.TowerName != "auth" || calls[0].Meta.Origin != string(OriginUserRelay) ||
		calls[0].Meta.TargetAlias != "B" || calls[0].Meta.SourceAlias != "A" || !calls[0].Meta.SharingEnabled {
		t.Fatalf("relay delivery meta: %+v", calls)
	}
}

func TestLimitedDeliveryCarriesOnlyDirectInstructionsAndUnknownCarriesNothing(t *testing.T) {
	f := newDispatchFixture(t)
	f.provider.SubmitLevel = providers.Limited
	target := f.invite(f.auth, "B")
	task := f.start(f.auth, f.ref)
	f.complete(f.auth, f.ref, task, f.capture(f.auth, task, "r1", "결과"))
	rule := f.register(f.auth, InstructionRequest{Origin: OriginUserRule, Target: target, Condition: AfterTaskCompletion, SourceTaskRunID: task, Body: "검토"})
	f.observe(f.auth, target, "b-idle", ActivityIdle, "", false)
	report := f.run()
	if f.state(rule) != "registered" || len(f.provider.Calls()) != 0 || report.Waiting[rule] == "" {
		t.Fatalf("rule sent over a limited path: %s %+v", f.state(rule), report)
	}
	direct := f.register(f.auth, InstructionRequest{Origin: OriginUserDirect, Target: f.ref, Condition: Immediate, Body: "지금"})
	f.idle()
	f.run()
	if f.state(direct) != "accepted" {
		t.Fatalf("direct instruction over a limited path: %s", f.state(direct))
	}
	f.provider.SubmitLevel = providers.Unknown
	another := f.direct("또")
	f.idle()
	if report := f.run(); f.state(another) != "registered" || report.Waiting[another] == "" || len(f.provider.Calls()) != 1 {
		t.Fatalf("sent with unknown delivery: %s %+v", f.state(another), report)
	}
}

func TestAPauseHoldsAutomationButNotWhatTheUserSendsAfterIt(t *testing.T) {
	f := newDispatchFixture(t)
	b := f.invite(f.auth, "B")
	task := f.start(f.auth, f.ref)
	before := f.direct("멈추기 전 지시")
	rule := f.register(f.auth, InstructionRequest{Origin: OriginUserRule, Target: f.ref, Condition: AfterResponse, SourceTaskRunID: task, Body: "규칙"})
	f.svc.SetAutomationPaused(f.ctx, f.auth, true, "user")
	f.capture(f.auth, task, "r1", "응답") // the rule's condition is met during the pause
	after := f.direct("멈춘 뒤 지시")
	f.observe(f.auth, b, "b-idle", ActivityIdle, "", false)
	f.idle()
	report := f.run()
	if f.state(after) != "accepted" || f.state(before) != "registered" || f.state(rule) != "registered" {
		t.Fatalf("paused: after %s before %s rule %s", f.state(after), f.state(before), f.state(rule))
	}
	if !strings.Contains(report.Waiting[before], "paused") {
		t.Fatalf("no reason for the held item: %+v", report.Waiting)
	}
	// Pausing again does not move the start of the pause.
	f.svc.SetAutomationPaused(f.ctx, f.auth, true, "again")
	f.svc.SetAutomationPaused(f.ctx, f.auth, false, "")
	f.idle()
	f.run()
	if f.state(before) != "accepted" {
		t.Fatalf("after resuming: %s", f.state(before))
	}
	f.idle()
	f.run()
	if f.state(rule) != "accepted" {
		t.Fatalf("rule after resuming: %s", f.state(rule))
	}
}

func TestALimitedPathDoesNotLetARuleHoldBackADirectInstruction(t *testing.T) {
	f := newDispatchFixture(t)
	f.provider.SubmitLevel = providers.Limited
	task := f.start(f.auth, f.ref)
	rule := f.register(f.auth, InstructionRequest{Origin: OriginUserRule, Target: f.ref, Condition: AfterResponse, SourceTaskRunID: task, Body: "규칙"})
	f.capture(f.auth, task, "r1", "응답")
	direct := f.direct("직접")
	f.idle()
	report := f.run()
	// The rule waits for the user's "send now" (DC-48); it never holds back the direct instruction behind it.
	if f.state(direct) != "accepted" || f.state(rule) != "registered" || report.Waiting[rule] != ConfirmReason {
		t.Fatalf("direct %s rule %s %+v", f.state(direct), f.state(rule), report.Waiting)
	}
}

func TestAfterARestartOnlyWhatTheUserSendsAgainGoesUntilResume(t *testing.T) {
	f := newDispatchFixture(t)
	old := f.direct("재시작 전 지시")
	if _, err := f.svc.Recover(f.ctx, nil); err != nil {
		t.Fatal(err)
	}
	if f.count("SELECT count(*) FROM controllers WHERE automation_paused = 1 AND paused_reason = 'restart' AND paused_at IS NOT NULL") != 1 {
		t.Fatal("recovery did not pause with its start")
	}
	fresh := f.direct("재시작 뒤 지시")
	f.idle()
	f.run()
	if f.state(old) != "registered" || f.state(fresh) != "accepted" {
		t.Fatalf("after restart: old %s fresh %s", f.state(old), f.state(fresh))
	}
	f.svc.SetAutomationPaused(f.ctx, f.auth, false, "")
	f.idle()
	f.run()
	if f.state(old) != "accepted" {
		t.Fatalf("after resume: %s", f.state(old))
	}
}
