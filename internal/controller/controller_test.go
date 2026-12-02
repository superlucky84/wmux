package controller

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/store"
)

type fixture struct {
	t   *testing.T
	db  *store.Store
	svc *Service
	ctx context.Context
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	svc := New(db.DB())
	clock := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { clock = clock.Add(time.Millisecond); return clock }
	counter := 0
	svc.newID = func(prefix string) string { counter++; return fmt.Sprintf("%s_%03d", prefix, counter) }
	return &fixture{t: t, db: db, svc: svc, ctx: context.Background()}
}

func (f *fixture) count(query string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.db.DB().QueryRow(query, args...).Scan(&n); err != nil {
		f.t.Fatalf("%s: %v", query, err)
	}
	return n
}

func (f *fixture) tower(name string) string {
	f.t.Helper()
	c, err := f.svc.CreateController(f.ctx, Controller{Name: name, MainProvider: "fake"})
	if err != nil {
		f.t.Fatal(err)
	}
	return c.ID
}

func (f *fixture) invite(controllerID, alias string) SessionRef {
	f.t.Helper()
	ref, err := f.svc.Invite(f.ctx, controllerID, alias, "fake", Binding{TmuxServer: "srv", PaneID: "%1", PanePID: 100,
		PaneStarted: "start-1", NativeConversationID: "native-1"})
	if err != nil {
		f.t.Fatal(err)
	}
	return ref
}

func (f *fixture) pendingInstruction(controllerID string, ref SessionRef, id, state string) {
	f.t.Helper()
	if _, err := f.db.DB().Exec(`INSERT INTO instructions (instruction_id, controller_id, origin, target_session_id, target_epoch,
condition_kind, body, queue_position, state, created_at, updated_at) VALUES (?, ?, 'user_direct', ?, ?, 'immediate', '지시', 1, ?, 't', 't')`,
		id, controllerID, ref.SessionID, ref.Epoch, state); err != nil {
		f.t.Fatal(err)
	}
}

