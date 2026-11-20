package store_test

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

// Disposable normalized-event fixtures only. No native cursor, report authority,
// product schema, scheduler or dispatch capability is implied by these types.
const completionSchema = `
CREATE TABLE completion_run (id INTEGER PRIMARY KEY, binding BLOB NOT NULL, ordered_cursor INTEGER NOT NULL,
 state TEXT NOT NULL, conflict TEXT NOT NULL DEFAULT '');
CREATE TABLE completion_event (seq INTEGER PRIMARY KEY, event_id TEXT NOT NULL UNIQUE, body BLOB NOT NULL);
CREATE TABLE completion_snapshot (run_id TEXT PRIMARY KEY, body BLOB NOT NULL);
CREATE TABLE completion_rule (id TEXT PRIMARY KEY, source_run TEXT NOT NULL, target TEXT NOT NULL, instruction TEXT NOT NULL);
CREATE TABLE completion_material (rule_id TEXT PRIMARY KEY REFERENCES completion_rule(id),
 run_id TEXT NOT NULL REFERENCES completion_snapshot(run_id), body BLOB NOT NULL, state TEXT NOT NULL);
CREATE TABLE fixture_latest_answer (id INTEGER PRIMARY KEY, body TEXT NOT NULL);`

type completionBinding struct {
	Run        string `json:"run"`
	Native     string `json:"native"`
	Epoch      int    `json:"epoch"`
	Generation int    `json:"generation"`
	Criterion  string `json:"criterion"`
}

type completionEvent struct {
	Binding    completionBinding `json:"binding"`
	Seq        int               `json:"seq"`
	ID         string            `json:"id"`
	Kind       string            `json:"kind"`
	ReplyID    string            `json:"reply_id,omitempty"`
	Turn       string            `json:"turn,omitempty"`
	Hash       string            `json:"hash,omitempty"`
	Text       string            `json:"text,omitempty"`
	Authority  string            `json:"authority,omitempty"`
	Verified   bool              `json:"verified,omitempty"`
	Activity   string            `json:"activity,omitempty"`
	Background *int              `json:"background,omitempty"`
	Crons      *int              `json:"crons,omitempty"`
}

type completionSnapshot struct {
	Binding completionBinding `json:"binding"`
	ReplyID string            `json:"reply_id"`
	Turn    string            `json:"turn"`
	Hash    string            `json:"hash"`
	Text    string            `json:"text"`
	Report  string            `json:"report"`
}

type completionMaterial struct {
	Snapshot    completionSnapshot `json:"snapshot"`
	Target      string             `json:"target"`
	Instruction string             `json:"instruction"`
}

type completionFixture struct {
	db      *sql.DB
	path    string
	binding completionBinding
	checks  map[string]any
}

func completionHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func completionJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func newCompletionFixture(t *testing.T) *completionFixture {
	t.Helper()
	f := &completionFixture{path: filepath.Join(t.TempDir(), "completion.sqlite"),
		binding: completionBinding{Run: "task-A", Native: "native-A", Epoch: 3, Generation: 7, Criterion: "explicit-result-A"}}
	f.db = openDB(t, f.path)
	f.checks = make(map[string]any)
	execute(t, f.db, completionSchema)
	execute(t, f.db, "INSERT INTO completion_run(id,binding,ordered_cursor,state) VALUES(1,?,1,'active')", completionJSON(t, f.binding))
	execute(t, f.db, "INSERT INTO completion_rule VALUES('rule-A',?,'target-C/epoch-4','이 결과로 회귀 검증을 작성해줘')", f.binding.Run)
	execute(t, f.db, "INSERT INTO fixture_latest_answer VALUES(1,'이전 작업의 답변')")
	return f
}

func (f *completionFixture) reopen(t *testing.T) {
	t.Helper()
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	f.db = openDB(t, f.path)
}

