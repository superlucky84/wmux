package daemon

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/proc"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/antigravity"
	"github.com/superlucky84/wmux/internal/providers/claude"
	"github.com/superlucky84/wmux/internal/providers/codex"
	"github.com/superlucky84/wmux/internal/providers/fake"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
)

func rolloutLine(kind, turn string) string {
	if kind == "task_complete" {
		return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"task_complete","turn_id":%q,"last_agent_message":"done"}}`, turn) + "\n"
	}
	return fmt.Sprintf(`{"type":"event_msg","payload":{"type":%q,"turn_id":%q}}`, kind, turn) + "\n"
}

// A rollout that became shorter than the stored cursor was replaced: the observer must not trust the old state or
// replay the new file as new work. The activity becomes unknown (no delivery until a fresh idle) and observation goes
// on from the new end.
func TestAReplacedRecordMakesTheStateUnknownAndIsNotReplayed(t *testing.T) {
	home := shortHome(t)
	codexHome := t.TempDir()
	thread := "0193f3a2-1111-7222-8333-444455556666"
	dir := filepath.Join(codexHome, "sessions", "2026", "11", "29")
	os.MkdirAll(dir, 0o700)
	rollout := filepath.Join(dir, "rollout-2026-11-29T00-00-00-"+thread+".jsonl")
	filler := `{"type":"response_item","payload":{"type":"function_call_output","output":"` + strings.Repeat("o", 4096) + `"}}` + "\n"
	os.WriteFile(rollout, []byte(rolloutLine("task_started", "old")+filler+rolloutLine("task_complete", "old")), 0o600)
	r := start(t, home, fake.New(), func(d *Daemon) { d.Adapters["codex"] = &codex.Adapter{Home: codexHome} })
	c, _ := dial(t, home)
	var tower controller.Controller
	if err := call(t, c, "tower.create", map[string]string{"name": "replace", "main_provider": "fake"}, &tower); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	svc := r.d.Service()
	ref, err := svc.Invite(ctx, tower.ID, "C", "codex", controller.Binding{NativeConversationID: thread})
	if err != nil {
		t.Fatal(err)
	}
	activity := func() controller.Activity {
		towers, _ := svc.Towers(ctx)
		for _, tw := range towers {
			for _, s := range tw.Sessions {
				if s.SessionID == ref.SessionID {
					return s.Activity
				}
			}
		}
		return ""
	}
	cursor := func() string {
		members, _ := svc.ActiveMembers(ctx)
		for _, m := range members {
			if m.Ref.SessionID == ref.SessionID {
				return m.Cursor
			}
		}
		return ""
	}
	eventually(t, "the join reads the current state", func() bool { return activity() == controller.ActivityIdle && cursor() != "" })
	f, _ := os.OpenFile(rollout, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(rolloutLine("task_started", "now"))
	f.Close()
	eventually(t, "a new turn is seen", func() bool { return activity() == controller.ActivityWorking })

	replaced := rolloutLine("task_started", "x") + rolloutLine("task_complete", "x")
	os.WriteFile(rollout, []byte(replaced), 0o600) // shorter than the cursor
	eventually(t, "the replacement makes the state unknown", func() bool { return activity() == controller.ActivityUnknown })
	if got := cursor(); got != codex.Cursor(rollout, int64(len(replaced))) {
		t.Fatalf("cursor %q", got)
	}
	if _, found, _ := svc.TaskByNativeTurn(ctx, ref, "x"); found {
		t.Fatal("the replaced file was replayed as new work")
	}
	f, _ = os.OpenFile(rollout, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(rolloutLine("task_started", "y") + rolloutLine("task_complete", "y"))
	f.Close()
	eventually(t, "observation goes on after the replacement", func() bool { return activity() == controller.ActivityIdle })
	if _, found, _ := svc.TaskByNativeTurn(ctx, ref, "y"); !found {
		t.Fatal("the turn after the replacement was not observed")
	}
}

// A delivery whose outcome cannot be recorded stops the daemon (fail-stop); the next start pauses every tower,
// settles the attempt from the provider's own record and never submits it again.
func TestAFailedOutcomeRecordStopsTheDaemonAndTheRestartSettlesIt(t *testing.T) {
	home := shortHome(t)
	provider := fake.New()
	provider.Lookup = true
	d := &Daemon{Home: home, Adapters: map[string]controller.Adapter{"fake": provider}, Interval: 20 * time.Millisecond, Version: "test"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	<-d.Ready()
	c, _ := dial(t, home)
	w := setup(t, &running{d: d, provider: provider}, c)
	// Another connection to the same database, as a disk error would: the outcome update fails.
	db, err := sql.Open("sqlite", "file:"+filepath.Join(home, store.DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER injected_fault BEFORE UPDATE OF state ON dispatch_attempts WHEN NEW.state <> 'dispatching'
BEGIN SELECT RAISE(ABORT, 'injected fault'); END`); err != nil {
		t.Fatal(err)
	}
	call(t, c, "instruction.direct", map[string]any{"controller_id": w.tower, "target": w.a, "body": "기록 실패"}, nil)
	idle(t, &running{d: d}, w, w.a, "a-idle")
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "injected fault") {
			t.Fatalf("daemon stopped with %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the daemon went on after an outcome it could not record")
	}
	c.Close()
	if provider.Received() != 1 {
		t.Fatalf("received %d", provider.Received())
	}
	if _, err := db.Exec("DROP TRIGGER injected_fault"); err != nil {
		t.Fatal(err)
	}
	r2 := start(t, home, provider)
	c2, hello := dial(t, home)
	var view SnapshotView
	json.Unmarshal(hello.Snapshot, &view)
	if len(view.Daemon.Recovery.Attempts) != 1 || view.Daemon.Recovery.Attempts[0].State != "accepted" || !view.Towers[0].AutomationPaused {
		t.Fatalf("recovery %+v paused %v", view.Daemon.Recovery, view.Towers[0].AutomationPaused)
	}
	idle(t, r2, w, w.a, "a-idle-after")
	call(t, c2, "automation.resume", map[string]any{"controller_id": w.tower}, nil)
	time.Sleep(150 * time.Millisecond)
	if len(provider.Calls()) != 1 {
		t.Fatalf("submitted again after the restart: %d calls", len(provider.Calls()))
	}
}

