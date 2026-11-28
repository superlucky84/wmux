package controller

import (
	"errors"
	"strings"
	"testing"

	"github.com/superlucky84/wmux/internal/providers"
)

func TestAgentsTalkOnlyWhileTheTowerSharesAndRuns(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	a, b := f.invite(auth, "A"), f.invite(auth, "B")
	x := f.invite(auth, "X")
	f.svc.Exclude(f.ctx, auth, x, "test")
	// A user rule from A to B is allowed with sharing off, but it opens nothing between the agents.
	task := f.start(auth, a)
	f.register(auth, InstructionRequest{Origin: OriginUserRule, Target: b, Condition: AfterResponse, SourceTaskRunID: task, Body: "규칙"})
	if _, err := f.svc.Tell(f.ctx, auth, a, "B", "안녕"); !errors.Is(err, ErrPolicy) {
		t.Fatalf("tell with sharing off: %v", err)
	}
	if _, err := f.svc.Peers(f.ctx, auth, a); !errors.Is(err, ErrPolicy) {
		t.Fatalf("peers with sharing off: %v", err)
	}
	if _, err := f.svc.Inbox(f.ctx, auth, b); !errors.Is(err, ErrPolicy) {
		t.Fatalf("inbox with sharing off: %v", err)
	}
	f.svc.SetSharing(f.ctx, auth, true)
	peers, err := f.svc.Peers(f.ctx, auth, a)
	if err != nil || len(peers) != 1 || peers[0].Alias != "B" {
		t.Fatalf("peers %+v %v", peers, err)
	}
	for _, bad := range []struct{ to, body string }{{"A", "나에게"}, {"X", "제외된 세션"}, {"Z", "없는 세션"}, {"B", "  "}} {
		if _, err := f.svc.Tell(f.ctx, auth, a, bad.to, bad.body); err == nil {
			t.Errorf("tell %s %q accepted", bad.to, bad.body)
		}
	}
	f.svc.SetAutomationPaused(f.ctx, auth, true, "user")
	if _, err := f.svc.Tell(f.ctx, auth, a, "B", "멈춤 중"); !errors.Is(err, ErrPolicy) {
		t.Fatalf("tell while paused: %v", err)
	}
	f.svc.SetAutomationPaused(f.ctx, auth, false, "")
	told, err := f.svc.Tell(f.ctx, auth, a, "B", "API 형식이 뭐야?")
	if err != nil || told.Remaining != 9 {
		t.Fatalf("tell %+v %v", told, err)
	}
	inbox, err := f.svc.Inbox(f.ctx, auth, b)
	if err != nil || len(inbox) != 1 || inbox[0].From != "A" || !strings.Contains(inbox[0].Body, "API 형식이 뭐야?") ||
		!strings.Contains(inbox[0].Body, "wmux tell A") {
		t.Fatalf("inbox %+v %v", inbox, err)
	}
	if f.instruction(auth, told.InstructionID).State != "accepted" ||
		f.count("SELECT count(*) FROM dispatch_attempts WHERE instruction_id = ? AND method = 'inbox' AND state = 'accepted'", told.InstructionID) != 1 {
		t.Fatal("taking the inbox is not the receipt")
	}
	if again, _ := f.svc.Inbox(f.ctx, auth, b); len(again) != 0 {
		t.Fatal("a message was handed twice")
	}
}