func (f *completionFixture) events() []completionEvent {
	zero := 0
	base := completionEvent{Binding: f.binding, ReplyID: "answer-A", Turn: "turn-A", Hash: completionHash("작업 A 결과\n한글·줄바꿈\t원문 그대로")}
	result := make([]completionEvent, 4)
	for i := range result {
		result[i] = base
		result[i].Seq, result[i].ID = i+1, fmt.Sprintf("event-A-%d", i+1)
	}
	result[0].Kind, result[0].Text = "response", "작업 A 결과\n한글·줄바꿈\t원문 그대로"
	result[1].Kind, result[1].Authority, result[1].Verified = "report", "bound_fixture_report", true
	result[2].Kind, result[2].Activity = "activity", "idle"
	result[3].Kind, result[3].Background, result[3].Crons = "background", &zero, &zero
	return result
}

func completionHold(t *testing.T, tx *sql.Tx, reason string) {
	t.Helper()
	execute(t, tx, "UPDATE completion_run SET state='needs_reconciliation',conflict=? WHERE id=1", reason)
	execute(t, tx, "UPDATE completion_material SET state='held'")
}

func completionSameReply(a, b completionEvent) bool {
	return a.ReplyID != "" && a.Turn != "" && a.Hash != "" &&
		a.ReplyID == b.ReplyID && a.Turn == b.Turn && a.Hash == b.Hash
}

func completionReduce(events []completionEvent, ordered bool) (string, *completionSnapshot) {
	if !ordered {
		return "needs_reconciliation", nil
	}
	var response, report, activity, background *completionEvent
	barrier := 0
	for i := range events {
		e := &events[i]
		if e.Seq != i+1 {
			return "needs_reconciliation", nil
		}
		switch e.Kind {
		case "response":
			if e.ReplyID == "" || e.Turn == "" || e.Hash != completionHash(e.Text) {
				return "needs_reconciliation", nil
			}
			response = e
		case "report":
			if !e.Verified || (e.Authority != "bound_fixture_report" && e.Authority != "bound_fixture_user") {
				return "needs_reconciliation", nil
			}
			report = e
		case "activity":
			activity = e
			if e.Activity != "idle" {
				barrier = e.Seq
			}
		case "background":
			background = e
			if e.Background == nil || e.Crons == nil || *e.Background != 0 || *e.Crons != 0 {
				barrier = e.Seq
			}
		case "accepted", "stop": // Acceptance and a native Stop are observations, not completion reports.
		default:
			return "needs_reconciliation", nil
		}
	}
	if activity != nil {
		switch activity.Activity {
		case "waiting_input", "waiting_permission":
			return "needs_input", nil
		case "error":
			return "failed", nil
		case "cancelled":
			return "cancelled", nil
		case "working":
			return "active", nil
		case "idle":
		default:
			return "needs_reconciliation", nil
		}
	}
	if response == nil {
		if report != nil {
			return "completion_pending", nil
		}
		return "active", nil
	}
	if report == nil {
		return "response_ready", nil
	}
	if !completionSameReply(*response, *report) {
		return "needs_reconciliation", nil
	}
	if activity == nil || background == nil {
		return "completion_pending", nil
	}
	if !completionSameReply(*response, *activity) || !completionSameReply(*response, *background) ||
		background.Background == nil || background.Crons == nil || *background.Background < 0 || *background.Crons < 0 {
		return "needs_reconciliation", nil
	}
	if *background.Background > 0 || *background.Crons > 0 || report.Seq <= response.Seq ||
		report.Seq <= barrier || activity.Seq <= report.Seq || background.Seq <= report.Seq {
		return "completion_pending", nil
	}
	return "completed", &completionSnapshot{Binding: response.Binding, ReplyID: response.ReplyID,
		Turn: response.Turn, Hash: response.Hash, Text: response.Text, Report: report.ID}
}

