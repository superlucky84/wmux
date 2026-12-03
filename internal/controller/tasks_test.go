package controller

import (
	"errors"
	"testing"
)

func (f *fixture) observe(controllerID string, ref SessionRef, event string, activity Activity, task string, newInput bool) bool {
	f.t.Helper()
	applied, err := f.svc.RecordObservation(f.ctx, controllerID, Observation{Ref: ref, SourceEventID: event, Activity: activity,
		TaskRunID: task, Body: []byte(event + string(activity)), NewInput: newInput})
	if err != nil {
		f.t.Fatalf("observe %s: %v", event, err)
	}
	return applied
}

func (f *fixture) taskState(id string) TaskState {
	f.t.Helper()
	var state TaskState
	if err := f.db.DB().QueryRow("SELECT state FROM task_runs WHERE task_run_id = ?", id).Scan(&state); err != nil {
		f.t.Fatal(err)
	}
	return state
}

func (f *fixture) start(controllerID string, ref SessionRef) string {
	f.t.Helper()
	id, err := f.svc.StartTask(f.ctx, controllerID, ref, "turn")
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) capture(controllerID, task, reply, content string) string {
	f.t.Helper()
	id, err := f.svc.CaptureReply(f.ctx, controllerID, task, Reply{ID: reply, Content: content})
	if err != nil {
		f.t.Fatalf("capture %s: %v", reply, err)
	}
	return id
}

func TestDuplicateObservationHasOneEffectAndConflictsAreRefused(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	ref := f.invite(auth, "A")
	if !f.observe(auth, ref, "e1", ActivityIdle, "", false) {
		t.Fatal("first observation not applied")
	}
	events := f.count("SELECT count(*) FROM events")
	if f.observe(auth, ref, "e1", ActivityIdle, "", false) || f.count("SELECT count(*) FROM events") != events {
		t.Fatal("exact duplicate had an effect")
	}
	_, err := f.svc.RecordObservation(f.ctx, auth, Observation{Ref: ref, SourceEventID: "e1", Activity: ActivityWorking, Body: []byte("other")})
	if !errors.Is(err, ErrObservationConflict) {
		t.Fatalf("conflicting duplicate: %v", err)
	}
	f.svc.Exclude(f.ctx, auth, ref, "user")
	if _, err := f.svc.RecordObservation(f.ctx, auth, Observation{Ref: ref, SourceEventID: "e2", Activity: ActivityIdle}); !errors.Is(err, ErrStaleMembership) {
		t.Fatalf("observation for an ended membership: %v", err)
	}
	if f.count("SELECT count(*) FROM observations") != 1 {
		t.Fatal("refused observations were stored")
	}
}

func TestTaskFollowsActivityButIdleNeverCompletesIt(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	ref := f.invite(auth, "A")
	task := f.start(auth, ref)
	steps := []struct {
		activity Activity
		want     TaskState
	}{
		{ActivityWaitingPermission, TaskNeedsInput},
		{ActivityWorking, TaskActive},
		{ActivityIdle, TaskActive},
		{ActivityError, TaskNeedsReconciliation},
		{ActivityWorking, TaskActive},
		{ActivityDisconnected, TaskNeedsReconciliation},
	}
	for i, step := range steps {
		f.observe(auth, ref, string(rune('a'+i)), step.activity, task, false)
		if got := f.taskState(task); got != step.want {
			t.Fatalf("after %s: %s, want %s", step.activity, got, step.want)
		}
	}
}

