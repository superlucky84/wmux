package store_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// This disposable protocol is not a native provider API or a product schema.
const dispatchFixtureSchema = `
CREATE TABLE fixture_control (id INTEGER PRIMARY KEY CHECK(id=1), paused INTEGER NOT NULL CHECK(paused IN(0,1)));
INSERT INTO fixture_control VALUES(1,0);
CREATE TABLE fixture_target (run_id TEXT PRIMARY KEY REFERENCES runs(id), native_id TEXT NOT NULL, epoch INTEGER NOT NULL);
CREATE TABLE fixture_attempt (
  run_id TEXT PRIMARY KEY REFERENCES runs(id), attempt_id TEXT UNIQUE NOT NULL,
  native_id TEXT NOT NULL, epoch INTEGER NOT NULL, payload_hash TEXT NOT NULL, receipt_id TEXT
);`

type fixtureReceipt struct {
	DispatchID  string `json:"dispatch_id"`
	AttemptID   string `json:"attempt_id"`
	NativeID    string `json:"native_id"`
	Epoch       int    `json:"epoch"`
	PayloadHash string `json:"payload_hash"`
	ReceiptID   string `json:"receipt_id,omitempty"`
	Accepted    bool   `json:"accepted"`
}

type dispatchHelperSpec struct {
	FixtureOnly   bool   `json:"fixture_only"`
	Database      string `json:"database"`
	Endpoint      string `json:"endpoint"`
	DispatchID    string `json:"dispatch_id"`
	AttemptID     string `json:"attempt_id"`
	CurrentNative string `json:"current_native"`
	CurrentEpoch  int    `json:"current_epoch"`
	Action        string `json:"action"`
	CrashAt       string `json:"crash_at"`
	ReceiptLookup bool   `json:"receipt_lookup"`
	ResultPath    string `json:"result_path"`
	GatePath      string `json:"gate_path,omitempty"`
	ReadyPath     string `json:"ready_path,omitempty"`
}

type dispatchHelperResult struct {
	Outcome string `json:"outcome"`
	State   string `json:"state"`
	Paused  bool   `json:"paused"`
}

type dispatchChild struct {
	PID      int                   `json:"pid"`
	ExitCode int                   `json:"exit_code"`
	Reaped   bool                  `json:"reaped"`
	Result   *dispatchHelperResult `json:"result,omitempty"`
}

type receiptReceiver struct {
	server      *httptest.Server
	db          *sql.DB
	expected    fixtureReceipt
	loseAck     bool
	receiptMode string
	posts       atomic.Int64
	queries     atomic.Int64
}

type dispatchFixture struct {
	root     string
	db       *sql.DB
	receiver *receiptReceiver
	spec     dispatchHelperSpec
}

func payloadDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func newDispatchFixture(t *testing.T, loseAck bool, receiptMode string) *dispatchFixture {
	t.Helper()
	root := t.TempDir()
	db := openDB(t, filepath.Join(root, "sender.sqlite"))
	execute(t, db, schema+dispatchFixtureSchema)
	execute(t, db, "INSERT INTO runs VALUES('owned-dispatch','한글 복구 fixture\nimmutable payload','queued')")
	execute(t, db, "INSERT INTO fixture_target VALUES('owned-dispatch','owned-native',1)")
	receiverDB := openDB(t, filepath.Join(root, "receiver.sqlite"))
	execute(t, receiverDB, `CREATE TABLE received (
 seq INTEGER PRIMARY KEY, dispatch_id TEXT, attempt_id TEXT, native_id TEXT, epoch INTEGER, payload_hash TEXT
);`)
	r := &receiptReceiver{db: receiverDB, loseAck: loseAck, receiptMode: receiptMode,
		expected: fixtureReceipt{DispatchID: "owned-dispatch", NativeID: "owned-native", Epoch: 1,
			PayloadHash: payloadDigest("한글 복구 fixture\nimmutable payload")}}
	r.server = httptest.NewServer(http.HandlerFunc(r.serveHTTP))
	t.Cleanup(r.server.Close)
	return &dispatchFixture{root: root, db: db, receiver: r, spec: dispatchHelperSpec{
		FixtureOnly: true, Database: filepath.Join(root, "sender.sqlite"), Endpoint: r.server.URL,
		DispatchID: "owned-dispatch", AttemptID: "owned-attempt-a", CurrentNative: "owned-native", CurrentEpoch: 1,
		Action: "dispatch", CrashAt: "none"}}
}