func TestAliasNamesOneLiveSessionPerTower(t *testing.T) {
	f := newFixture(t)
	auth, research := f.tower("auth"), f.tower("research")
	first := f.invite(auth, "A")
	if _, err := f.svc.Invite(f.ctx, auth, "A", "fake", Binding{}); !errors.Is(err, ErrAliasInUse) {
		t.Fatalf("duplicate alias: %v", err)
	}
	other := f.invite(research, "A")
	if first.SessionID == other.SessionID || first.Epoch != 1 || other.Epoch != 1 {
		t.Fatalf("sessions %+v %+v", first, other)
	}
	if _, err := f.svc.Invite(f.ctx, "ctl_missing", "B", "fake", Binding{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing tower: %v", err)
	}
	if n := f.count("SELECT count(*) FROM events WHERE kind = 'session.invited'"); n != 2 {
		t.Fatalf("invite events %d (a refused invite must not leave one)", n)
	}
}

func TestRejoinStartsANewEpochAndOldRequestsAreRefused(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	old := f.invite(auth, "A")
	if _, err := f.svc.Rejoin(f.ctx, auth, old.SessionID, Binding{}); !errors.Is(err, ErrAlreadyActive) {
		t.Fatalf("rejoin while active: %v", err)
	}
	if _, err := f.svc.Exclude(f.ctx, auth, old, "user"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Exclude(f.ctx, auth, old, "again"); !errors.Is(err, ErrStaleMembership) {
		t.Fatalf("second exclude: %v", err)
	}
	fresh, err := f.svc.Rejoin(f.ctx, auth, old.SessionID, Binding{TmuxServer: "srv", PaneID: "%7", PanePID: 200,
		PaneStarted: "start-2", NativeConversationID: "native-2"})
	if err != nil {
		t.Fatal(err)
	}
	if fresh.SessionID != old.SessionID || fresh.Epoch != 2 {
		t.Fatalf("rejoin ref %+v", fresh)
	}
	if err := f.svc.Verify(f.ctx, auth, old, nil); !errors.Is(err, ErrStaleMembership) {
		t.Fatalf("old epoch accepted: %v", err)
	}
	if err := f.svc.Verify(f.ctx, auth, fresh, nil); err != nil {
		t.Fatalf("new epoch refused: %v", err)
	}
}

func TestBindingChangeIsReportedNotRebound(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	ref := f.invite(auth, "A")
	same := Binding{TmuxServer: "srv", PaneID: "%1", PanePID: 100, PaneStarted: "start-1", NativeConversationID: "native-1"}
	if err := f.svc.Verify(f.ctx, auth, ref, &same); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Binding){
		"pane reused by a new process": func(b *Binding) { b.PanePID, b.PaneStarted = 101, "start-9" },
		"native conversation switched": func(b *Binding) { b.NativeConversationID = "native-other" },
		"other tmux server":            func(b *Binding) { b.TmuxServer = "srv-2" },
	} {
		observed := same
		change(&observed)
		if err := f.svc.Verify(f.ctx, auth, ref, &observed); !errors.Is(err, ErrBindingChanged) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := f.svc.Verify(f.ctx, auth, ref, &same); err != nil {
		t.Fatalf("recorded binding was changed by a mismatch: %v", err)
	}
}

func TestRequestsForAnotherTowerChangeNothing(t *testing.T) {
	f := newFixture(t)
	auth, research := f.tower("auth"), f.tower("research")
	ref := f.invite(auth, "A")
	before := f.count("SELECT count(*) FROM events")
	if _, err := f.svc.Exclude(f.ctx, research, ref, "wrong tower"); !errors.Is(err, ErrOutOfScope) {
		t.Fatalf("exclude: %v", err)
	}
	if err := f.svc.Verify(f.ctx, research, ref, nil); !errors.Is(err, ErrOutOfScope) {
		t.Fatalf("verify: %v", err)
	}
	if _, err := f.svc.Rejoin(f.ctx, research, ref.SessionID, Binding{}); !errors.Is(err, ErrOutOfScope) {
		t.Fatalf("rejoin: %v", err)
	}
	if f.count("SELECT count(*) FROM memberships WHERE state = 'active'") != 1 || f.count("SELECT count(*) FROM events") != before {
		t.Fatal("out-of-scope request changed state")
	}
}

func TestExclusionHoldsUnsentInstructionsAndRejoinDoesNotResumeThem(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	ref := f.invite(auth, "A")
	f.pendingInstruction(auth, ref, "i-registered", "registered")
	f.pendingInstruction(auth, ref, "i-condition", "waiting_condition")
	f.pendingInstruction(auth, ref, "i-accepted", "accepted")
	f.pendingInstruction(auth, ref, "i-unknown", "delivery_unknown")
	held, err := f.svc.Exclude(f.ctx, auth, ref, "user")
	if err != nil || held != 1 {
		t.Fatalf("held %d: %v", held, err)
	}
	if _, err := f.svc.Rejoin(f.ctx, auth, ref.SessionID, Binding{}); err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	rows, _ := f.db.DB().Query("SELECT instruction_id, state, target_epoch FROM instructions")
	for rows.Next() {
		var id, state string
		var epoch int
		rows.Scan(&id, &state, &epoch)
		if epoch != 1 {
			t.Fatalf("%s rebound to epoch %d", id, epoch)
		}
		states[id] = state
	}
	rows.Close()
	want := map[string]string{"i-registered": "waiting_target", "i-condition": "waiting_condition", "i-accepted": "accepted",
		"i-unknown": "delivery_unknown"}
	for id, state := range want {
		if states[id] != state {
			t.Errorf("%s = %s, want %s", id, states[id], state)
		}
	}
}

func TestConcurrentRejoinsCreateOneMembership(t *testing.T) {
	f := newFixture(t)
	f.svc.newID = randomID
	auth := f.tower("auth")
	ref := f.invite(auth, "A")
	if _, err := f.svc.Exclude(f.ctx, auth, ref, "user"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.svc.Rejoin(f.ctx, auth, ref.SessionID, Binding{})
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	ok, refused := 0, 0
	for err := range results {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrAlreadyActive):
			refused++
		default:
			t.Errorf("unexpected: %v", err)
		}
	}
	if ok != 1 || refused != 7 || f.count("SELECT count(*) FROM memberships WHERE session_id = ?", ref.SessionID) != 2 {
		t.Fatalf("ok=%d refused=%d", ok, refused)
	}
}

func TestEveryChangeAppendsOneOrderedEvent(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	ref := f.invite(auth, "A")
	f.svc.Exclude(f.ctx, auth, ref, "user")
	f.svc.Rejoin(f.ctx, auth, ref.SessionID, Binding{})
	rows, err := f.db.DB().Query("SELECT kind FROM events ORDER BY seq")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var kinds []string
	for rows.Next() {
		var kind string
		rows.Scan(&kind)
		kinds = append(kinds, kind)
	}
	want := []string{"controller.created", "session.invited", "session.excluded", "session.rejoined"}
	if fmt.Sprint(kinds) != fmt.Sprint(want) {
		t.Fatalf("events %v", kinds)
	}
}

func TestRenameSessionChecksUniquenessAndScope(t *testing.T) {
	f := newFixture(t)
	auth := f.tower("auth")
	other := f.tower("other")
	a := f.invite(auth, "A")
	b := f.invite(auth, "B")

	// Duplicate alias within the same tower is refused.
	if _, err := f.svc.RenameSession(f.ctx, auth, a.SessionID, "B"); !errors.Is(err, ErrAliasInUse) {
		t.Fatalf("duplicate rename err = %v, want ErrAliasInUse", err)
	}
	// Empty or whitespace alias is refused.
	for _, bad := range []string{"", "   ", "bad name"} {
		if _, err := f.svc.RenameSession(f.ctx, auth, a.SessionID, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid alias %q err = %v, want ErrInvalid", bad, err)
		}
	}
	// Cross-tower rename is refused.
	if _, err := f.svc.RenameSession(f.ctx, other, a.SessionID, "alpha"); !errors.Is(err, ErrOutOfScope) {
		t.Fatalf("cross-tower rename err = %v, want ErrOutOfScope", err)
	}

	// Valid rename updates alias, emits session.renamed, and frees the old alias immediately.
	old, err := f.svc.RenameSession(f.ctx, auth, a.SessionID, "백엔드")
	if err != nil || old != "A" {
		t.Fatalf("rename: old=%q err=%v", old, err)
	}
	got, err := f.svc.Alias(f.ctx, a.SessionID)
	if err != nil || got != "백엔드" {
		t.Fatalf("alias after rename = %q, err=%v", got, err)
	}
	// Renaming to the same alias is a harmless no-op.
	if old2, err := f.svc.RenameSession(f.ctx, auth, a.SessionID, "백엔드"); err != nil || old2 != "백엔드" {
		t.Fatalf("noop rename: old=%q err=%v", old2, err)
	}
	// Another session can now reuse the freed alias "A".
	if oldB, err := f.svc.RenameSession(f.ctx, auth, b.SessionID, "A"); err != nil || oldB != "B" {
		t.Fatalf("reuse freed alias: old=%q err=%v", oldB, err)
	}
	// Retired session cannot be renamed.
	if _, err := f.svc.Exclude(f.ctx, auth, a, "done"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.RetireSession(f.ctx, auth, a.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.RenameSession(f.ctx, auth, a.SessionID, "ghost"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("retired rename err = %v, want ErrNotFound", err)
	}
}

func TestTransferSessionIsAtomicAndChecksConstraints(t *testing.T) {
	f := newFixture(t)
	from := f.tower("기존탑")
	to := f.tower("새탑")
	binding := Binding{TmuxServer: "srv", PaneID: "%15", PanePID: 100, AgentPID: 200, AgentStarted: "t0", NativeConversationID: "conv-1"}
	src, err := f.svc.Invite(f.ctx, from, "worker", "codex", binding)
	if err != nil {
		t.Fatal(err)
	}
	f.invite(to, "taken")
	if _, err := f.svc.Register(f.ctx, from, InstructionRequest{Origin: "user_direct", Target: src, Condition: Immediate, Body: "대기 중 지시"}); err != nil {
		t.Fatal(err)
	}

	info, found, err := f.svc.ActivePaneDetails(f.ctx, "srv", "%15")
	if err != nil || !found || info.ControllerID != from || info.TowerName != "기존탑" || info.Alias != "worker" || info.PendingInstructions != 1 {
		t.Fatalf("ActivePaneDetails = %+v found=%v err=%v", info, found, err)
	}

	// Target alias collision must fail atomically without modifying the source tower.
	if _, err := f.svc.TransferSession(f.ctx, from, src, to, "taken", "codex", binding); !errors.Is(err, ErrAliasInUse) {
		t.Fatalf("duplicate target alias err = %v, want ErrAliasInUse", err)
	}
	if info2, found2, _ := f.svc.ActivePaneDetails(f.ctx, "srv", "%15"); !found2 || info2.ControllerID != from || info2.PendingInstructions != 1 {
		t.Fatalf("source session mutated after failed transfer: %+v found=%v", info2, found2)
	}

	// In-flight dispatching instruction must refuse transfer without modifying the source tower.
	if _, err := f.db.DB().Exec("UPDATE instructions SET state = 'dispatching' WHERE target_session_id = ?", src.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.TransferSession(f.ctx, from, src, to, "worker", "codex", binding); !errors.Is(err, ErrInvalid) {
		t.Fatalf("dispatching transfer err = %v, want ErrInvalid", err)
	}
	if _, err := f.db.DB().Exec("UPDATE instructions SET state = 'registered' WHERE target_session_id = ?", src.SessionID); err != nil {
		t.Fatal(err)
	}

	// Valid transfer excludes+retires source, cancels pending instructions, frees old alias, and binds to new tower.
	dst, err := f.svc.TransferSession(f.ctx, from, src, to, "worker", "codex", binding)
	if err != nil || dst.SessionID == "" || dst.SessionID == src.SessionID || dst.Epoch != 1 {
		t.Fatalf("TransferSession = %+v err=%v", dst, err)
	}
	info3, found3, err := f.svc.ActivePaneDetails(f.ctx, "srv", "%15")
	if err != nil || !found3 || info3.ControllerID != to || info3.TowerName != "새탑" || info3.SessionRef != dst {
		t.Fatalf("ActivePaneDetails after transfer = %+v found=%v err=%v", info3, found3, err)
	}
	if f.count("SELECT count(*) FROM instructions WHERE target_session_id = ? AND state = 'cancelled'", src.SessionID) != 1 {
		t.Fatal("pending instruction on source session was not cancelled")
	}
	// Old alias is immediately reusable in the source tower.
	if _, err := f.svc.Invite(f.ctx, from, "worker", "claude", Binding{TmuxServer: "srv", PaneID: "%99"}); err != nil {
		t.Fatalf("reusing freed alias in source tower failed: %v", err)
	}
}