func (f *completionFixture) ingest(t *testing.T, event completionEvent, failAt string) (string, error) {
	t.Helper()
	tx, err := f.db.BeginTx(t.Context(), nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var bindingRaw []byte
	var binding completionBinding
	var ordered int
	var conflict string
	if err := tx.QueryRow("SELECT binding,ordered_cursor,conflict FROM completion_run WHERE id=1").Scan(&bindingRaw, &ordered, &conflict); err != nil {
		return "", err
	}
	if err := json.Unmarshal(bindingRaw, &binding); err != nil {
		return "", err
	}
	if event.Binding != binding {
		return "binding_changed", nil
	}
	if event.Seq <= 0 || event.ID == "" {
		completionHold(t, tx, "invalid_envelope")
		return "held", tx.Commit()
	}
	raw := completionJSON(t, event)
	rows, err := tx.Query("SELECT body FROM completion_event WHERE seq=? OR event_id=?", event.Seq, event.ID)
	if err != nil {
		return "", err
	}
	matches, exact := 0, false
	for rows.Next() {
		var previous []byte
		if err := rows.Scan(&previous); err != nil {
			_ = rows.Close()
			return "", err
		}
		matches++
		exact = bytes.Equal(previous, raw)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return "", err
	}
	_ = rows.Close()
	if matches == 1 && exact {
		return "duplicate", nil
	}
	if matches != 0 {
		completionHold(t, tx, "conflicting_event_identity")
		return "held", tx.Commit()
	}
	var frozen int
	if err := tx.QueryRow("SELECT count(*) FROM completion_snapshot").Scan(&frozen); err != nil {
		return "", err
	}
	if frozen != 0 {
		completionHold(t, tx, "late_event_after_completion")
		return "held", tx.Commit()
	}
	execute(t, tx, "INSERT INTO completion_event VALUES(?,?,?)", event.Seq, event.ID, raw)
	if conflict != "" {
		return "held", tx.Commit()
	}
	rows, err = tx.Query("SELECT body FROM completion_event ORDER BY seq")
	if err != nil {
		return "", err
	}
	var events []completionEvent
	for rows.Next() {
		var body []byte
		var item completionEvent
		if err := rows.Scan(&body); err != nil {
			_ = rows.Close()
			return "", err
		}
		if err := json.Unmarshal(body, &item); err != nil {
			_ = rows.Close()
			return "", err
		}
		if item.Binding != binding {
			_ = rows.Close()
			completionHold(t, tx, "stored_binding_changed")
			return "held", tx.Commit()
		}
		events = append(events, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return "", err
	}
	_ = rows.Close()
	state, snapshot := completionReduce(events, ordered == 1)
	execute(t, tx, "UPDATE completion_run SET state=? WHERE id=1", state)
	if snapshot != nil {
		if failAt == "after_state" {
			return "", errors.New("injected_after_state")
		}
		execute(t, tx, "INSERT INTO completion_snapshot VALUES(?,?)", binding.Run, completionJSON(t, snapshot))
		if failAt == "after_snapshot" {
			return "", errors.New("injected_after_snapshot")
		}
		var rule, target, instruction string
		if err := tx.QueryRow("SELECT id,target,instruction FROM completion_rule WHERE source_run=?", binding.Run).Scan(&rule, &target, &instruction); err != nil {
			return "", err
		}
		material := completionMaterial{Snapshot: *snapshot, Target: target, Instruction: instruction}
		execute(t, tx, "INSERT INTO completion_material VALUES(?,?,?,'waiting_target')", rule, binding.Run, completionJSON(t, material))
		if failAt == "after_material" {
			return "", errors.New("injected_after_material")
		}
	}
	return state, tx.Commit()
}

func completionIngest(t *testing.T, f *completionFixture, events ...completionEvent) {
	t.Helper()
	for _, event := range events {
		if _, err := f.ingest(t, event, ""); err != nil {
			t.Fatal(err)
		}
	}
}

func completionState(t *testing.T, f *completionFixture) string {
	t.Helper()
	var state string
	if err := f.db.QueryRow("SELECT state FROM completion_run WHERE id=1").Scan(&state); err != nil {
		t.Fatal(err)
	}
	return state
}

func completionCount(t *testing.T, f *completionFixture, table string) int {
	t.Helper()
	allowed := map[string]bool{"completion_event": true, "completion_snapshot": true, "completion_material": true}
	if !allowed[table] {
		t.Fatal("not a completion fixture table")
	}
	var count int
	if err := f.db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func completionRecord(t *testing.T, f *completionFixture, expected string, snapshots int) {
	t.Helper()
	state := completionState(t, f)
	if state != expected || completionCount(t, f, "completion_snapshot") != snapshots || completionCount(t, f, "completion_material") != snapshots {
		t.Fatalf("state=%s want=%s snapshot/material count want=%d", state, expected, snapshots)
	}
	var materialState, snapshotHash, reportID string
	if snapshots != 0 {
		var snapshotRaw, materialRaw []byte
		if err := f.db.QueryRow("SELECT body FROM completion_snapshot").Scan(&snapshotRaw); err != nil {
			t.Fatal(err)
		}
		if err := f.db.QueryRow("SELECT body,state FROM completion_material").Scan(&materialRaw, &materialState); err != nil {
			t.Fatal(err)
		}
		var snapshot completionSnapshot
		var material completionMaterial
		if err := json.Unmarshal(snapshotRaw, &snapshot); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(materialRaw, &material); err != nil {
			t.Fatal(err)
		}
		if material.Snapshot != snapshot || snapshot.Binding != f.binding || snapshot.ReplyID != "answer-A" || snapshot.Turn != "turn-A" ||
			snapshot.Hash != completionHash(snapshot.Text) || snapshot.Text != f.events()[0].Text ||
			material.Target != "target-C/epoch-4" || material.Instruction != "이 결과로 회귀 검증을 작성해줘" {
			t.Fatal("snapshot/source binding, original answer or rule material changed")
		}
		if (state == "completed" && materialState != "waiting_target") || (state != "completed" && materialState != "held") {
			t.Fatal("unresolved material was not held")
		}
		snapshotHash, reportID = snapshot.Hash, snapshot.Report
	}
	var integrity string
	if err := f.db.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatal("completion fixture integrity check failed")
	}
	fact := map[string]any{"case": t.Name(), "fixture_only": true, "state": state,
		"event_rows": completionCount(t, f, "completion_event"), "snapshot_rows": snapshots, "material_rows": snapshots,
		"material_state": materialState, "snapshot_sha256": snapshotHash, "report_event_id": reportID,
		"provider_submissions": 0, "assistant_responses": 0, "dispatches": 0,
		"native_completion_authority_verified": false, "native_ordered_cursor_verified": false,
		"temporary_root": filepath.Dir(f.path), "sqlite_integrity": integrity, "checks": f.checks}
	t.Log("WMUX_COMPLETION_CONTRACT_EVIDENCE " + string(completionJSON(t, fact)))
}

func TestCompletionContractArrivalPermutations(t *testing.T) {
	var permutations func([]int, []int)
	permutations = func(prefix, rest []int) {
		if len(rest) != 0 {
			for i, value := range rest {
				next := append([]int(nil), prefix...)
				remaining := append([]int(nil), rest[:i]...)
				remaining = append(remaining, rest[i+1:]...)
				permutations(append(next, value), remaining)
			}
			return
		}
		t.Run(fmt.Sprintf("order_%d%d%d%d", prefix[0]+1, prefix[1]+1, prefix[2]+1, prefix[3]+1), func(t *testing.T) {
			f := newCompletionFixture(t)
			events := f.events()
			for position, index := range prefix {
				completionIngest(t, f, events[index])
				if outcome, err := f.ingest(t, events[index], ""); err != nil || outcome != "duplicate" {
					t.Fatalf("exact duplicate not recognized: %s %v", outcome, err)
				}
				if position < 3 && (completionState(t, f) == "completed" || completionCount(t, f, "completion_material") != 0) {
					t.Fatal("material released before every bound observation arrived")
				}
				if position == 1 {
					f.reopen(t)
				}
			}
			f.reopen(t)
			completionIngest(t, f, events...)
			if completionCount(t, f, "completion_event") != 4 {
				t.Fatal("duplicates created event rows")
			}
			f.checks["arrival_order"] = prefix
			f.checks["no_material_until_all_four_observations"] = true
			f.checks["duplicate_events_have_one_effect"] = true
			f.checks["reopened_partial_and_completed_db"] = true
			completionRecord(t, f, "completed", 1)
		})
	}
	permutations(nil, []int{0, 1, 2, 3})
}

func TestCompletionContractExplicitUserEvidence(t *testing.T) {
	f := newCompletionFixture(t)
	events := f.events()
	events[1].Authority = "bound_fixture_user"
	completionIngest(t, f, events...)
	f.checks["user_authority_is_fixture_only_not_native_authentication"] = true
	completionRecord(t, f, "completed", 1)
}

func TestCompletionContractInsufficientOrBlockedEvidence(t *testing.T) {
	type negativeCase struct {
		name, want string
		change     func([]completionEvent) []completionEvent
	}
	cases := []negativeCase{
		{"response_only", "response_ready", func(e []completionEvent) []completionEvent { return e[:1] }},
		{"accepted_and_stop_are_not_reports", "response_ready", func(e []completionEvent) []completionEvent {
			e[1].Kind = "accepted"
			stop := e[1]
			stop.ID, stop.Seq, stop.Kind = "stop-5", 5, "stop"
			return append(e, stop)
		}},
		{"completion_word_is_not_report", "response_ready", func(e []completionEvent) []completionEvent {
			e[0].Text = "모든 작업이 완료되었습니다"
			for i := range e {
				e[i].Hash = completionHash(e[0].Text)
			}
			e[1].Kind = "stop"
			return e
		}},
		{"report_without_response", "completion_pending", func(e []completionEvent) []completionEvent {
			e = e[1:]
			for i := range e {
				e[i].Seq = i + 1
			}
			return e
		}},
		{"missing_sequence", "needs_reconciliation", func(e []completionEvent) []completionEvent { return []completionEvent{e[0], e[2], e[3]} }},
		{"wrong_report_reply", "needs_reconciliation", func(e []completionEvent) []completionEvent { e[1].ReplyID = "answer-B"; return e }},
		{"wrong_report_turn", "needs_reconciliation", func(e []completionEvent) []completionEvent { e[1].Turn = "turn-B"; return e }},
		{"wrong_report_hash", "needs_reconciliation", func(e []completionEvent) []completionEvent { e[1].Hash = completionHash("other"); return e }},
		{"unverified_report", "needs_reconciliation", func(e []completionEvent) []completionEvent { e[1].Verified = false; return e }},
		{"unknown_report_authority", "needs_reconciliation", func(e []completionEvent) []completionEvent { e[1].Authority = "assistant_prose"; return e }},
		{"response_hash_mismatch", "needs_reconciliation", func(e []completionEvent) []completionEvent { e[0].Text += " changed"; return e }},
		{"stale_status_before_report", "completion_pending", func(e []completionEvent) []completionEvent {
			e = []completionEvent{e[0], e[2], e[3], e[1]}
			for i := range e {
				e[i].Seq = i + 1
			}
			return e
		}},
		{"activity_missing", "completion_pending", func(e []completionEvent) []completionEvent { e[2].Kind = "stop"; return e }},
		{"background_missing", "completion_pending", func(e []completionEvent) []completionEvent { e[3].Kind = "stop"; return e }},
		{"background_unknown", "needs_reconciliation", func(e []completionEvent) []completionEvent { e[3].Background = nil; return e }},
		{"cron_unknown", "needs_reconciliation", func(e []completionEvent) []completionEvent { e[3].Crons = nil; return e }},
		{"negative_background", "needs_reconciliation", func(e []completionEvent) []completionEvent { n := -1; e[3].Background = &n; return e }},
		{"pending_background", "completion_pending", func(e []completionEvent) []completionEvent { n := 1; e[3].Background = &n; return e }},
		{"pending_cron", "completion_pending", func(e []completionEvent) []completionEvent { n := 1; e[3].Crons = &n; return e }},
		{"activity_for_other_reply", "needs_reconciliation", func(e []completionEvent) []completionEvent { e[2].ReplyID = "answer-B"; return e }},
		{"background_for_other_turn", "needs_reconciliation", func(e []completionEvent) []completionEvent { e[3].Turn = "turn-B"; return e }},
	}
	for _, state := range []struct{ activity, want string }{
		{"working", "active"}, {"waiting_input", "needs_input"}, {"waiting_permission", "needs_input"},
		{"error", "failed"}, {"cancelled", "cancelled"}, {"unknown", "needs_reconciliation"},
		{"disconnected", "needs_reconciliation"}, {"exited", "needs_reconciliation"},
	} {
		cases = append(cases, negativeCase{"activity_" + state.activity, state.want, func(e []completionEvent) []completionEvent {
			e[2].Activity = state.activity
			return e
		}})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newCompletionFixture(t)
			completionIngest(t, f, tc.change(f.events())...)
			f.reopen(t)
			f.checks["blocked_material_absent_after_reopen"] = true
			completionRecord(t, f, tc.want, 0)
		})
	}
}