func decodeFixtureReceipt(reader io.Reader) (fixtureReceipt, error) {
	var result fixtureReceipt
	body, err := io.ReadAll(io.LimitReader(reader, 8193))
	if err != nil || len(body) > 8192 {
		return result, errors.New("fixture receipt unreadable or too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return result, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return result, errors.New("fixture receipt has trailing data")
	}
	return result, nil
}

func (receiver *receiptReceiver) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && r.URL.Path == "/receive" {
		receiver.posts.Add(1)
		input, err := decodeFixtureReceipt(r.Body)
		if err != nil || input.DispatchID != receiver.expected.DispatchID || input.NativeID != receiver.expected.NativeID ||
			input.Epoch != receiver.expected.Epoch || input.PayloadHash != receiver.expected.PayloadHash ||
			(input.AttemptID != "owned-attempt-a" && input.AttemptID != "owned-attempt-b") || input.Accepted || input.ReceiptID != "" {
			http.Error(w, "fixture request outside scope", http.StatusBadRequest)
			return
		}
		// No receiver deduplication: a replay would create another row and fail the tests.
		result, err := receiver.db.ExecContext(r.Context(), `INSERT INTO received(dispatch_id,attempt_id,native_id,epoch,payload_hash) VALUES(?,?,?,?,?)`,
			input.DispatchID, input.AttemptID, input.NativeID, input.Epoch, input.PayloadHash)
		if err != nil {
			http.Error(w, "fixture receiver write failed", http.StatusInternalServerError)
			return
		}
		seq, err := result.LastInsertId()
		if err != nil {
			http.Error(w, "fixture receiver receipt failed", http.StatusInternalServerError)
			return
		}
		if receiver.loseAck {
			connection, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = connection.Close()
			}
			return
		}
		input.ReceiptID, input.Accepted = fmt.Sprintf("fixture-receipt-%d", seq), true
		_ = json.NewEncoder(w).Encode(input)
		return
	}
	if r.Method != http.MethodGet || r.URL.Path != "/receipt" {
		http.Error(w, "fixture route forbidden", http.StatusNotFound)
		return
	}
	receiver.queries.Add(1)
	if receiver.receiptMode == "http_error" {
		http.Error(w, "fixture lookup unavailable", http.StatusServiceUnavailable)
		return
	}
	var receipt fixtureReceipt
	var seq, count int
	err := receiver.db.QueryRowContext(r.Context(), `SELECT count(*), min(seq), dispatch_id, attempt_id, native_id, epoch, payload_hash
 FROM received WHERE dispatch_id=? AND attempt_id=?`, r.URL.Query().Get("dispatch_id"), r.URL.Query().Get("attempt_id")).Scan(
		&count, &seq, &receipt.DispatchID, &receipt.AttemptID, &receipt.NativeID, &receipt.Epoch, &receipt.PayloadHash)
	if err != nil || count != 1 {
		http.Error(w, "fixture receipt missing or ambiguous", http.StatusNotFound)
		return
	}
	receipt.ReceiptID, receipt.Accepted = fmt.Sprintf("fixture-receipt-%d", seq), true
	switch receiver.receiptMode {
	case "wrong_dispatch":
		receipt.DispatchID = "other-dispatch"
	case "wrong_attempt":
		receipt.AttemptID = "other-attempt"
	case "wrong_native":
		receipt.NativeID = "other-native"
	case "wrong_epoch":
		receipt.Epoch++
	case "wrong_payload":
		receipt.PayloadHash = payloadDigest("other payload")
	case "missing_receipt":
		receipt.ReceiptID = ""
	case "malformed":
		_, _ = io.WriteString(w, `{"accepted":`)
		return
	}
	_ = json.NewEncoder(w).Encode(receipt)
	if receiver.receiptMode == "trailing" {
		_, _ = io.WriteString(w, "{}")
	}
}