// The agent CLI of a joined pane exits, or its PID now belongs to another process (a different start time): the
// session becomes exited and nothing is sent to it, even when the provider would accept (IC-05).
func TestAGoneOrReusedAgentProcessGetsNothing(t *testing.T) {
	for _, reused := range []bool{false, true} {
		t.Run(fmt.Sprintf("reused=%v", reused), func(t *testing.T) {
			home := shortHome(t)
			provider := fake.New()
			r := start(t, home, provider)
			c, _ := dial(t, home)
			var tower controller.Controller
			if err := call(t, c, "tower.create", map[string]string{"name": "gone", "main_provider": "fake"}, &tower); err != nil {
				t.Fatal(err)
			}
			agent := exec.Command("sleep", "60")
			if err := agent.Start(); err != nil {
				t.Fatal(err)
			}
			defer agent.Process.Kill()
			ctx := context.Background()
			started := proc.Started(ctx, agent.Process.Pid)
			if reused {
				started = "an earlier process"
			}
			svc := r.d.Service()
			ref, err := svc.Invite(ctx, tower.ID, "A", "fake", controller.Binding{AgentPID: agent.Process.Pid, AgentStarted: started})
			if err != nil {
				t.Fatal(err)
			}
			if !reused {
				idle(t, r, world{tower: tower.ID}, ref, "a-idle")
				agent.Process.Kill()
				agent.Wait()
			}
			activity := func() controller.Activity {
				towers, _ := svc.Towers(ctx)
				return towers[0].Sessions[0].Activity
			}
			eventually(t, "the session is exited", func() bool { return activity() == controller.ActivityExited })
			call(t, c, "instruction.direct", map[string]any{"controller_id": tower.ID, "target": ref, "body": "없는 CLI"}, nil)
			time.Sleep(200 * time.Millisecond)
			if len(provider.Calls()) != 0 {
				t.Fatalf("sent to a gone agent: %d", len(provider.Calls()))
			}
		})
	}
}