func TestCompletionContractRequiresOrderedCursor(t *testing.T) {
	f := newCompletionFixture(t)
	execute(t, f.db, "UPDATE completion_run SET ordered_cursor=0")
	completionIngest(t, f, f.events()...)
	f.checks["absent_native_cursor_not_assumed_ordered"] = true
	completionRecord(t, f, "needs_reconciliation", 0)
}

func TestCompletionContractRejectsOtherBinding(t *testing.T) {
	for _, field := range []string{"task", "native", "epoch", "generation", "criterion"} {
		t.Run(field, func(t *testing.T) {
			f := newCompletionFixture(t)
			events := f.events()
			completionIngest(t, f, events[0])
			changed := events[1]
			switch field {
			case "task":
				changed.Binding.Run = "task-B"
			case "native":
				changed.Binding.Native = "native-B"
			case "epoch":
				changed.Binding.Epoch++
			case "generation":
				changed.Binding.Generation++
			case "criterion":
				changed.Binding.Criterion = "other-criterion"
			}
			if outcome, err := f.ingest(t, changed, ""); err != nil || outcome != "binding_changed" {
				t.Fatalf("different binding accepted: %s %v", outcome, err)
			}
			if completionCount(t, f, "completion_event") != 1 {
				t.Fatal("rejected event entered current task")
			}
			f.checks["different_binding_rejected_without_event_row"] = true
			completionRecord(t, f, "response_ready", 0)
		})
	}
}

