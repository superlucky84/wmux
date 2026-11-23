package store_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

// This journal belongs to the fixture. Its ordered cursor and record window
// are prerequisites of the recovery algorithm, not provider capabilities.
const observationSchema = `
CREATE TABLE observation_head (singleton INTEGER PRIMARY KEY CHECK (singleton=1), binding BLOB NOT NULL, cursor INTEGER NOT NULL);
CREATE TABLE observation_log (seq INTEGER PRIMARY KEY, event_id TEXT NOT NULL UNIQUE, body BLOB NOT NULL);`

type observationWindow struct {
	binding completionBinding
	after   int
	through int
	events  []completionEvent
}

type observationProjection struct {
	state      string
	through    int
	completion *completionSnapshot
	reason     string
}

func appendObservation(t *testing.T, db *sql.DB, event completionEvent, beforeCommit func() error) error {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if event.Seq <= 0 || event.ID == "" {
		return errors.New("invalid observation envelope")
	}
	result, err := tx.ExecContext(t.Context(), `UPDATE observation_head SET cursor=?
		WHERE singleton=1 AND cursor=? AND binding=?`, event.Seq, event.Seq-1, completionJSON(t, event.Binding))
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return errors.New("observation binding or cursor changed")
	}
	if _, err := tx.ExecContext(t.Context(), "INSERT INTO observation_log VALUES(?,?,?)",
		event.Seq, event.ID, completionJSON(t, event)); err != nil {
		return err
	}
	if beforeCommit != nil {
		if err := beforeCommit(); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func readObservationWindow(t *testing.T, db *sql.DB, after int, afterHead func()) observationWindow {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	window := observationWindow{after: after}
	var binding []byte
	if err := tx.QueryRowContext(t.Context(), "SELECT binding,cursor FROM observation_head WHERE singleton=1").Scan(&binding, &window.through); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(binding, &window.binding); err != nil {
		t.Fatal(err)
	}
	if afterHead != nil {
		afterHead()
	}
	rows, err := tx.QueryContext(t.Context(), "SELECT seq,event_id,body FROM observation_log WHERE seq>? AND seq<=? ORDER BY seq", after, window.through)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var event completionEvent
		var raw []byte
		var seq int
		var id string
		if err := rows.Scan(&seq, &id, &raw); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &event); err != nil {
			t.Fatal(err)
		}
		if event.Seq != seq || event.ID != id {
			t.Fatal("fixture journal index and event envelope diverged")
		}
		window.events = append(window.events, event)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return window
}

func reconcileObservation(t *testing.T, binding completionBinding, snapshot, replay observationWindow, previouslySeen []completionEvent) observationProjection {
	t.Helper()
	hold := func(reason string) observationProjection {
		return observationProjection{state: "needs_reconciliation", reason: reason}
	}
	if snapshot.binding != binding || replay.binding != binding {
		return hold("window_binding_changed")
	}
	if snapshot.after != 0 || snapshot.through < 0 || replay.after != snapshot.through || replay.through < replay.after {
		return hold("window_cursor_mismatch")
	}
	if len(snapshot.events) != snapshot.through || len(replay.events) != replay.through-replay.after {
		return hold("window_gap")
	}
	events := make([]completionEvent, 0, replay.through)
	events = append(events, snapshot.events...)
	events = append(events, replay.events...)
	byID := make(map[string]bool, len(events))
	for i, event := range events {
		if event.Binding != binding {
			return hold("event_binding_changed")
		}
		if event.Seq != i+1 {
			return hold("window_sequence_mismatch")
		}
		if event.ID == "" || byID[event.ID] {
			return hold("event_identity_conflict")
		}
		byID[event.ID] = true
	}
	for _, seen := range previouslySeen {
		if seen.Binding != binding {
			return hold("observed_binding_changed")
		}
		if seen.Seq <= 0 || seen.ID == "" {
			return hold("observed_event_invalid")
		}
		if seen.Seq > replay.through {
			return hold("observed_after_replay")
		}
		if !bytes.Equal(completionJSON(t, seen), completionJSON(t, events[seen.Seq-1])) {
			return hold("observed_event_conflict")
		}
	}
	state, completion := completionReduce(events, true)
	if state == "needs_reconciliation" {
		return hold("completion_evidence_conflict")
	}
	return observationProjection{state: state, through: replay.through, completion: completion}
}