func fixtureHTTPReceipt(t *testing.T, spec dispatchHelperSpec, method string, request fixtureReceipt) (fixtureReceipt, error) {
	t.Helper()
	parsed, err := url.Parse(spec.Endpoint)
	if err != nil || parsed.Scheme != "http" || parsed.Hostname() != "127.0.0.1" || parsed.Port() == "" ||
		parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		t.Fatal("only this fixture's loopback receiver is permitted")
	}
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("fixture redirects forbidden") }}
	var body io.Reader
	endpoint := spec.Endpoint
	if method == http.MethodPost {
		encoded, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		body, endpoint = bytes.NewReader(encoded), endpoint+"/receive"
	} else if method == http.MethodGet {
		values := url.Values{"dispatch_id": {request.DispatchID}, "attempt_id": {request.AttemptID}}
		endpoint += "/receipt?" + values.Encode()
	} else {
		t.Fatal("fixture method forbidden")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := client.Do(req) // Exactly one call, with no application retry.
	if err != nil {
		return fixtureReceipt{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fixtureReceipt{}, errors.New("fixture receipt HTTP status is not accepted")
	}
	return decodeFixtureReceipt(response.Body)
}

func receiptMatches(attempt, observed fixtureReceipt) bool {
	return observed.Accepted && observed.ReceiptID != "" && len(observed.ReceiptID) <= 128 &&
		observed.DispatchID == attempt.DispatchID && observed.AttemptID == attempt.AttemptID &&
		observed.NativeID == attempt.NativeID && observed.Epoch == attempt.Epoch && observed.PayloadHash == attempt.PayloadHash
}

func pausedFixture(t *testing.T, db *sql.DB) bool {
	t.Helper()
	var paused int
	if err := db.QueryRowContext(t.Context(), "SELECT paused FROM fixture_control WHERE id=1").Scan(&paused); err != nil {
		t.Fatal(err)
	}
	return paused == 1
}

func persistFixtureAcceptance(t *testing.T, db *sql.DB, attempt, receipt fixtureReceipt) {
	t.Helper()
	if !receiptMatches(attempt, receipt) {
		t.Fatal("unbound fixture receipt reached persistence")
	}
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	result := execute(t, tx, `UPDATE runs SET state='accepted' WHERE id=? AND state IN('dispatching','delivery_unknown')
 AND EXISTS(SELECT 1 FROM fixture_attempt WHERE run_id=runs.id AND attempt_id=? AND native_id=? AND epoch=? AND payload_hash=?)`,
		attempt.DispatchID, attempt.AttemptID, attempt.NativeID, attempt.Epoch, attempt.PayloadHash)
	count, err := result.RowsAffected()
	if err != nil || count != 1 {
		t.Fatalf("fixture receipt update count=%d err=%v", count, err)
	}
	execute(t, tx, "UPDATE fixture_attempt SET receipt_id=? WHERE run_id=?", receipt.ReceiptID, attempt.DispatchID)
	execute(t, tx, "INSERT INTO events(run_id,kind) VALUES(?,'accepted')", attempt.DispatchID)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func dispatchFixtureOnce(t *testing.T, db *sql.DB, spec dispatchHelperSpec) string {
	t.Helper()
	var native, payload string
	var epoch int
	if err := db.QueryRowContext(t.Context(), `SELECT t.native_id,t.epoch,r.prompt FROM fixture_target t JOIN runs r ON r.id=t.run_id WHERE r.id=?`,
		spec.DispatchID).Scan(&native, &epoch, &payload); err != nil {
		t.Fatal(err)
	}
	if native != spec.CurrentNative || epoch != spec.CurrentEpoch {
		return "binding_changed"
	}
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// The first transaction statement is a write; concurrent children do not promote stale read snapshots.
	result := execute(t, tx, `UPDATE runs SET state='dispatching' WHERE id=? AND state='queued'
 AND (SELECT paused FROM fixture_control WHERE id=1)=0
 AND EXISTS(SELECT 1 FROM fixture_target WHERE run_id=runs.id AND native_id=? AND epoch=?)`, spec.DispatchID, native, epoch)
	count, err := result.RowsAffected()
	if err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		_ = tx.Rollback()
		if pausedFixture(t, db) {
			return "paused"
		}
		return "not_claimed"
	}
	attempt := fixtureReceipt{DispatchID: spec.DispatchID, AttemptID: spec.AttemptID, NativeID: native, Epoch: epoch, PayloadHash: payloadDigest(payload)}
	execute(t, tx, "INSERT INTO fixture_attempt(run_id,attempt_id,native_id,epoch,payload_hash) VALUES(?,?,?,?,?)",
		attempt.DispatchID, attempt.AttemptID, attempt.NativeID, attempt.Epoch, attempt.PayloadHash)
	execute(t, tx, "INSERT INTO events(run_id,kind) VALUES(?,'claimed')", spec.DispatchID)
	if spec.CrashAt == "before_claim_commit" {
		os.Exit(17)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if spec.CrashAt == "after_claim_commit" {
		os.Exit(17)
	}
	receipt, receiptErr := fixtureHTTPReceipt(t, spec, http.MethodPost, attempt)
	if spec.CrashAt == "after_remote_commit" {
		os.Exit(17)
	}
	if receiptErr != nil || !receiptMatches(attempt, receipt) {
		execute(t, db, "UPDATE runs SET state='delivery_unknown' WHERE id=? AND state='dispatching'", spec.DispatchID)
		return "delivery_unknown"
	}
	if spec.CrashAt == "after_ack_before_accept_commit" {
		os.Exit(17)
	}
	persistFixtureAcceptance(t, db, attempt, receipt)
	if spec.CrashAt == "after_accept_commit" {
		os.Exit(17)
	}
	return "accepted"
}

func recoverFixtureOnce(t *testing.T, db *sql.DB, spec dispatchHelperSpec) string {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	execute(t, tx, "UPDATE fixture_control SET paused=1 WHERE id=1")
	execute(t, tx, "UPDATE runs SET state='delivery_unknown' WHERE id=? AND state='dispatching'", spec.DispatchID)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	state := stateOf(t, db, spec.DispatchID)
	if state != "delivery_unknown" || !spec.ReceiptLookup {
		return state
	}
	attempt := fixtureReceipt{DispatchID: spec.DispatchID}
	if err := db.QueryRowContext(t.Context(), "SELECT attempt_id,native_id,epoch,payload_hash FROM fixture_attempt WHERE run_id=?",
		spec.DispatchID).Scan(&attempt.AttemptID, &attempt.NativeID, &attempt.Epoch, &attempt.PayloadHash); err != nil {
		t.Fatal(err)
	}
	if attempt.NativeID != spec.CurrentNative || attempt.Epoch != spec.CurrentEpoch {
		return "binding_changed"
	}
	receipt, err := fixtureHTTPReceipt(t, spec, http.MethodGet, attempt)
	if err != nil || !receiptMatches(attempt, receipt) {
		return "receipt_unverified"
	}
	persistFixtureAcceptance(t, db, attempt, receipt)
	return "accepted"
}

func TestDispatchContractHelper(t *testing.T) {
	path := os.Getenv("WMUX_DISPATCH_CONTRACT_HELPER")
	if path == "" {
		t.Skip("owned child entrypoint only")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var spec dispatchHelperSpec
	if err := json.Unmarshal(body, &spec); err != nil || !spec.FixtureOnly || spec.DispatchID != "owned-dispatch" {
		t.Fatal("invalid owned dispatch helper spec")
	}
	db := openDB(t, spec.Database)
	if spec.GatePath != "" {
		if filepath.Dir(spec.ReadyPath) != filepath.Dir(spec.Database) || filepath.Dir(spec.GatePath) != filepath.Dir(spec.Database) {
			t.Fatal("fixture synchronization path out of scope")
		}
		if err := os.WriteFile(spec.ReadyPath, []byte("ready"), 0o600); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(10 * time.Second)
		for {
			if _, err := os.Stat(spec.GatePath); err == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("fixture gate not released")
			}
			time.Sleep(time.Millisecond)
		}
	}
	var outcome string
	switch spec.Action {
	case "dispatch":
		outcome = dispatchFixtureOnce(t, db, spec)
	case "recover":
		outcome = recoverFixtureOnce(t, db, spec)
	default:
		t.Fatal("fixture action forbidden")
	}
	encoded, err := json.Marshal(dispatchHelperResult{Outcome: outcome, State: stateOf(t, db, spec.DispatchID), Paused: pausedFixture(t, db)})
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(spec.ResultPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(encoded); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func startDispatchChild(t *testing.T, spec dispatchHelperSpec) (*exec.Cmd, *bytes.Buffer, string) {
	t.Helper()
	dir := t.TempDir()
	spec.ResultPath = filepath.Join(dir, "result.json")
	encoded, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "spec.json")
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDispatchContractHelper$")
	command.Env = append(os.Environ(), "WMUX_DISPATCH_CONTRACT_HELPER="+path)
	output := &bytes.Buffer{}
	command.Stdout, command.Stderr = output, output
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if command.ProcessState == nil {
			_ = command.Process.Kill()
			_ = command.Wait()
		}
	})
	return command, output, spec.ResultPath
}

func waitDispatchChild(t *testing.T, command *exec.Cmd, output *bytes.Buffer, resultPath string, expectedExit int) dispatchChild {
	t.Helper()
	err := command.Wait()
	if command.ProcessState == nil || command.ProcessState.ExitCode() != expectedExit {
		t.Fatalf("child exit: want=%d err=%v output=%s", expectedExit, err, output.String())
	}
	result := dispatchChild{PID: command.Process.Pid, ExitCode: command.ProcessState.ExitCode(), Reaped: command.ProcessState.Exited()}
	if expectedExit == 0 {
		body, err := os.ReadFile(resultPath)
		if err != nil {
			t.Fatal(err)
		}
		result.Result = &dispatchHelperResult{}
		if err := json.Unmarshal(body, result.Result); err != nil {
			t.Fatal(err)
		}
	}
	return result
}

func runDispatchChild(t *testing.T, spec dispatchHelperSpec, expectedExit int) dispatchChild {
	t.Helper()
	command, output, resultPath := startDispatchChild(t, spec)
	return waitDispatchChild(t, command, output, resultPath, expectedExit)
}

func fixtureCount(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var count int
	if err := db.QueryRowContext(t.Context(), query).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func recordDispatchEvidence(t *testing.T, f *dispatchFixture, before string, children []dispatchChild) {
	t.Helper()
	var integrity string
	if err := f.db.QueryRowContext(t.Context(), "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("sender integrity=%s err=%v", integrity, err)
	}
	if fixtureCount(t, f.db, "SELECT count(*) FROM events WHERE kind IN('started','completed')") != 0 {
		t.Fatal("acceptance became task start or logical completion")
	}
	acceptedEvents := fixtureCount(t, f.db, "SELECT count(*) FROM events WHERE kind='accepted'")
	receiptRows := fixtureCount(t, f.db, "SELECT count(*) FROM fixture_attempt WHERE receipt_id IS NOT NULL")
	state := stateOf(t, f.db, f.spec.DispatchID)
	if (state == "accepted" && (acceptedEvents != 1 || receiptRows != 1)) ||
		(state != "accepted" && (acceptedEvents != 0 || receiptRows != 0)) {
		t.Fatal("acceptance state, receipt, and event were not persisted together")
	}
	var payload string
	if err := f.db.QueryRowContext(t.Context(), "SELECT prompt FROM runs WHERE id=?", f.spec.DispatchID).Scan(&payload); err != nil ||
		payloadDigest(payload) != f.receiver.expected.PayloadHash {
		t.Fatal("recovery changed the original payload")
	}
	row := map[string]any{
		"case": t.Name(), "fixture_only": true, "temporary_root": f.root,
		"state_before_recovery": before, "state_after": stateOf(t, f.db, f.spec.DispatchID),
		"paused": pausedFixture(t, f.db), "post_requests": f.receiver.posts.Load(),
		"receiver_committed_receipts": fixtureCount(t, f.receiver.db, "SELECT count(*) FROM received"),
		"receipt_get_requests":        f.receiver.queries.Load(), "attempt_rows": fixtureCount(t, f.db, "SELECT count(*) FROM fixture_attempt"),
		"accepted_events":           acceptedEvents,
		"persisted_receipt_rows":    receiptRows,
		"claim_events":              fixtureCount(t, f.db, "SELECT count(*) FROM events WHERE kind='claimed'"),
		"payload_sha256":            payloadDigest(payload),
		"logical_completion_events": 0, "children": children, "sender_integrity": integrity,
		"provider_submissions": 0, "assistant_responses": 0, "native_provider_idempotency_verified": false,
	}
	encoded, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("WMUX_DISPATCH_RECOVERY_EVIDENCE " + string(encoded))
}

func TestDispatchRecoveryCrashBoundaries(t *testing.T) {
	cases := []struct {
		name, crash, before, after string
		loseAck, lookup            bool
		posts, attempts            int
	}{
		{"before_claim_commit", "before_claim_commit", "queued", "queued", false, false, 0, 0},
		{"after_claim_before_send", "after_claim_commit", "dispatching", "delivery_unknown", false, false, 0, 1},
		{"after_claim_lookup_has_no_receipt", "after_claim_commit", "dispatching", "delivery_unknown", false, true, 0, 1},
		{"ack_lost_no_lookup", "after_remote_commit", "dispatching", "delivery_unknown", true, false, 1, 1},
		{"ack_lost_bound_lookup", "after_remote_commit", "dispatching", "accepted", true, true, 1, 1},
		{"ack_seen_before_local_commit", "after_ack_before_accept_commit", "dispatching", "accepted", false, true, 1, 1},
		{"local_accept_committed", "after_accept_commit", "accepted", "accepted", false, false, 1, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newDispatchFixture(t, tc.loseAck, "valid")
			sender := f.spec
			sender.CrashAt = tc.crash
			children := []dispatchChild{runDispatchChild(t, sender, 17)}
			before := stateOf(t, f.db, f.spec.DispatchID)
			if before != tc.before {
				t.Fatalf("state at crash=%s want=%s", before, tc.before)
			}
			recovery := f.spec
			recovery.Action, recovery.ReceiptLookup = "recover", tc.lookup
			for range 2 {
				child := runDispatchChild(t, recovery, 0)
				children = append(children, child)
				if child.Result.State != tc.after || !child.Result.Paused {
					t.Fatalf("recovery=%+v want state=%s and paused", child.Result, tc.after)
				}
			}
			// Even an explicit new dispatch request after recovery must remain held.
			children = append(children, runDispatchChild(t, f.spec, 0))
			if f.receiver.posts.Load() != int64(tc.posts) || fixtureCount(t, f.receiver.db, "SELECT count(*) FROM received") != tc.posts ||
				fixtureCount(t, f.db, "SELECT count(*) FROM fixture_attempt") != tc.attempts || stateOf(t, f.db, f.spec.DispatchID) != tc.after {
				t.Fatal("recovery or later dispatch replayed or lost the original attempt")
			}
			if tc.after == "delivery_unknown" {
				// Resuming automation alone cannot make an unknown attempt queued again.
				execute(t, f.db, "UPDATE fixture_control SET paused=0 WHERE id=1")
				child := runDispatchChild(t, f.spec, 0)
				children = append(children, child)
				if child.Result.Outcome != "not_claimed" || f.receiver.posts.Load() != int64(tc.posts) {
					t.Fatal("unknown delivery replayed after automation resume")
				}
				children = append(children, runDispatchChild(t, recovery, 0))
			}
			recordDispatchEvidence(t, f, before, children)
		})
	}
}

func TestDispatchRecoveryRejectsUnboundReceipt(t *testing.T) {
	for _, mode := range []string{"wrong_dispatch", "wrong_attempt", "wrong_native", "wrong_epoch", "wrong_payload", "missing_receipt", "malformed", "trailing", "http_error"} {
		t.Run(mode, func(t *testing.T) {
			f := newDispatchFixture(t, true, mode)
			sender := f.spec
			sender.CrashAt = "after_remote_commit"
			children := []dispatchChild{runDispatchChild(t, sender, 17)}
			recovery := f.spec
			recovery.Action, recovery.ReceiptLookup = "recover", true
			for range 2 {
				child := runDispatchChild(t, recovery, 0)
				children = append(children, child)
				if child.Result.State != "delivery_unknown" || child.Result.Outcome != "receipt_unverified" || !child.Result.Paused {
					t.Fatalf("invalid receipt changed recovery state: %+v", child.Result)
				}
			}
			if f.receiver.posts.Load() != 1 || f.receiver.queries.Load() != 2 || fixtureCount(t, f.db, "SELECT count(*) FROM events WHERE kind='accepted'") != 0 {
				t.Fatal("unbound receipt was accepted or dispatch replayed")
			}
			recordDispatchEvidence(t, f, "dispatching", children)
		})
	}
}

func TestDispatchRecoveryRechecksTargetBinding(t *testing.T) {
	for _, changed := range []string{"native_id", "membership_epoch"} {
		t.Run(changed, func(t *testing.T) {
			f := newDispatchFixture(t, true, "valid")
			sender := f.spec
			sender.CrashAt = "after_remote_commit"
			children := []dispatchChild{runDispatchChild(t, sender, 17)}
			recovery := f.spec
			recovery.Action, recovery.ReceiptLookup = "recover", true
			if changed == "native_id" {
				recovery.CurrentNative = "replacement-native"
			} else {
				recovery.CurrentEpoch++
			}
			child := runDispatchChild(t, recovery, 0)
			children = append(children, child)
			if child.Result.State != "delivery_unknown" || child.Result.Outcome != "binding_changed" || !child.Result.Paused ||
				f.receiver.posts.Load() != 1 || f.receiver.queries.Load() != 0 {
				t.Fatal("changed target was queried, accepted, or resent")
			}
			recordDispatchEvidence(t, f, "dispatching", children)
		})
	}
}

func TestConcurrentDispatchChildrenOnlySendOnce(t *testing.T) {
	f := newDispatchFixture(t, false, "valid")
	specs := []dispatchHelperSpec{f.spec, f.spec}
	commands := make([]*exec.Cmd, 2)
	outputs := make([]*bytes.Buffer, 2)
	results := make([]string, 2)
	for index := range specs {
		specs[index].AttemptID = fmt.Sprintf("owned-attempt-%c", 'a'+index)
		specs[index].GatePath = filepath.Join(f.root, "start.gate")
		specs[index].ReadyPath = filepath.Join(f.root, fmt.Sprintf("sender-%d.ready", index))
		commands[index], outputs[index], results[index] = startDispatchChild(t, specs[index])
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, firstErr := os.Stat(specs[0].ReadyPath)
		_, secondErr := os.Stat(specs[1].ReadyPath)
		if firstErr == nil && secondErr == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("both fixture senders did not reach the claim barrier")
		}
		time.Sleep(time.Millisecond)
	}
	if err := os.WriteFile(specs[0].GatePath, []byte("start"), 0o600); err != nil {
		t.Fatal(err)
	}
	var children []dispatchChild
	var accepted int
	for index := range commands {
		child := waitDispatchChild(t, commands[index], outputs[index], results[index], 0)
		children = append(children, child)
		if child.Result.Outcome == "accepted" {
			accepted++
		} else if child.Result.Outcome != "not_claimed" {
			t.Fatalf("unexpected concurrent sender result: %+v", child.Result)
		}
	}
	if accepted != 1 || f.receiver.posts.Load() != 1 || fixtureCount(t, f.receiver.db, "SELECT count(*) FROM received") != 1 ||
		fixtureCount(t, f.db, "SELECT count(*) FROM fixture_attempt") != 1 || stateOf(t, f.db, f.spec.DispatchID) != "accepted" {
		t.Fatal("concurrent sender claims produced duplicate or missing receiver acceptance")
	}
	recovery := f.spec
	recovery.Action = "recover"
	children = append(children, runDispatchChild(t, recovery, 0))
	if !pausedFixture(t, f.db) || f.receiver.posts.Load() != 1 {
		t.Fatal("accepted concurrent dispatch replayed on restart")
	}
	recordDispatchEvidence(t, f, "accepted", children)
}

func TestFixtureReceiptParserDoesNotAcceptExtraOrOversizedData(t *testing.T) {
	valid := `{"dispatch_id":"owned","attempt_id":"a","native_id":"n","epoch":1,"payload_hash":"h","receipt_id":"r","accepted":true}`
	for _, body := range []string{valid[:len(valid)-1] + `,"unknown":true}`, valid + `{}`, strings.Repeat(" ", 8193)} {
		if _, err := decodeFixtureReceipt(strings.NewReader(body)); err == nil {
			t.Fatal("extra, trailing, or oversized receipt was accepted")
		}
	}
}