func TestCompletionContractStoredBindingCannotRevive(t *testing.T) {
	for _, field := range []string{"native", "epoch", "generation"} {
		t.Run(field, func(t *testing.T) {
			f := newCompletionFixture(t)
			events := f.events()
			completionIngest(t, f, events[0])
			current := f.binding
			switch field {
			case "native":
				current.Native = "native-replacement"
			case "epoch":
				current.Epoch++
			case "generation":
				current.Generation++
			}
			execute(t, f.db, "UPDATE completion_run SET binding=?", completionJSON(t, current))
			f.reopen(t)
			if outcome, err := f.ingest(t, events[1], ""); err != nil || outcome != "binding_changed" {
				t.Fatal("old binding revived")
			}
			events[1].Binding = current
			completionIngest(t, f, events[1])
			f.checks["stored_old_response_not_reused_for_new_binding"] = true
			completionRecord(t, f, "needs_reconciliation", 0)
		})
	}
}

func TestCompletionContractConflictingEventHeld(t *testing.T) {
	for _, phase := range []string{"before_completion", "after_completion"} {
		for _, identity := range []string{"same_id", "same_sequence"} {
			t.Run(phase+"/"+identity, func(t *testing.T) {
				f := newCompletionFixture(t)
				events := f.events()
				completionIngest(t, f, events[0])
				snapshots := 0
				if phase == "after_completion" {
					completionIngest(t, f, events[1:]...)
					snapshots = 1
				}
				conflicting := events[0]
				if identity == "same_id" {
					conflicting.Seq = 5
				} else {
					conflicting.ID = "different-event"
				}
				conflicting.Text = "置換を許可しない"
				conflicting.Hash = completionHash(conflicting.Text)
				completionIngest(t, f, conflicting)
				f.reopen(t)
				completionIngest(t, f, events...)
				f.checks["conflict_not_cleared_by_duplicate_replay_or_reopen"] = true
				completionRecord(t, f, "needs_reconciliation", snapshots)
			})
		}
	}
}

