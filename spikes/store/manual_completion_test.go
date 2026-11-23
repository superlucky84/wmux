package store_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

// The fixture records user confirmation separately from the ordered completion
// reducer. A recorded confirmation cannot advance provider state or a rule.
const manualCompletionSchema = `
CREATE TABLE manual_view (singleton INTEGER PRIMARY KEY CHECK(singleton=1), revision INTEGER NOT NULL, body BLOB NOT NULL);
CREATE TABLE manual_confirmation (request_id TEXT PRIMARY KEY, revision INTEGER NOT NULL UNIQUE,
 request BLOB NOT NULL, record BLOB NOT NULL);`

type manualSelection struct {
	Revision int               `json:"revision"`
	Binding  completionBinding `json:"binding"`
	ReplyID  string            `json:"reply_id"`
	Turn     string            `json:"turn"`
	Hash     string            `json:"sha256"`
}

type manualView struct {
	Controller string          `json:"controller"`
	Operator   string          `json:"operator"`
	Selection  manualSelection `json:"selection"`
	Answer     string          `json:"answer"`
	ReplyBound bool            `json:"reply_bound"`
	Activity   string          `json:"activity"`
	Background *int            `json:"background,omitempty"`
	Crons      *int            `json:"crons,omitempty"`
}

type manualRequest struct {
	ID        string          `json:"id"`
	Selection manualSelection `json:"selection"`
}

// This value is supplied by the fixture's control interface, outside the
// request body that can also appear in provider output or quoted text.
type manualActor struct {
	Controller string `json:"controller"`
	Operator   string `json:"operator"`
	Origin     string `json:"origin"`
}

type manualConfirmation struct {
	Actor      manualActor     `json:"actor"`
	Selection  manualSelection `json:"selection"`
	Answer     string          `json:"answer"`
	Activity   string          `json:"observed_activity"`
	Background *int            `json:"observed_background,omitempty"`
	Crons      *int            `json:"observed_crons,omitempty"`
}

func currentManualView(raw []byte, revision int) (manualView, error) {
	var view manualView
	if err := json.Unmarshal(raw, &view); err != nil {
		return view, err
	}
	if view.Selection.Revision != revision || revision <= 0 {
		return view, errors.New("invalid stored view revision")
	}
	return view, nil
}

func manualRejection(view manualView, request manualRequest) string {
	if request.ID == "" {
		return "request_id_missing"
	}
	if view.Selection.Revision != request.Selection.Revision {
		return "stale_view"
	}
	if view.Selection != request.Selection {
		return "selection_changed"
	}
	binding := view.Selection.Binding
	if binding.Run == "" || binding.Native == "" || binding.Epoch <= 0 || binding.Generation <= 0 || binding.Criterion == "" {
		return "binding_unverified"
	}
	if !view.ReplyBound || view.Selection.ReplyID == "" || view.Selection.Turn == "" || view.Selection.Hash != completionHash(view.Answer) {
		return "reply_unverified"
	}
	switch view.Activity {
	case "idle", "unknown", "disconnected":
	default:
		return "activity_blocks_confirmation"
	}
	for _, count := range []*int{view.Background, view.Crons} {
		if count != nil && *count != 0 {
			return "background_or_cron_blocks_confirmation"
		}
	}
	return ""
}