func TestTheRoundTripLimitStopsTheConversationUntilTheUserReopensIt(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	a, b := f.invite(auth, "A"), f.invite(auth, "B")
	c := f.invite(auth, "C")
	f.svc.SetSharing(f.ctx, auth, true)
	f.svc.SetAutonomyLimit(f.ctx, auth, 1)
	if told, err := f.svc.Tell(f.ctx, auth, a, "B", "질문"); err != nil || told.Remaining != 1 || told.Stopped {
		t.Fatalf("first %+v %v", told, err)
	}
	if told, err := f.svc.Tell(f.ctx, auth, b, "A", "답"); err != nil || !told.Stopped {
		t.Fatalf("second %+v %v", told, err)
	}
	if _, err := f.svc.Tell(f.ctx, auth, a, "B", "또"); !errors.Is(err, ErrPolicy) || !strings.Contains(err.Error(), "한도") {
		t.Fatalf("past the limit: %v", err)
	}
	if _, err := f.svc.Tell(f.ctx, auth, a, "C", "다른 대화"); err != nil {
		t.Fatalf("another pair: %v", err)
	}
	if f.count("SELECT count(*) FROM events WHERE kind = 'conversation.stopped'") != 1 {
		t.Fatal("the stop is not recorded")
	}
	f.svc.ResetConversations(f.ctx, auth)
	if _, err := f.svc.Tell(f.ctx, auth, a, "B", "다시"); err != nil {
		t.Fatalf("after reset: %v", err)
	}
	f.svc.SetAutonomyLimit(f.ctx, auth, 0)
	for i := 0; i < 5; i++ {
		if _, err := f.svc.Tell(f.ctx, auth, c, "A", "제한 없음"); err != nil {
			t.Fatalf("no limit: %v", err)
		}
	}
}

func TestAgentMessagesEndWithExclusionAndSharingOff(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	a, b := f.invite(auth, "A"), f.invite(auth, "B")
	c := f.invite(auth, "C")
	f.svc.SetSharing(f.ctx, auth, true)
	toA, _ := f.svc.Tell(f.ctx, auth, b, "A", "A에게")
	fromA, _ := f.svc.Tell(f.ctx, auth, a, "C", "A가 보냄")
	other, _ := f.svc.Tell(f.ctx, auth, b, "C", "B가 C에게")
	direct := f.register(auth, InstructionRequest{Origin: OriginUserDirect, Target: a, Condition: Immediate, Body: "사용자"})
	f.svc.Exclude(f.ctx, auth, a, "test")
	if f.instruction(auth, toA.InstructionID).State != "cancelled" || f.instruction(auth, fromA.InstructionID).State != "cancelled" ||
		f.instruction(auth, direct).State != "waiting_target" || f.instruction(auth, other.InstructionID).State != "registered" {
		t.Fatal("exclusion handled the wrong messages")
	}
	if n, _ := f.svc.SetSharing(f.ctx, auth, false); n != 1 || f.instruction(auth, other.InstructionID).State != "cancelled" {
		t.Fatalf("sharing off cancelled %d", n)
	}
	_ = c
}

func TestAgentMessagesUseOnlyVerifiedPathsAndStopAtTheSwitch(t *testing.T) {
	f := newDispatchFixture(t)
	b := f.invite(f.auth, "B")
	f.svc.SetSharing(f.ctx, f.auth, true)
	f.provider.SubmitLevel = providers.Limited
	told, _ := f.svc.Tell(f.ctx, f.auth, b, "A", "질문")
	f.idle()
	if report := f.run(); f.state(told.InstructionID) != "registered" || !strings.Contains(report.Waiting[told.InstructionID], "limited") {
		t.Fatalf("over a limited path: %s %+v", f.state(told.InstructionID), report)
	}
	f.provider.SubmitLevel = providers.Verified
	f.run()
	if f.state(told.InstructionID) != "accepted" {
		t.Fatalf("over a verified path: %s", f.state(told.InstructionID))
	}
	// Turning sharing off between choosing and claiming: nothing is submitted.
	next, _ := f.svc.Tell(f.ctx, f.auth, b, "A", "두 번째")
	f.idle()
	list, err := f.sender.candidates(f.ctx, map[string]string{})
	if err != nil || len(list) != 1 || list[0].instructionID != next.InstructionID {
		t.Fatalf("candidates %+v %v", list, err)
	}
	f.svc.SetSharing(f.ctx, f.auth, false)
	if _, err := f.sender.claim(f.ctx, list[0]); !errors.Is(err, errNotReady) {
		t.Fatalf("claimed after sharing went off: %v", err)
	}
	if calls := len(f.provider.Calls()); calls != 1 {
		t.Fatalf("%d submissions", calls)
	}
}