// Removing a session while a pass is looking at it must not stop the daemon: to the pass, a removed session is a
// membership that ended, the same as an excluded one.
func TestASessionRemovedDuringAPassIsAnEndedMembership(t *testing.T) {
	r := start(t, shortHome(t), fake.New())
	c, _ := dial(t, r.d.Home)
	var tower controller.Controller
	call(t, c, "tower.create", map[string]string{"name": "remove", "main_provider": "fake"}, &tower)
	ctx, svc := context.Background(), r.d.Service()
	// Alive for now, so that the daemon's own passes record nothing.
	ref, err := svc.Invite(ctx, tower.ID, "A", "fake", controller.Binding{AgentPID: os.Getpid(), AgentStarted: proc.Started(ctx, os.Getpid())})
	if err != nil {
		t.Fatal(err)
	}
	members, err := svc.ActiveMembers(ctx)
	if err != nil || len(members) != 1 {
		t.Fatalf("members %+v: %v", members, err)
	}
	seen := members[0]
	seen.Binding.AgentStarted = "an earlier process" // the pass finds the CLI gone, and then the user removes it
	call(t, c, "session.remove", map[string]any{"controller_id": tower.ID, "session": ref, "exclude_first": true}, nil)
	if _, err := r.d.observeMember(ctx, seen); !errors.Is(err, controller.ErrStaleMembership) {
		t.Fatalf("observing a removed session: %v", err)
	}
	pairing := controller.Pairing{ControllerID: tower.ID, Ref: ref}
	if err := svc.SettlePairing(ctx, pairing, false, "test"); !errors.Is(err, controller.ErrStaleMembership) {
		t.Fatalf("settling the pairing of a removed session: %v", err)
	}
	// What a client is told does not change.
	var coded *transport.Error
	err = call(t, c, "session.exclude", map[string]any{"controller_id": tower.ID, "session": ref}, nil)
	if !errors.As(err, &coded) || coded.Code != "not_found" {
		t.Fatalf("excluding a removed session: %v", err)
	}
}

// A session joined before its CLI wrote any record (a new Claude session invited from outside, a launched Codex
// thread before its first turn): the record that appears later is read from its start, so the first delivered message
// and its reply are observed (Phase 8 finding).
func TestARecordThatAppearsAfterTheJoinIsReadFromItsStart(t *testing.T) {
	t.Run("codex", func(t *testing.T) {
		home := shortHome(t)
		codexHome := t.TempDir()
		thread := "0193f3a2-2222-7222-8333-444455556666"
		r := start(t, home, fake.New(), func(d *Daemon) { d.Adapters["codex"] = &codex.Adapter{Home: codexHome} })
		c, _ := dial(t, home)
		var tower controller.Controller
		call(t, c, "tower.create", map[string]string{"name": "new", "main_provider": "fake"}, &tower)
		ctx := context.Background()
		svc := r.d.Service()
		ref, err := svc.Invite(ctx, tower.ID, "N", "codex", controller.Binding{NativeConversationID: thread})
		if err != nil {
			t.Fatal(err)
		}
		cursor := func() string {
			members, _ := svc.ActiveMembers(ctx)
			return members[0].Cursor
		}
		eventually(t, "the join notes that no record exists yet", func() bool { return cursor() == noRecordCursor })
		dir := filepath.Join(codexHome, "sessions", "2026", "11", "29")
		os.MkdirAll(dir, 0o700)
		os.WriteFile(filepath.Join(dir, "rollout-2026-11-29T00-00-00-"+thread+".jsonl"),
			[]byte(rolloutLine("task_started", "first")+rolloutLine("task_complete", "first")), 0o600)
		eventually(t, "the first turn and its reply are observed", func() bool {
			replies, _ := svc.RecentReplies(ctx, tower.ID, ref.SessionID, 1)
			return len(replies) == 1 && replies[0].Content == "done"
		})
	})
	t.Run("claude", func(t *testing.T) {
		home := shortHome(t)
		root := t.TempDir()
		session := "229c7920-3333-4222-8333-444455556666"
		os.MkdirAll(filepath.Join(root, "sessions"), 0o700)
		r := start(t, home, fake.New(), func(d *Daemon) { d.Adapters["claude"] = &claude.Adapter{Root: root} })
		c, _ := dial(t, home)
		var tower controller.Controller
		call(t, c, "tower.create", map[string]string{"name": "new", "main_provider": "fake"}, &tower)
		ctx := context.Background()
		svc := r.d.Service()
		ref, err := svc.Invite(ctx, tower.ID, "K", "claude", controller.Binding{NativeConversationID: session})
		if err != nil {
			t.Fatal(err)
		}
		eventually(t, "the join notes that no transcript exists yet", func() bool {
			members, _ := svc.ActiveMembers(ctx)
			return members[0].Cursor == noRecordCursor
		})
		dir := filepath.Join(root, "projects", "-tmp-proj")
		os.MkdirAll(dir, 0o700)
		os.WriteFile(filepath.Join(dir, session+".jsonl"), []byte(
			`{"type":"user","uuid":"u1","origin":{"kind":"peer","msg_id":"m1"},"message":{"role":"user","content":"첫 지시"}}`+"\n"+
				`{"type":"assistant","uuid":"a1","parentUuid":"u1","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"첫 답변"}]}}`+"\n"), 0o600)
		eventually(t, "the first message and its reply are observed", func() bool {
			replies, _ := svc.RecentReplies(ctx, tower.ID, ref.SessionID, 1)
			return len(replies) == 1 && replies[0].Content == "첫 답변"
		})
	})
}