func recordManualCompletion(t *testing.T, db *sql.DB, actor manualActor, request manualRequest,
	beforeCommit func() error) (string, *manualConfirmation, error) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		return "", nil, err
	}
	defer tx.Rollback()

	// Reserve the writer before checking the current view and authority. This
	// serializes the check and insert across independent SQLite connections.
	var revision int
	var viewRaw []byte
	err = tx.QueryRowContext(t.Context(), "UPDATE manual_view SET revision=revision WHERE singleton=1 RETURNING revision,body").Scan(&revision, &viewRaw)
	if err != nil {
		return "", nil, err
	}
	view, err := currentManualView(viewRaw, revision)
	if err != nil {
		return "", nil, err
	}
	if actor.Origin != "controller_user" || actor.Controller == "" || actor.Operator == "" ||
		actor.Controller != view.Controller || actor.Operator != view.Operator {
		return "unauthorized", nil, nil
	}

	requestRaw := completionJSON(t, request)
	var priorRequest, priorRecord []byte
	err = tx.QueryRowContext(t.Context(), "SELECT request,record FROM manual_confirmation WHERE request_id=?", request.ID).Scan(&priorRequest, &priorRecord)
	if err == nil {
		var prior manualConfirmation
		if err := json.Unmarshal(priorRecord, &prior); err != nil {
			return "", nil, err
		}
		if prior.Actor != actor || !bytes.Equal(priorRequest, requestRaw) {
			return "request_conflict", nil, nil
		}
		return "replayed", &prior, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", nil, err
	}
	if reason := manualRejection(view, request); reason != "" {
		return reason, nil, nil
	}
	var existing int
	if err := tx.QueryRowContext(t.Context(), "SELECT count(*) FROM manual_confirmation WHERE revision=?", revision).Scan(&existing); err != nil {
		return "", nil, err
	}
	if existing != 0 {
		return "already_confirmed", nil, nil
	}

	record := manualConfirmation{Actor: actor, Selection: view.Selection, Answer: view.Answer,
		Activity: view.Activity, Background: view.Background, Crons: view.Crons}
	if _, err := tx.ExecContext(t.Context(), "INSERT INTO manual_confirmation VALUES(?,?,?,?)",
		request.ID, revision, requestRaw, completionJSON(t, record)); err != nil {
		return "", nil, err
	}
	if beforeCommit != nil {
		if err := beforeCommit(); err != nil {
			return "", nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", nil, err
	}
	return "recorded", &record, nil
}

func initialManualView(event completionEvent) manualView {
	return manualView{Controller: "tower-A", Operator: "operator-A", Selection: manualSelection{
		Revision: 1, Binding: event.Binding, ReplyID: event.ReplyID, Turn: event.Turn, Hash: event.Hash},
		Answer: event.Text, ReplyBound: true, Activity: "unknown"}
}

func installManualView(t *testing.T, db *sql.DB, view manualView) {
	t.Helper()
	execute(t, db, manualCompletionSchema)
	execute(t, db, "INSERT INTO manual_view VALUES(1,?,?)", view.Selection.Revision, completionJSON(t, view))
}

func newManualCompletionFixture(t *testing.T) (*sql.DB, string, manualView, manualActor, manualRequest) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "manual-confirmation.sqlite")
	db := openDB(t, path)
	view := initialManualView(observationEvents()[0])
	installManualView(t, db, view)
	actor := manualActor{Controller: view.Controller, Operator: view.Operator, Origin: "controller_user"}
	return db, path, view, actor, manualRequest{ID: "request-A", Selection: view.Selection}
}

func replaceManualView(t *testing.T, db *sql.DB, view manualView) manualView {
	t.Helper()
	view.Selection.Revision++
	execute(t, db, "UPDATE manual_view SET revision=?,body=? WHERE singleton=1",
		view.Selection.Revision, completionJSON(t, view))
	return view
}

func manualCount(t *testing.T, db *sql.DB, want int) {
	t.Helper()
	var actual int
	if err := db.QueryRow("SELECT count(*) FROM manual_confirmation").Scan(&actual); err != nil || actual != want {
		t.Fatalf("confirmation count=%d, want=%d: %v", actual, want, err)
	}
}

func assertManualResult(t *testing.T, db *sql.DB, actor manualActor, request manualRequest, status string, rows int) *manualConfirmation {
	t.Helper()
	actual, record, err := recordManualCompletion(t, db, actor, request, nil)
	if err != nil || actual != status || (record != nil) != (status == "recorded" || status == "replayed") {
		t.Fatalf("result=%s record=%v err=%v, want=%s", actual, record != nil, err, status)
	}
	if record != nil && (record.Actor != actor || record.Selection != request.Selection || completionHash(record.Answer) != request.Selection.Hash) {
		t.Fatal("stored actor, selection or answer changed")
	}
	manualCount(t, db, rows)
	t.Logf("manual outcome=%s records=%d", status, rows)
	return record
}