func observationEvents() []completionEvent {
	f := completionFixture{binding: completionBinding{Run: "task-observed", Native: "native-observed", Epoch: 3,
		Generation: 7, Criterion: "explicit-result"}}
	return f.events()
}

func observationEvent(seed completionEvent, seq int, kind string) completionEvent {
	seed.Seq, seed.ID, seed.Kind = seq, fmt.Sprintf("event-observed-%d", seq), kind
	return seed
}

func observationDB(t *testing.T, binding completionBinding) (writer *sql.DB, path string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "observation.sqlite")
	writer = openDB(t, path)
	execute(t, writer, observationSchema)
	execute(t, writer, "INSERT INTO observation_head VALUES(1,?,0)", completionJSON(t, binding))
	return writer, path
}

func appendObservations(t *testing.T, db *sql.DB, events ...completionEvent) {
	t.Helper()
	for _, event := range events {
		if err := appendObservation(t, db, event, nil); err != nil {
			t.Fatal(err)
		}
	}
}

func assertObservation(t *testing.T, got observationProjection, state, reason string, through int) {
	t.Helper()
	if got.state != state || got.reason != reason || got.through != through || (got.completion != nil) != (state == "completed") {
		t.Fatalf("projection state=%s reason=%s through=%d completion=%v, want %s/%s/%d",
			got.state, got.reason, got.through, got.completion != nil, state, reason, through)
	}
	if got.completion != nil && (got.completion.Text != observationEvents()[0].Text ||
		got.completion.Hash != completionHash(got.completion.Text) || got.completion.ReplyID != "answer-A") {
		t.Fatal("recovered completion must retain the original reply")
	}
	t.Logf("observation state=%s reason=%s through=%d completion=%t", state, reason, through, got.completion != nil)
}

func TestObservationRecoverySnapshotAndReplay(t *testing.T) {
	events := observationEvents()
	binding := events[0].Binding
	writer, path := observationDB(t, binding)
	reader := openDB(t, path)
	appendObservations(t, writer, events[0])
	lastSeen := readObservationWindow(t, reader, 0, nil)
	snapshot := readObservationWindow(t, reader, 0, func() {
		appendObservations(t, writer, events[1], events[2])
	})
	if snapshot.through != 1 || len(snapshot.events) != 1 {
		t.Fatalf("snapshot changed during committed write: through=%d count=%d", snapshot.through, len(snapshot.events))
	}
	replay := readObservationWindow(t, reader, snapshot.through, func() {
		appendObservations(t, writer, events[3])
	})
	if replay.through != 3 || len(replay.events) != 2 {
		t.Fatalf("replay cut changed during committed write: through=%d count=%d", replay.through, len(replay.events))
	}
	observed := append(lastSeen.events, events[3], events[2], events[2])
	assertObservation(t, reconcileObservation(t, binding, snapshot, replay, observed), "needs_reconciliation", "observed_after_replay", 0)
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openDB(t, path)
	recovered := readObservationWindow(t, reopened, snapshot.through, nil)
	projection := reconcileObservation(t, binding, snapshot, recovered, observed)
	assertObservation(t, projection, "completed", "", 4)
	if projection.completion.Report != events[1].ID {
		t.Fatal("the missed explicit report must be the completion evidence")
	}
	repeated := reconcileObservation(t, binding, snapshot, recovered, append(observed, events...))
	if !bytes.Equal(completionJSON(t, repeated.completion), completionJSON(t, projection.completion)) {
		t.Fatal("overlapping observations changed the recovered completion")
	}
	assertObservation(t, repeated, "completed", "", 4)
}