func TestClaudeWaitingStatusAndSplitAssistantReplyAreObserved(t *testing.T) {
	home := shortHome(t)
	root := t.TempDir()
	session := "229c7920-4444-4222-8333-444455556666"
	os.MkdirAll(filepath.Join(root, "sessions"), 0o700)
	dir := filepath.Join(root, "projects", "-tmp-proj")
	os.MkdirAll(dir, 0o700)
	transcript := filepath.Join(dir, session+".jsonl")
	os.WriteFile(transcript, nil, 0o600)
	writeReg := func(status string, at int64) {
		data, _ := json.Marshal(map[string]any{"pid": 5151, "sessionId": session, "status": status, "statusUpdatedAt": at, "peerProtocol": 1, "messagingSocketPath": "/tmp/m.sock"})
		os.WriteFile(filepath.Join(root, "sessions", "5151.json"), data, 0o600)
	}
	writeReg("idle", 1)
	r := start(t, home, fake.New(), func(d *Daemon) { d.Adapters["claude"] = &claude.Adapter{Root: root} })
	c, _ := dial(t, home)
	var tower controller.Controller
	call(t, c, "tower.create", map[string]string{"name": "wait", "main_provider": "fake"}, &tower)
	ctx := context.Background()
	svc := r.d.Service()
	ref, err := svc.Invite(ctx, tower.ID, "K", "claude", controller.Binding{NativeConversationID: session})
	if err != nil {
		t.Fatal(err)
	}
	stateOf := func() (controller.Activity, int) {
		towers, _ := svc.Towers(ctx)
		for _, tw := range towers {
			for _, s := range tw.Sessions {
				if s.SessionID == ref.SessionID {
					return s.Activity, s.Attention
				}
			}
		}
		return "", 0
	}
	eventually(t, "idle observed", func() bool { a, _ := stateOf(); return a == controller.ActivityIdle })

	appendLine := func(line string) {
		f, _ := os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0)
		f.WriteString(line + "\n")
		f.Close()
	}
	appendLine(`{"type":"user","uuid":"u1","origin":{"kind":"peer","msg_id":"m1"},"message":{"role":"user","content":"질문해 봐"}}`)
	appendLine(`{"type":"assistant","uuid":"a1","parentUuid":"u1","message":{"id":"msg_p","role":"assistant","stop_reason":"tool_use","content":[{"type":"tool_use","name":"Bash"}]}}`)
	writeReg("waiting", 2)
	eventually(t, "permission waiting raises attention", func() bool {
		a, att := stateOf()
		return a == controller.ActivityWaitingPermission && att == 1
	})

	appendLine(`{"type":"assistant","uuid":"a2","parentUuid":"u1","message":{"id":"msg_q","role":"assistant","stop_reason":"tool_use","content":[{"type":"tool_use","name":"AskUserQuestion"}]}}`)
	// The tool can change while the registry remains on the same waiting timestamp.
	eventually(t, "question waiting classified as waiting_input", func() bool {
		a, att := stateOf()
		return a == controller.ActivityWaitingInput && att == 1
	})

	// Split assistant turn: text written in an earlier chunk with null stop_reason, followed by an empty end_turn chunk.
	appendLine(`{"type":"assistant","uuid":"a3","parentUuid":"u1","message":{"id":"msg_fin","role":"assistant","stop_reason":null,"content":[{"type":"text","text":"분할된 최종 답변"}]}}`)
	appendLine(`{"type":"assistant","uuid":"a4","parentUuid":"a3","message":{"id":"msg_fin","role":"assistant","stop_reason":"end_turn","content":[]}}`)
	writeReg("idle", 4)
	eventually(t, "split assistant reply captured", func() bool {
		replies, _ := svc.RecentReplies(ctx, tower.ID, ref.SessionID, 5)
		return len(replies) == 1 && replies[0].Content == "분할된 최종 답변"
	})

	// A turn that leaves a background shell running ends with the registry on "shell": still idle, not unknown.
	writeReg("busy", 5)
	eventually(t, "busy before the shell status", func() bool { a, _ := stateOf(); return a == controller.ActivityWorking })
	writeReg("shell", 5)
	eventually(t, "shell status after the turn is idle", func() bool { a, _ := stateOf(); return a == controller.ActivityIdle })
	if live, ok := r.d.probeLiveActivity(ctx, controller.Member{Provider: "claude", Ref: ref,
		Binding: controller.Binding{NativeConversationID: session}}); !ok || live != controller.ActivityIdle {
		t.Fatalf("live activity on shell status = %q (ok=%v), want idle", live, ok)
	}

	writeReg("waiting", 5)
	eventually(t, "waiting before dismissal", func() bool { a, _ := stateOf(); return a == controller.ActivityWaitingInput })
	appendLine(`{"type":"user","uuid":"cancel","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user for tool use]"}]}}`)
	writeReg("idle", 6)
	info, err := os.Stat(transcript)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "Claude is idle after the recorded dismissal", func() bool {
		members, _ := svc.ActiveMembers(ctx)
		a, _ := stateOf()
		return len(members) == 1 && members[0].Cursor == codex.Cursor(transcript, info.Size()) && a == controller.ActivityIdle
	})
	if _, found, err := svc.TaskByNativeTurn(ctx, ref, "cancel"); err != nil || found {
		t.Fatalf("dismissal created a task: found=%v error=%v", found, err)
	}

	// Compaction summary (isCompactSummary / isVisibleInTranscriptOnly) and cancelled turn markers must not
	// leave the session stuck in working when the registry reports idle.
	writeReg("busy", 7)
	eventually(t, "busy during compact", func() bool { a, _ := stateOf(); return a == controller.ActivityWorking })
	appendLine(`{"type":"user","uuid":"compact1","isCompactSummary":true,"isVisibleInTranscriptOnly":true,"message":{"role":"user","content":"This session is being continued from a previous conversation that ran out of context."}}`)
	writeReg("idle", 8)
	info, err = os.Stat(transcript)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "Claude returns to idle after compaction", func() bool {
		members, _ := svc.ActiveMembers(ctx)
		a, _ := stateOf()
		return len(members) == 1 && members[0].Cursor == codex.Cursor(transcript, info.Size()) && a == controller.ActivityIdle
	})
	if _, found, err := svc.TaskByNativeTurn(ctx, ref, "compact1"); err != nil || found {
		t.Fatalf("compaction summary created a task: found=%v error=%v", found, err)
	}

	// Even if an earlier prompt left the session in working while the registry is already idle,
	// session.refresh reconciles the live state immediately.
	if _, err := svc.RecordObservation(ctx, tower.ID, controller.Observation{
		Ref: ref, SourceEventID: "synthetic-stale-working", Activity: controller.ActivityWorking, Body: []byte("stale"),
	}); err != nil {
		t.Fatal(err)
	}
	var refreshed map[string]int
	if err := call(t, c, "session.refresh", map[string]any{"controller_id": tower.ID}, &refreshed); err != nil {
		t.Fatalf("session.refresh: %v", err)
	}
	if refreshed["refreshed"] != 1 {
		t.Fatalf("expected 1 refreshed session, got %+v", refreshed)
	}
	if a, _ := stateOf(); a != controller.ActivityIdle {
		t.Fatalf("activity after session.refresh = %s, want idle", a)
	}
}