func TestManualCompletionPreservesAnswerAndUnknownActivity(t *testing.T) {
	for _, activity := range []string{"unknown", "disconnected", "idle"} {
		t.Run(activity, func(t *testing.T) {
			db, _, view, actor, request := newManualCompletionFixture(t)
			view.Activity = activity
			view = replaceManualView(t, db, view)
			request.Selection = view.Selection
			record := assertManualResult(t, db, actor, request, "recorded", 1)
			if record.Activity != activity || record.Answer != view.Answer || record.Background != nil || record.Crons != nil {
				t.Fatal("confirmation changed the provider observation or answer")
			}
			var current []byte
			if err := db.QueryRow("SELECT body FROM manual_view WHERE singleton=1").Scan(&current); err != nil || !bytes.Equal(current, completionJSON(t, view)) {
				t.Fatalf("confirmation modified current view: %v", err)
			}
		})
	}
}

func TestManualCompletionRejectsWrongAuthorityOrSelection(t *testing.T) {
	for _, test := range []struct {
		name string
		edit func(*manualActor, *manualRequest)
		want string
	}{
		{"provider text", func(a *manualActor, _ *manualRequest) { a.Origin = "provider_output" }, "unauthorized"},
		{"quoted user text", func(a *manualActor, _ *manualRequest) { a.Origin = "quoted_user_text" }, "unauthorized"},
		{"wrong controller", func(a *manualActor, _ *manualRequest) { a.Controller = "other" }, "unauthorized"},
		{"wrong operator", func(a *manualActor, _ *manualRequest) { a.Operator = "other" }, "unauthorized"},
		{"missing request ID", func(_ *manualActor, r *manualRequest) { r.ID = "" }, "request_id_missing"},
		{"stale revision", func(_ *manualActor, r *manualRequest) { r.Selection.Revision-- }, "stale_view"},
		{"other task", func(_ *manualActor, r *manualRequest) { r.Selection.Binding.Run = "other" }, "selection_changed"},
		{"other native conversation", func(_ *manualActor, r *manualRequest) { r.Selection.Binding.Native = "other" }, "selection_changed"},
		{"other membership epoch", func(_ *manualActor, r *manualRequest) { r.Selection.Binding.Epoch++ }, "selection_changed"},
		{"other observation generation", func(_ *manualActor, r *manualRequest) { r.Selection.Binding.Generation++ }, "selection_changed"},
		{"other criterion", func(_ *manualActor, r *manualRequest) { r.Selection.Binding.Criterion = "other" }, "selection_changed"},
		{"other turn", func(_ *manualActor, r *manualRequest) { r.Selection.Turn = "other" }, "selection_changed"},
		{"other reply ID", func(_ *manualActor, r *manualRequest) { r.Selection.ReplyID = "other" }, "selection_changed"},
		{"changed reply hash", func(_ *manualActor, r *manualRequest) { r.Selection.Hash = "other" }, "selection_changed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			db, _, _, actor, request := newManualCompletionFixture(t)
			test.edit(&actor, &request)
			assertManualResult(t, db, actor, request, test.want, 0)
		})
	}
}

func TestManualCompletionHoldsKnownBlocks(t *testing.T) {
	positive, invalid := 1, -1
	for _, test := range []struct {
		name string
		edit func(*manualView)
		want string
	}{
		{"permission", func(v *manualView) { v.Activity = "waiting_permission" }, "activity_blocks_confirmation"},
		{"question", func(v *manualView) { v.Activity = "waiting_input" }, "activity_blocks_confirmation"},
		{"working", func(v *manualView) { v.Activity = "working" }, "activity_blocks_confirmation"},
		{"failed", func(v *manualView) { v.Activity = "error" }, "activity_blocks_confirmation"},
		{"cancelled", func(v *manualView) { v.Activity = "cancelled" }, "activity_blocks_confirmation"},
		{"known background while disconnected", func(v *manualView) { v.Activity, v.Background = "disconnected", &positive }, "background_or_cron_blocks_confirmation"},
		{"scheduled work remains", func(v *manualView) { v.Crons = &positive }, "background_or_cron_blocks_confirmation"},
		{"invalid background observation", func(v *manualView) { v.Background = &invalid }, "background_or_cron_blocks_confirmation"},
		{"reply no longer bound", func(v *manualView) { v.ReplyBound = false }, "reply_unverified"},
		{"stored reply body changed", func(v *manualView) { v.Answer += " altered" }, "reply_unverified"},
		{"empty completion criterion", func(v *manualView) { v.Selection.Binding.Criterion = "" }, "binding_unverified"},
	} {
		t.Run(test.name, func(t *testing.T) {
			db, _, view, actor, request := newManualCompletionFixture(t)
			test.edit(&view)
			view = replaceManualView(t, db, view)
			request.Selection = view.Selection
			assertManualResult(t, db, actor, request, test.want, 0)
		})
	}
}