// TestPolicyMatrix registers each command origin under each sharing and pause state, toward an active and an excluded
// target, and checks what is accepted and what a verified path then delivers (DESIGN 9, 9.1).
func TestPolicyMatrix(t *testing.T) {
	origins := []string{"direct", "relay", "rule", "main_now", "autonomous"}
	for _, origin := range origins {
		for _, sharing := range []bool{false, true} {
			for _, paused := range []bool{false, true} {
				for _, excluded := range []bool{false, true} {
					name := origin + map[bool]string{true: "/share", false: "/noshare"}[sharing] + map[bool]string{true: "/paused", false: "/run"}[paused] +
						map[bool]string{true: "/excluded", false: "/active"}[excluded]
					t.Run(name, func(t *testing.T) {
						f := newDispatchFixture(t)
						b := f.invite(f.auth, "B")
						task := f.start(f.auth, b)
						reply := f.capture(f.auth, task, "r1", "B의 답")
						rule := ""
						if origin == "rule" {
							// Registered before the switches; its condition is met by B's next response.
							task2 := f.start(f.auth, b)
							rule = f.register(f.auth, InstructionRequest{Origin: OriginUserRule, Target: f.ref, Condition: AfterResponse, SourceTaskRunID: task2, Body: "규칙"})
							defer func() { _ = task2 }()
							f.svc.SetSharing(f.ctx, f.auth, sharing)
							if paused {
								f.svc.SetAutomationPaused(f.ctx, f.auth, true, "user")
							}
							f.capture(f.auth, task2, "r2", "B의 다음 답")
						} else {
							f.svc.SetSharing(f.ctx, f.auth, sharing)
							if paused {
								f.svc.SetAutomationPaused(f.ctx, f.auth, true, "user")
							}
						}
						if excluded {
							f.svc.Exclude(f.ctx, f.auth, f.ref, "test")
						}
						var id string
						var err error
						switch origin {
						case "direct":
							id, err = f.svc.Register(f.ctx, f.auth, InstructionRequest{Origin: OriginUserDirect, Target: f.ref, Condition: Immediate, Body: "직접"})
						case "relay":
							id, err = f.svc.Register(f.ctx, f.auth, InstructionRequest{Origin: OriginUserRelay, Target: f.ref, Condition: Immediate, Body: "중계", MaterialReplyID: reply})
						case "rule":
							id = rule
						case "main_now":
							var out PlanOutcome
							out, err = f.svc.Propose(f.ctx, f.auth, Plan{Actions: []PlanAction{{Type: "send", Target: "A", Body: "메인", When: "now"}}})
							if err == nil && out.Proposal == nil {
								err = errors.New(strings.Join(out.Problems, ";"))
							}
							if err == nil {
								var ids []string
								ids, err = f.svc.ConfirmProposal(f.ctx, f.auth, out.Proposal.ID)
								if len(ids) == 1 {
									id = ids[0]
								}
							}
						case "autonomous":
							var told Told
							told, err = f.svc.Tell(f.ctx, f.auth, b, "A", "자율")
							id = told.InstructionID
						}
						wantRegistered := !excluded && (origin != "autonomous" || (sharing && !paused))
						if origin == "rule" {
							wantRegistered = true // registered before the switches
						}
						if (err == nil && id != "") != wantRegistered {
							t.Fatalf("registered %v (id %q, err %v), want %v", err == nil && id != "", id, err, wantRegistered)
						}
						if !wantRegistered || excluded {
							if excluded && origin == "rule" && f.state(rule) == "accepted" {
								t.Fatal("rule for an excluded target delivered")
							}
							return
						}
						f.idle()
						f.run()
						userNow := origin == "direct" || origin == "relay" || origin == "main_now"
						wantDelivered := !paused || userNow
						if got := f.state(id) == "accepted"; got != wantDelivered {
							t.Fatalf("delivered %v (%s), want %v", got, f.state(id), wantDelivered)
						}
					})
				}
			}
		}
	}
}