func TestCompletionContractFreshReportAfterBlockingState(t *testing.T) {
	f := newCompletionFixture(t)
	events := f.events()
	events[2].Activity = "waiting_permission"
	completionIngest(t, f, events...)
	if completionState(t, f) != "needs_input" {
		t.Fatal("permission wait did not block")
	}
	idle := f.events()[2]
	idle.Seq, idle.ID = 5, "fresh-idle-5"
	completionIngest(t, f, idle)
	if completionState(t, f) == "completed" || completionCount(t, f, "completion_material") != 0 {
		t.Fatal("old report revived when wait screen disappeared")
	}
	fresh := f.events()[1:]
	for i := range fresh {
		fresh[i].Seq, fresh[i].ID = i+6, fmt.Sprintf("fresh-event-%d", i+6)
	}
	completionIngest(t, f, fresh...)
	f.checks["clearing_wait_alone_did_not_release_material"] = true
	f.checks["fresh_bound_report_and_following_observations_required"] = true
	completionRecord(t, f, "completed", 1)
}

func TestCompletionContractSnapshotDoesNotReadLatestAnswer(t *testing.T) {
	for _, lateSameTask := range []bool{false, true} {
		t.Run(fmt.Sprintf("late_same_task_%t", lateSameTask), func(t *testing.T) {
			f := newCompletionFixture(t)
			completionIngest(t, f, f.events()...)
			var before []byte
			if err := f.db.QueryRow("SELECT body FROM completion_material").Scan(&before); err != nil {
				t.Fatal(err)
			}
			execute(t, f.db, "UPDATE fixture_latest_answer SET body='작업 B의 새 답변으로 대체 금지'")
			other := f.events()[0]
			other.Binding.Run, other.ID, other.Seq = "task-B", "answer-event-B", 5
			if outcome, err := f.ingest(t, other, ""); err != nil || outcome != "binding_changed" {
				t.Fatal("other task accepted")
			}
			want := "completed"
			if lateSameTask {
				other.Binding = f.binding
				other.ReplyID, other.Turn, other.Text = "answer-late", "turn-late", "늦게 도착한 다른 답변"
				other.Hash = completionHash(other.Text)
				completionIngest(t, f, other)
				want = "needs_reconciliation"
			}
			f.reopen(t)
			var after []byte
			if err := f.db.QueryRow("SELECT body FROM completion_material").Scan(&after); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Fatal("frozen material body changed")
			}
			f.checks["frozen_material_bytes_unchanged_after_latest_answer_and_reopen"] = true
			completionRecord(t, f, want, 1)
		})
	}
}

func TestCompletionContractAtomicRollbackAndReopen(t *testing.T) {
	for _, failpoint := range []string{"after_state", "after_snapshot", "after_material"} {
		t.Run(failpoint, func(t *testing.T) {
			f := newCompletionFixture(t)
			events := f.events()
			completionIngest(t, f, events[:3]...)
			if _, err := f.ingest(t, events[3], failpoint); err == nil || err.Error() != "injected_"+failpoint {
				t.Fatalf("expected exact injected failure, got %v", err)
			}
			f.reopen(t)
			if completionState(t, f) != "completion_pending" || completionCount(t, f, "completion_event") != 3 ||
				completionCount(t, f, "completion_snapshot") != 0 || completionCount(t, f, "completion_material") != 0 {
				t.Fatal("partial completion/event/snapshot/material survived failed transaction")
			}
			completionIngest(t, f, events[3])
			f.reopen(t)
			completionIngest(t, f, events...)
			f.checks["rollback_failpoint"] = failpoint
			f.checks["partial_completion_event_snapshot_material_absent_after_reopen"] = true
			f.checks["incoming_fixture_event_replayed_once_no_provider_retry"] = true
			completionRecord(t, f, "completed", 1)
		})
	}
}