func TestManualCompletionViewDriftAndRevocation(t *testing.T) {
	db, path, view, actor, request := newManualCompletionFixture(t)
	other := openDB(t, path)
	view.Activity = "waiting_permission"
	view = replaceManualView(t, other, view)
	view.Activity = "unknown"
	view = replaceManualView(t, other, view)
	assertManualResult(t, db, actor, request, "stale_view", 0)
	request.Selection = view.Selection
	view.Operator = "replacement"
	view = replaceManualView(t, other, view)
	assertManualResult(t, db, actor, request, "unauthorized", 0)
	request.Selection, actor.Operator = view.Selection, view.Operator
	assertManualResult(t, db, actor, request, "recorded", 1)
}

func TestManualCompletionReplayKeepsOriginalAfterNewAnswer(t *testing.T) {
	db, path, view, actor, request := newManualCompletionFixture(t)
	original := assertManualResult(t, db, actor, request, "recorded", 1)
	duplicate := request
	duplicate.ID = "different-request"
	assertManualResult(t, db, actor, duplicate, "already_confirmed", 1)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = openDB(t, path)
	view.Answer, view.Selection.ReplyID = "new answer", "new-id"
	view.Selection.Hash = completionHash(view.Answer)
	view = replaceManualView(t, db, view)
	conflict := request
	conflict.Selection = view.Selection
	assertManualResult(t, db, actor, conflict, "request_conflict", 1)
	replayed := assertManualResult(t, db, actor, request, "replayed", 1)
	if !bytes.Equal(completionJSON(t, original), completionJSON(t, replayed)) {
		t.Fatal("a replay returned the new answer")
	}
	view.Operator = "replacement"
	replaceManualView(t, db, view)
	assertManualResult(t, db, actor, request, "unauthorized", 1)
}

func TestManualCompletionCompetingConfirmations(t *testing.T) {
	db, path, _, actor, request := newManualCompletionFixture(t)
	other := openDB(t, path)
	secondRequest := request
	secondRequest.ID = "request-B"
	type outcome struct {
		status string
		err    error
	}
	started := make(chan struct{})
	results := make(chan outcome, 2)
	confirm := func(connection *sql.DB, submission manualRequest) {
		<-started
		status, _, err := recordManualCompletion(t, connection, actor, submission, nil)
		results <- outcome{status, err}
	}
	go confirm(db, request)
	go confirm(other, secondRequest)
	close(started)
	counts := make(map[string]int)
	for range 2 {
		result := <-results
		if result.err != nil {
			t.Fatal(result.err)
		}
		counts[result.status]++
	}
	if counts["recorded"] != 1 || counts["already_confirmed"] != 1 {
		t.Fatalf("unexpected concurrent results: %v", counts)
	}
	manualCount(t, db, 1)
	t.Log("manual outcome=recorded_once_concurrently records=1")
}

func TestManualCompletionRollbackAndRetry(t *testing.T) {
	db, path, _, actor, request := newManualCompletionFixture(t)
	injected := errors.New("injected before commit")
	_, record, err := recordManualCompletion(t, db, actor, request, func() error { return injected })
	if !errors.Is(err, injected) || record != nil {
		t.Fatalf("injected rollback not returned: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = openDB(t, path)
	manualCount(t, db, 0)
	assertManualResult(t, db, actor, request, "recorded", 1)
	assertManualResult(t, db, actor, request, "replayed", 1)
}

func TestManualCompletionCannotReleaseRuleWithoutOrderedEvidence(t *testing.T) {
	f := newCompletionFixture(t)
	events := f.events()
	view := initialManualView(events[0])
	installManualView(t, f.db, view)
	actor := manualActor{Controller: view.Controller, Operator: view.Operator, Origin: "controller_user"}
	request := manualRequest{ID: "user-confirmed", Selection: view.Selection}
	assertManualResult(t, f.db, actor, request, "recorded", 1)
	execute(t, f.db, "UPDATE completion_run SET ordered_cursor=0 WHERE id=1")
	events[1].Authority = "bound_fixture_user"
	completionIngest(t, f, events...)
	completionRecord(t, f, "needs_reconciliation", 0)
	t.Log("manual outcome=rule_held records=1")
}