func TestResponseEndIsNotCompletion(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	ref := f.invite(auth, "A")
	task := f.start(auth, ref)
	assertListedTask := func(want TaskState) {
		t.Helper()
		snapshot, err := f.svc.Snapshot(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got := snapshot.Towers[0].Sessions[0].TaskState; got != want {
			t.Fatalf("listed task state %q, want %q", got, want)
		}
	}
	f.observe(auth, ref, "e1", ActivityIdle, "", false)
	reply := f.capture(auth, task, "r1", "결과 답변")
	if f.taskState(task) != TaskCompletionPending {
		t.Fatalf("state after response: %s", f.taskState(task))
	}
	assertListedTask(TaskCompletionPending)
	report := Completion{Basis: BasisReport, ReplyID: reply, BackgroundClear: true}
	if err := f.svc.Complete(f.ctx, auth, task, report); !errors.Is(err, ErrCompletionEvidence) {
		t.Fatalf("completion from an idle seen before the reply: %v", err)
	}
	f.observe(auth, ref, "e2", ActivityIdle, "", false)
	if err := f.svc.Complete(f.ctx, auth, task, Completion{Basis: BasisReport, ReplyID: reply}); !errors.Is(err, ErrCompletionEvidence) {
		t.Fatalf("completion with unknown background work: %v", err)
	}
	if err := f.svc.Complete(f.ctx, auth, task, Completion{Basis: BasisReport, ReplyID: "r-other", BackgroundClear: true}); !errors.Is(err, ErrCompletionEvidence) {
		t.Fatalf("completion with a reply of another task: %v", err)
	}
	if err := f.svc.Complete(f.ctx, auth, task, report); err != nil {
		t.Fatal(err)
	}
	if f.taskState(task) != TaskCompleted {
		t.Fatal("not completed")
	}
	assertListedTask(TaskCompleted)
	if err := f.svc.SetTaskState(f.ctx, auth, task, TaskActive, "again"); !errors.Is(err, ErrTransition) {
		t.Fatalf("completed task reopened: %v", err)
	}
	if _, err := f.svc.CaptureReply(f.ctx, auth, task, Reply{ID: "r2", Content: "late"}); !errors.Is(err, ErrTransition) {
		t.Fatalf("reply captured for a completed task: %v", err)
	}
}

func TestDirectInputAfterTheReplyBlocksCompletionFromIt(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	ref := f.invite(auth, "A")
	task := f.start(auth, ref)
	reply := f.capture(auth, task, "r1", "답변")
	f.observe(auth, ref, "user-typed", ActivityWorking, "", true)
	f.observe(auth, ref, "idle", ActivityIdle, "", false)
	err := f.svc.Complete(f.ctx, auth, task, Completion{Basis: BasisReport, ReplyID: reply, BackgroundClear: true})
	if !errors.Is(err, ErrCompletionEvidence) {
		t.Fatalf("completion across new direct input: %v", err)
	}
}

func TestUserConfirmationRecordsUncertaintyButNotAKnownWait(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	ref := f.invite(auth, "A")
	task := f.start(auth, ref)
	reply := f.capture(auth, task, "r1", "답변")
	f.observe(auth, ref, "perm", ActivityWaitingPermission, "", false)
	confirm := Completion{Basis: BasisUserConfirmation, ReplyID: reply}
	if err := f.svc.Complete(f.ctx, auth, task, confirm); !errors.Is(err, ErrCompletionEvidence) {
		t.Fatalf("user confirmation during a permission prompt: %v", err)
	}
	f.observe(auth, ref, "lost", ActivityDisconnected, "", false)
	if err := f.svc.Complete(f.ctx, auth, task, confirm); err != nil {
		t.Fatal(err)
	}
	var body string
	f.db.DB().QueryRow("SELECT body FROM events WHERE kind = 'task.completed'").Scan(&body)
	if want := `"observation_uncertain":true`; !contains(body, want) {
		t.Fatalf("completion event %s lacks %s", body, want)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestReplySnapshotIsFixed(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	ref := f.invite(auth, "A")
	task := f.start(auth, ref)
	f.capture(auth, task, "r1", "원래 답변")
	if f.capture(auth, task, "r1", "원래 답변") != "r1" || f.count("SELECT count(*) FROM reply_snapshots") != 1 {
		t.Fatal("identical capture was not idempotent")
	}
	if _, err := f.svc.CaptureReply(f.ctx, auth, task, Reply{ID: "r1", Content: "바뀐 답변"}); !errors.Is(err, ErrReplyConflict) {
		t.Fatalf("changed content under the same reply: %v", err)
	}
	if _, err := f.db.DB().Exec("UPDATE reply_snapshots SET content = 'x' WHERE reply_id = 'r1'"); err == nil {
		t.Fatal("snapshot updated in place")
	}
}

func TestSnapshotUnreadReplyAndMarkSessionSeen(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	ref := f.invite(auth, "A")
	task1 := f.start(auth, ref)
	f.capture(auth, task1, "r1", "첫 번째 답변")
	f.observe(auth, ref, "obs-idle-1", ActivityIdle, "", false)

	snap, err := f.svc.Snapshot(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := snap.Towers[0].Sessions[0]
	if !got.UnreadReply || got.LastReplyID != "r1" || got.LastReplyAt == "" || snap.Towers[0].Unread != 1 {
		t.Fatalf("expected unread r1: session=%+v towerUnread=%d", got, snap.Towers[0].Unread)
	}

	// Mark seen clears UnreadReply and tower Unread count while preserving LastReplyID/LastReplyAt.
	if err := f.svc.MarkSessionSeen(f.ctx, auth, ref.SessionID, "r1"); err != nil {
		t.Fatal(err)
	}
	snap, _ = f.svc.Snapshot(f.ctx)
	got = snap.Towers[0].Sessions[0]
	if got.UnreadReply || got.LastReplyID != "r1" || snap.Towers[0].Unread != 0 {
		t.Fatalf("expected seen r1 cleared: session=%+v towerUnread=%d", got, snap.Towers[0].Unread)
	}

	// A newer reply makes the session unread again; sending a direct instruction automatically marks it seen.
	task2 := f.start(auth, ref)
	f.capture(auth, task2, "r2", "두 번째 답변")
	f.observe(auth, ref, "obs-idle-2", ActivityIdle, "", false)
	snap, _ = f.svc.Snapshot(f.ctx)
	if !snap.Towers[0].Sessions[0].UnreadReply || snap.Towers[0].Sessions[0].LastReplyID != "r2" || snap.Towers[0].Unread != 1 {
		t.Fatalf("expected unread r2: %+v", snap.Towers[0])
	}
	if _, err := f.svc.Register(f.ctx, auth, InstructionRequest{
		Origin: OriginUserDirect, Target: ref, Condition: Immediate, Body: "후속 작업",
	}); err != nil {
		t.Fatal(err)
	}
	snap, _ = f.svc.Snapshot(f.ctx)
	if snap.Towers[0].Sessions[0].UnreadReply || snap.Towers[0].Unread != 0 {
		t.Fatalf("expected direct send to mark r2 seen: %+v", snap.Towers[0])
	}
}