func TestAntigravityObservationTracksWorkingRepliesAndReceiveWait(t *testing.T) {
	home := shortHome(t)
	appDir := t.TempDir()
	convID := "680be2c9-2311-4ea8-a3cc-f75d605540a7"
	logDir := filepath.Join(appDir, "brain", convID, ".system_generated", "logs")
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(logDir, "transcript.jsonl")
	initial := strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"wait for instructions"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"wmux receive --wait 5m\""}}]}`,
	}, "\n") + "\n"
	if err := os.WriteFile(transcript, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	r := start(t, home, fake.New(), func(d *Daemon) {
		d.Adapters["antigravity"] = &antigravity.Adapter{AppDataDir: appDir}
	})
	c, _ := dial(t, home)
	var tower controller.Controller
	if err := call(t, c, "tower.create", map[string]string{"name": "agy-obs", "main_provider": "fake"}, &tower); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	svc := r.d.Service()
	ref, err := svc.Invite(ctx, tower.ID, "G", "antigravity", controller.Binding{})
	if err != nil {
		t.Fatal(err)
	}

	// Simulate wmux receive opting in with an empty queue (receive waiting).
	if _, err := svc.Receive(ctx, tower.ID, ref, convID, ""); err != nil {
		t.Fatal(err)
	}
	r.d.markAgyReceiveWaiting(ref, true)
	r.d.Notify()

	summary := func() controller.SessionSummary {
		towers, _ := svc.Towers(ctx)
		for _, tw := range towers {
			for _, s := range tw.Sessions {
				if s.SessionID == ref.SessionID {
					return s
				}
			}
		}
		return controller.SessionSummary{}
	}

	eventually(t, "receive-waiting antigravity appears idle", func() bool {
		return summary().Activity == controller.ActivityIdle
	})

	// Register a direct instruction and claim/ack it via Receive, then start the received task.
	insID, err := svc.Register(ctx, tower.ID, controller.InstructionRequest{
		Origin:    controller.OriginUserDirect,
		Target:    ref,
		Condition: controller.Immediate,
		Body:      "안티그라비티 테스트",
	})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := svc.Receive(ctx, tower.ID, ref, convID, "")
	if err != nil || rec.AttemptID == "" {
		t.Fatalf("receive claim: rec=%+v err=%v", rec, err)
	}
	if _, err := svc.Receive(ctx, tower.ID, ref, convID, rec.AttemptID); err != nil {
		t.Fatal(err)
	}
	r.d.markAgyReceiveWaiting(ref, false)
	r.d.startReceivedAntigravityTask(ctx, tower.ID, ref, rec.AttemptID)
	r.d.Notify()

	eventually(t, "acked receive marks session working", func() bool {
		return summary().Activity == controller.ActivityWorking
	})
	if snap, err := svc.Snapshot(ctx); err == nil {
		foundStarted := false
		for _, in := range snap.Instructions {
			if in.ID == insID && in.State == "started" {
				foundStarted = true
			}
		}
		if !foundStarted {
			t.Fatalf("expected instruction %s to be marked started", insID)
		}
	}

	appendLine := func(line string) {
		f, _ := os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0)
		f.WriteString(line + "\n")
		f.Close()
		r.d.Notify()
	}

	// Final reply in transcript.jsonl -> captures reply, completion_pending, and idle.
	appendLine(`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"안티그라비티 테스트"}`)
	appendLine(`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"완료했습니다!"}`)

	eventually(t, "final reply captured and completion_pending shown", func() bool {
		s := summary()
		replies, _ := svc.RecentReplies(ctx, tower.ID, ref.SessionID, 5)
		return s.Activity == controller.ActivityIdle && s.TaskState == controller.TaskCompletionPending &&
			len(replies) == 1 && replies[0].Content == "완료했습니다!"
	})

	// Direct user input + ask_question -> working then waiting_input.
	appendLine(`{"step_index":4,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"다음 작업"}`)
	eventually(t, "direct user input marks working", func() bool {
		return summary().Activity == controller.ActivityWorking
	})
	appendLine(`{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"ask_question","args":{}}]}`)
	eventually(t, "ask_question marks waiting_input", func() bool {
		s := summary()
		return s.Activity == controller.ActivityWaitingInput && s.Attention == 1
	})
}

// An open Codex approval prompt is in no rollout line (0.177.4): the screen of a working session shows it, so the
// session becomes waiting_permission and goes back to working when the prompt is gone (DC-58).
func TestCodexApprovalPromptOnScreenIsWaitingPermission(t *testing.T) {
	home := shortHome(t)
	codexHome := t.TempDir()
	thread := "0193f3a2-2222-7222-8333-444455556666"
	dir := filepath.Join(codexHome, "sessions", "2026", "12", "15")
	os.MkdirAll(dir, 0o700)
	rollout := filepath.Join(dir, "rollout-2026-12-15T00-00-00-"+thread+".jsonl")
	os.WriteFile(rollout, []byte(rolloutLine("task_started", "old")+rolloutLine("task_complete", "old")), 0o600)
	var mu sync.Mutex
	screen := "• Working (3s • esc to interrupt)\n› Ask Codex to do anything"
	setScreen := func(s string) { mu.Lock(); screen = s; mu.Unlock() }
	adapter := &codex.Adapter{Home: codexHome, Screen: func(context.Context, providers.Target) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		return screen, nil
	}}
	r := start(t, home, fake.New(), func(d *Daemon) { d.Adapters["codex"] = adapter })
	c, _ := dial(t, home)
	var tower controller.Controller
	if err := call(t, c, "tower.create", map[string]string{"name": "approval", "main_provider": "fake"}, &tower); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	svc := r.d.Service()
	ref, err := svc.Invite(ctx, tower.ID, "C", "codex", controller.Binding{NativeConversationID: thread})
	if err != nil {
		t.Fatal(err)
	}
	activity := func() controller.Activity {
		o, _, _ := svc.LatestObservation(ctx, ref)
		return o.Activity
	}
	eventually(t, "the join reads idle", func() bool { return activity() == controller.ActivityIdle })
	setScreen(codexApprovalScreen)
	time.Sleep(300 * time.Millisecond)
	if activity() != controller.ActivityIdle {
		t.Fatal("an idle session's screen was taken for an approval wait")
	}

	f, _ := os.OpenFile(rollout, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(rolloutLine("task_started", "now"))
	f.Close()
	eventually(t, "the prompt of a working session is a permission wait", func() bool {
		return activity() == controller.ActivityWaitingPermission
	})
	o, _, _ := svc.LatestObservation(ctx, ref)
	task, _, _ := svc.TaskByNativeTurn(ctx, ref, "now")
	if o.Task != task || task == "" {
		t.Fatalf("the wait is not tied to the running task: %+v want %s", o, task)
	}
	setScreen("• Working (9s • esc to interrupt)\n› Ask Codex to do anything")
	eventually(t, "the answered prompt is working again", func() bool { return activity() == controller.ActivityWorking })
	setScreen(codexApprovalScreen)
	eventually(t, "a second prompt in the same turn is seen too", func() bool {
		return activity() == controller.ActivityWaitingPermission
	})
	f, _ = os.OpenFile(rollout, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(rolloutLine("task_complete", "now"))
	f.Close()
	eventually(t, "the turn end wins over a stale prompt", func() bool { return activity() == controller.ActivityIdle })
}

// codexApprovalScreen is the bottom of the Codex 0.177.4 TUI with an approval prompt open (captured 2026-12-15).
const codexApprovalScreen = `• I’ll run the command and retry with elevated permissions if the sandbox blocks it.

    ▸ Running wmux daemon status

  Would you like to run the following command?

  Environment: local

  Reason: Allow wmux daemon status to access the Unix socket blocked by the sandbox?

  $ wmux daemon status

› 1. Yes, proceed (y)
  2. Yes, and don't ask again for commands that start with ` + "`wmux daemon status`" + ` (p)
  3. No, and tell Codex what to do differently (esc)

  Press enter to confirm or esc to cancel
`