func TestObservationRecoveryWriterRollback(t *testing.T) {
	events := observationEvents()
	binding := events[0].Binding
	writer, path := observationDB(t, binding)
	reader := openDB(t, path)
	appendObservations(t, writer, events[0])
	injected := errors.New("before commit")
	err := appendObservation(t, writer, events[1], func() error {
		seen := readObservationWindow(t, reader, 0, nil)
		if seen.through != 1 || len(seen.events) != 1 {
			t.Fatal("reader saw provisional event or cursor")
		}
		return injected
	})
	if !errors.Is(err, injected) {
		t.Fatalf("injected rollback did not fire: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	writer = openDB(t, path)
	snapshot := readObservationWindow(t, reader, 0, nil)
	if snapshot.through != 1 || len(snapshot.events) != 1 {
		t.Fatal("rolled back event or cursor survived reopen")
	}
	if err := appendObservation(t, writer, events[2], nil); err == nil {
		t.Fatal("producer accepted a sequence gap")
	}
	wrongBinding := events[1]
	wrongBinding.Binding.Epoch++
	if err := appendObservation(t, writer, wrongBinding, nil); err == nil {
		t.Fatal("producer accepted another membership epoch")
	}
	appendObservations(t, writer, events[1:]...)
	assertObservation(t, reconcileObservation(t, binding, snapshot, readObservationWindow(t, reader, 1, nil), nil), "completed", "", 4)
}

func TestObservationRecoveryRetentionDuringSnapshot(t *testing.T) {
	events := observationEvents()
	binding := events[0].Binding
	writer, path := observationDB(t, binding)
	reader := openDB(t, path)
	appendObservations(t, writer, events...)
	pinned := readObservationWindow(t, reader, 0, func() {
		// Simulate a retained watermark with one already-pruned record.
		execute(t, writer, "DELETE FROM observation_log WHERE seq=2")
	})
	if pinned.through != 4 || len(pinned.events) != 4 || pinned.events[1].ID != events[1].ID {
		t.Fatal("open read did not retain its committed view during pruning")
	}
	fresh := readObservationWindow(t, reader, 0, nil)
	if fresh.through != pinned.through || len(fresh.events) != 3 {
		t.Fatal("later snapshot did not observe pruning at the same watermark")
	}
	replay := readObservationWindow(t, reader, fresh.through, nil)
	assertObservation(t, reconcileObservation(t, binding, fresh, replay, pinned.events), "needs_reconciliation", "window_gap", 0)
}

func TestObservationRecoveryCompletionAfterReconnect(t *testing.T) {
	base := observationEvents()
	binding := base[0].Binding
	waiting := observationEvent(base[2], 5, "activity")
	waiting.Activity = "waiting_permission"
	idle := observationEvent(base[2], 6, "activity")
	busy := observationEvent(base[3], 5, "background")
	count := 1
	busy.Background = &count
	checkpoint := observationWindow{binding: binding, through: 4, events: base}
	for _, test := range []struct {
		name  string
		tail  []completionEvent
		state string
	}{
		{"no new events", nil, "completed"},
		{"missed permission request", []completionEvent{waiting}, "needs_input"},
		{"idle again after missed permission", []completionEvent{waiting, idle, observationEvent(base[3], 7, "background")}, "completion_pending"},
		{"missed background start and end", []completionEvent{busy, idle, observationEvent(base[3], 7, "background")}, "completion_pending"},
		{"fresh report with later state", []completionEvent{waiting, idle, observationEvent(base[1], 7, "report"),
			observationEvent(base[2], 8, "activity"), observationEvent(base[3], 9, "background")}, "completed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			tail := observationWindow{binding: binding, after: 4, through: 4 + len(test.tail), events: test.tail}
			projection := reconcileObservation(t, binding, checkpoint, tail, nil)
			assertObservation(t, projection, test.state, "", tail.through)
			if len(test.tail) == 5 && (projection.completion == nil || projection.completion.Report != test.tail[2].ID) {
				t.Fatal("recovery resurrected an earlier completion report")
			}
		})
	}
}

func TestObservationRecoveryRejectsUntrustedWindows(t *testing.T) {
	type mutation func(snapshot, replay *observationWindow, live *[]completionEvent)
	for _, test := range []struct {
		name   string
		edit   mutation
		reason string
	}{
		{"wrong native session binding", func(a, _ *observationWindow, _ *[]completionEvent) { a.binding.Native = "other" }, "window_binding_changed"},
		{"changed observation generation in replay", func(_, b *observationWindow, _ *[]completionEvent) { b.binding.Generation++ }, "window_binding_changed"},
		{"missing snapshot prefix", func(a, _ *observationWindow, _ *[]completionEvent) { a.after = 1 }, "window_cursor_mismatch"},
		{"replay starts after a gap", func(_, b *observationWindow, _ *[]completionEvent) { b.after++ }, "window_cursor_mismatch"},
		{"replay overlaps snapshot cut", func(_, b *observationWindow, _ *[]completionEvent) { b.after-- }, "window_cursor_mismatch"},
		{"replay head rolls back", func(_, b *observationWindow, _ *[]completionEvent) { b.through = b.after - 1 }, "window_cursor_mismatch"},
		{"snapshot record missing", func(a, _ *observationWindow, _ *[]completionEvent) { a.events = nil }, "window_gap"},
		{"replay record missing", func(_, b *observationWindow, _ *[]completionEvent) { b.events = b.events[1:] }, "window_gap"},
		{"replay sequence has a hole", func(_, b *observationWindow, _ *[]completionEvent) { b.events[0].Seq++ }, "window_sequence_mismatch"},
		{"durable rows out of order", func(_, b *observationWindow, _ *[]completionEvent) {
			b.events[0], b.events[1] = b.events[1], b.events[0]
		}, "window_sequence_mismatch"},
		{"duplicate durable event ID", func(a, b *observationWindow, _ *[]completionEvent) { b.events[0].ID = a.events[0].ID }, "event_identity_conflict"},
		{"empty durable event ID", func(_, b *observationWindow, _ *[]completionEvent) { b.events[0].ID = "" }, "event_identity_conflict"},
		{"event from another epoch", func(_, b *observationWindow, _ *[]completionEvent) { b.events[0].Binding.Epoch++ }, "event_binding_changed"},
		{"live event from another task", func(_, _ *observationWindow, live *[]completionEvent) { (*live)[0].Binding.Run = "other" }, "observed_binding_changed"},
		{"live sequence missing", func(_, _ *observationWindow, live *[]completionEvent) { (*live)[0].Seq = 0 }, "observed_event_invalid"},
		{"stable snapshot remains behind known history", func(_, b *observationWindow, _ *[]completionEvent) { b.events = b.events[:1]; b.through = 3 }, "observed_after_replay"},
		{"live event ID changed at same sequence", func(_, _ *observationWindow, live *[]completionEvent) { (*live)[0].ID = "other" }, "observed_event_conflict"},
		{"same live ID and sequence with different body", func(_, _ *observationWindow, live *[]completionEvent) { (*live)[0].Hash = "other" }, "observed_event_conflict"},
		{"ordered history contains unverified authority", func(a, _ *observationWindow, _ *[]completionEvent) { a.events[1].Verified = false }, "completion_evidence_conflict"},
		{"ordered history contains corrupt reply", func(a, _ *observationWindow, _ *[]completionEvent) { a.events[0].Hash = "other" }, "completion_evidence_conflict"},
	} {
		t.Run(test.name, func(t *testing.T) {
			seed := observationEvents()
			binding := seed[0].Binding
			a := observationWindow{binding: binding, through: 2, events: seed[:2]}
			b := observationWindow{binding: binding, after: 2, through: 4, events: seed[2:]}
			live := []completionEvent{seed[3]}
			test.edit(&a, &b, &live)
			assertObservation(t, reconcileObservation(t, binding, a, b, live), "needs_reconciliation", test.reason, 0)
		})
	}
}
