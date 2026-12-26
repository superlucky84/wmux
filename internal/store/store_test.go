//go:build unix

package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func openTemp(t *testing.T) (*Store, string) {
	t.Helper()
	home := filepath.Join(t.TempDir(), "state")
	s, err := Open(context.Background(), home)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s, home
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func TestResolveHomePrefersAbsoluteEnvironmentValue(t *testing.T) {
	config := func() (string, error) { return "/config", nil }
	if got, _ := ResolveHome("", config); got != "/config/wmux" {
		t.Fatalf("default home = %q", got)
	}
	if got, _ := ResolveHome("/tmp/x/../wmux-home", config); got != "/tmp/wmux-home" {
		t.Fatalf("env home = %q", got)
	}
	if _, err := ResolveHome("relative/home", config); err == nil {
		t.Fatal("relative WMUX_HOME accepted")
	}
	if _, err := ResolveHome("", func() (string, error) { return "", errors.New("no home") }); err == nil {
		t.Fatal("missing config directory accepted")
	}
}

func TestOpenCreatesPrivateStateAndAppliesSchema(t *testing.T) {
	s, home := openTemp(t)
	if got := mode(t, home); got != 0o700 {
		t.Fatalf("state directory mode %04o", got)
	}
	if _, err := s.DB().Exec("INSERT INTO controllers (controller_id, name, created_at) VALUES ('c1', '탑', 'now')"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{DatabaseName, DatabaseName + "-wal", DatabaseName + "-shm"} {
		if got := mode(t, filepath.Join(home, name)); got != 0o600 {
			t.Fatalf("%s mode %04o", name, got)
		}
	}
	version, err := s.Version(context.Background())
	if err != nil || version != SupportedVersion() || version < 1 {
		t.Fatalf("version %d (supported %d): %v", version, SupportedVersion(), err)
	}
}

func TestReopenKeepsDataAndAppliesEachMigrationOnce(t *testing.T) {
	s, home := openTemp(t)
	if _, err := s.DB().Exec("INSERT INTO controllers (controller_id, name, created_at) VALUES ('c1', '탑', 'now')"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	again, err := Open(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	var controllers, applied int
	again.DB().QueryRow("SELECT count(*) FROM controllers").Scan(&controllers)
	again.DB().QueryRow("SELECT count(*) FROM schema_migrations").Scan(&applied)
	if controllers != 1 || applied != SupportedVersion() {
		t.Fatalf("controllers=%d applied=%d", controllers, applied)
	}
}

func TestNewerSchemaIsRefusedWithoutWriting(t *testing.T) {
	s, home := openTemp(t)
	if _, err := s.DB().Exec("INSERT INTO schema_migrations (version, name, applied_at) VALUES (99, 'future', 'now')"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	before, _ := os.ReadFile(filepath.Join(home, DatabaseName))
	if _, err := Open(context.Background(), home); !errors.Is(err, ErrSchemaTooNew) {
		t.Fatalf("newer schema: %v", err)
	}
	after, _ := os.ReadFile(filepath.Join(home, DatabaseName))
	if string(before) != string(after) {
		t.Fatal("refused database was modified")
	}
}

func TestUnsafeStatePathsAreRefused(t *testing.T) {
	root := t.TempDir()
	open := filepath.Join(root, "open")
	if err := os.Mkdir(open, 0o755); err != nil {
		t.Fatal(err)
	}
	os.Chmod(open, 0o755)
	real := filepath.Join(root, "real")
	os.Mkdir(real, 0o700)
	link := filepath.Join(root, "link")
	os.Symlink(real, link)
	loose := filepath.Join(root, "loose")
	os.Mkdir(loose, 0o700)
	os.WriteFile(filepath.Join(loose, DatabaseName), nil, 0o600)
	os.Chmod(filepath.Join(loose, DatabaseName), 0o644)
	linkedDB := filepath.Join(root, "linkeddb")
	os.Mkdir(linkedDB, 0o700)
	os.WriteFile(filepath.Join(root, "elsewhere.sqlite"), nil, 0o600)
	os.Symlink(filepath.Join(root, "elsewhere.sqlite"), filepath.Join(linkedDB, DatabaseName))
	for name, home := range map[string]string{"group-readable": open, "symlinked dir": link, "loose db": loose,
		"symlinked db": linkedDB} {
		s, err := Open(context.Background(), home)
		if err == nil {
			s.Close()
			t.Errorf("%s: opened", name)
		} else if !errors.Is(err, ErrUnsafePath) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := mode(t, open); got != 0o755 {
		t.Fatalf("existing permissions were changed to %04o", got)
	}
}

func seed(t *testing.T, s *Store) {
	t.Helper()
	for _, statement := range []string{
		"INSERT INTO controllers (controller_id, name, created_at) VALUES ('c1', 'auth', 't')",
		"INSERT INTO sessions (session_id, controller_id, alias, provider, created_at) VALUES ('s1', 'c1', 'A', 'fake', 't')",
		"INSERT INTO memberships (session_id, epoch, state, joined_at) VALUES ('s1', 1, 'active', 't')",
		"INSERT INTO instructions (instruction_id, controller_id, origin, target_session_id, target_epoch, condition_kind, body, queue_position, state, created_at, updated_at) VALUES ('i1', 'c1', 'user_direct', 's1', 1, 'immediate', '한글 지시', 1, 'registered', 't', 't')",
	} {
		if _, err := s.DB().Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
}

func attempt(id, state, receipt, finished string) string {
	quote := func(v string) string {
		if v == "" {
			return "NULL"
		}
		return "'" + v + "'"
	}
	return "INSERT INTO dispatch_attempts (attempt_id, instruction_id, instruction_revision, membership_epoch, payload_sha256, method, state, receipt_id, started_at, finished_at) VALUES ('" +
		id + "', 'i1', 1, 1, '" + strings.Repeat("a", 64) + "', 'fake', '" + state + "', " + quote(receipt) + ", 't', " + quote(finished) + ")"
}

func TestSchemaConstraintsBackTheStateRules(t *testing.T) {
	s, _ := openTemp(t)
	seed(t, s)
	rejected := map[string]string{
		"unknown task state":         "INSERT INTO task_runs (task_run_id, session_id, membership_epoch, state, created_at, updated_at) VALUES ('r', 's1', 1, 'done', 't', 't')",
		"completed without basis":    "INSERT INTO task_runs (task_run_id, session_id, membership_epoch, state, created_at, updated_at) VALUES ('r', 's1', 1, 'completed', 't', 't')",
		"membership epoch missing":   "INSERT INTO task_runs (task_run_id, session_id, membership_epoch, state, created_at, updated_at) VALUES ('r', 's1', 2, 'active', 't', 't')",
		"second active membership":   "INSERT INTO memberships (session_id, epoch, state, joined_at) VALUES ('s1', 2, 'active', 't')",
		"excluded without end":       "INSERT INTO memberships (session_id, epoch, state, joined_at) VALUES ('s1', 2, 'excluded', 't')",
		"live alias reused":          "INSERT INTO sessions (session_id, controller_id, alias, provider, created_at) VALUES ('s2', 'c1', 'A', 'fake', 't')",
		"unknown provider":           "INSERT INTO sessions (session_id, controller_id, alias, provider, created_at) VALUES ('s2', 'c1', 'B', 'other', 't')",
		"conditional without source": "INSERT INTO instructions (instruction_id, controller_id, origin, target_session_id, target_epoch, condition_kind, body, queue_position, state, created_at, updated_at) VALUES ('i2', 'c1', 'user_rule', 's1', 1, 'after_task_completion', 'x', 2, 'registered', 't', 't')",
		"origin outside the list":    "INSERT INTO instructions (instruction_id, controller_id, origin, target_session_id, target_epoch, condition_kind, body, queue_position, state, created_at, updated_at) VALUES ('i2', 'c1', 'user', 's1', 1, 'immediate', 'x', 2, 'registered', 't', 't')",
		"accepted without receipt":   attempt("a1", "accepted", "", "t"),
		"settled without finish":     attempt("a1", "not_sent", "", ""),
		"event body not JSON":        "INSERT INTO events (kind, body, created_at) VALUES ('x', 'not json', 't')",
		"duplicate observation":      "", // filled below
	}
	if _, err := s.DB().Exec("INSERT INTO observations (session_id, membership_epoch, generation, source_event_id, activity, body_sha256, observed_at) VALUES ('s1', 1, 1, 'e1', 'idle', '" + strings.Repeat("b", 64) + "', 't')"); err != nil {
		t.Fatal(err)
	}
	rejected["duplicate observation"] = "INSERT INTO observations (session_id, membership_epoch, generation, source_event_id, activity, body_sha256, observed_at) VALUES ('s1', 1, 2, 'e1', 'working', '" + strings.Repeat("c", 64) + "', 't')"
	for name, statement := range rejected {
		if _, err := s.DB().Exec(statement); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestOnlyNotSentLeavesAnInstructionFreeForAnotherAttempt(t *testing.T) {
	s, _ := openTemp(t)
	seed(t, s)
	mustExec := func(statement string) {
		t.Helper()
		if _, err := s.DB().Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	mustExec(attempt("a1", "not_sent", "", "t"))
	mustExec(attempt("a2", "dispatching", "", ""))
	if _, err := s.DB().Exec(attempt("a3", "dispatching", "", "")); err == nil {
		t.Fatal("second in-flight attempt accepted")
	}
	mustExec("UPDATE dispatch_attempts SET state = 'delivery_unknown', finished_at = 't' WHERE attempt_id = 'a2'")
	if _, err := s.DB().Exec(attempt("a3", "dispatching", "", "")); err == nil {
		t.Fatal("new attempt accepted while the previous outcome is unknown")
	}
	mustExec("UPDATE dispatch_attempts SET state = 'accepted', receipt_id = 'r1' WHERE attempt_id = 'a2'")
	if _, err := s.DB().Exec(attempt("a3", "dispatching", "", "")); err == nil {
		t.Fatal("new attempt accepted after acceptance")
	}
}

func TestEventSequenceIsNeverReused(t *testing.T) {
	s, _ := openTemp(t)
	insert := func() int64 {
		result, err := s.DB().Exec("INSERT INTO events (kind, body, created_at) VALUES ('x', '{}', 't')")
		if err != nil {
			t.Fatal(err)
		}
		id, _ := result.LastInsertId()
		return id
	}
	first, second := insert(), insert()
	s.DB().Exec("DELETE FROM events WHERE seq = ?", second)
	if third := insert(); third <= second || second <= first {
		t.Fatalf("sequence %d, %d, %d", first, second, third)
	}
}

func TestVersionOneDatabaseIsUpgradedInPlace(t *testing.T) {
	home := filepath.Join(t.TempDir(), "state")
	if err := EnsurePrivateDir(home); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, DatabaseName)
	if err := EnsurePrivateFile(path); err != nil {
		t.Fatal(err)
	}
	v1, err := schemaFiles.ReadFile("schema/0001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY CHECK (version > 0), name TEXT NOT NULL, applied_at TEXT NOT NULL)",
		string(v1),
		"INSERT INTO schema_migrations VALUES (1, '0001_init.sql', 'then')",
		"INSERT INTO controllers (controller_id, name, created_at) VALUES ('c1', 'auth', 't')",
		"INSERT INTO sessions (session_id, controller_id, alias, provider, created_at) VALUES ('s1', 'c1', 'A', 'fake', 't')",
		"INSERT INTO memberships (session_id, epoch, state, pane_id, joined_at) VALUES ('s1', 1, 'active', '%1', 't')",
		"INSERT INTO instructions (instruction_id,controller_id,origin,target_session_id,target_epoch,condition_kind,body,queue_position,state,created_at,updated_at) VALUES ('old','c1','user_direct','s1',1,'immediate','기존 지시',1,'registered','t','t')",
	} {
		if _, err := raw.Exec(statement); err != nil {
			t.Fatalf("%.40s: %v", statement, err)
		}
	}
	raw.Close()
	s, err := Open(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v, _ := s.Version(context.Background()); v != SupportedVersion() || v < 2 {
		t.Fatalf("version %d", v)
	}
	var pane string
	var agent sql.NullInt64
	if err := s.DB().QueryRow("SELECT pane_id, agent_pid FROM memberships WHERE session_id = 's1'").Scan(&pane, &agent); err != nil {
		t.Fatal(err)
	}
	if pane != "%1" || agent.Valid {
		t.Fatalf("upgraded row pane=%s agent=%v", pane, agent)
	}
	var oldBody string
	if err := s.DB().QueryRow("SELECT body FROM instructions WHERE instruction_id='old' AND handoff IS NULL AND attachment_count=0 AND state='registered'").Scan(&oldBody); err != nil || oldBody != "기존 지시" {
		t.Fatal(oldBody, err)
	}
	// The update kept a private, consistent copy of the version-1 database (DESIGN 14.1).
	backups, _ := filepath.Glob(filepath.Join(home, "backups", "wmux-v1-*.sqlite"))
	if len(backups) != 1 {
		t.Fatalf("backups %v", backups)
	}
	if info, err := os.Stat(backups[0]); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("backup mode %v %v", info, err)
	}
	old, err := sql.Open("sqlite", "file:"+backups[0]+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	var version int
	var alias string
	if err := old.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&version); err != nil || version != 1 {
		t.Fatalf("backup version %d %v", version, err)
	}
	if err := old.QueryRow("SELECT alias FROM sessions WHERE session_id = 's1'").Scan(&alias); err != nil || alias != "A" {
		t.Fatalf("backup data %q %v", alias, err)
	}
	// Opening again changes nothing and makes no new copy.
	s.Close()
	again, err := Open(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	again.Close()
	if backups, _ := filepath.Glob(filepath.Join(home, "backups", "*.sqlite")); len(backups) != 1 {
		t.Fatalf("a current database was backed up again: %v", backups)
	}
}

// The recent order (0017) replaces the session_sort column: chosen orders stay and only the new value is added.
func TestSessionSortKeepsItsValueWhenRecentIsAdded(t *testing.T) {
	ctx := context.Background()
	home := filepath.Join(t.TempDir(), "state")
	if err := EnsurePrivateDir(home); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, DatabaseName)
	if err := EnsurePrivateFile(path); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	list, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY CHECK (version > 0), name TEXT NOT NULL, applied_at TEXT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	old := &Store{db: raw}
	for _, m := range list[:16] {
		if err := old.apply(ctx, m); err != nil {
			t.Fatalf("%s: %v", m.name, err)
		}
	}
	for _, statement := range []string{
		"INSERT INTO controllers (controller_id, name, created_at, session_sort) VALUES ('c1', '탑', 't', 'project'), ('c2', '탑2', 't', 'manual')",
		"INSERT INTO sessions (session_id, controller_id, alias, provider, created_at) VALUES ('s1', 'c1', 'A', 'fake', 't')",
	} {
		if _, err := raw.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	raw.Close()
	s, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for id, want := range map[string]string{"c1": "project", "c2": "manual"} {
		var got string
		if err := s.DB().QueryRow("SELECT session_sort FROM controllers WHERE controller_id = ?", id).Scan(&got); err != nil || got != want {
			t.Fatalf("%s: %q, want %q (%v)", id, got, want, err)
		}
	}
	if _, err := s.DB().Exec("UPDATE controllers SET session_sort = 'recent' WHERE controller_id = 'c1'"); err != nil {
		t.Fatalf("recent refused: %v", err)
	}
	if _, err := s.DB().Exec("UPDATE controllers SET session_sort = 'nope' WHERE controller_id = 'c1'"); err == nil {
		t.Fatal("an unknown order was accepted")
	}
	if _, err := s.DB().Exec("INSERT INTO controllers (controller_id, name, created_at) VALUES ('c3', '탑3', 't')"); err != nil {
		t.Fatal(err)
	}
	var fresh, orphans string
	s.DB().QueryRow("SELECT session_sort FROM controllers WHERE controller_id = 'c3'").Scan(&fresh)
	if err := s.DB().QueryRow("PRAGMA foreign_key_check").Scan(&orphans); fresh != "created" || !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("default %q, foreign keys %v %v", fresh, orphans, err)
	}
}

func TestAutoRelayMigrationDefaultsAndConstraints(t *testing.T) {
	s, _ := openTemp(t)
	if _, err := s.DB().Exec("INSERT INTO controllers (controller_id, name, created_at) VALUES ('c1', '탑', 't')"); err != nil {
		t.Fatal(err)
	}
	var autoRelay, threshold, drainSec, maxHops, maxDur, maxFail, autoLaunch, autoPromote, promoteSec int
	var orderJSON, launchJSON, halted string
	err := s.DB().QueryRow(`SELECT auto_relay, relay_threshold_pct, relay_drain_timeout_sec, relay_order,
relay_max_hops, relay_max_duration_min, relay_max_failures, relay_halted_reason,
relay_auto_launch, relay_launch_providers, auto_promote, auto_promote_after_sec
FROM controllers WHERE controller_id = 'c1'`).Scan(
		&autoRelay, &threshold, &drainSec, &orderJSON,
		&maxHops, &maxDur, &maxFail, &halted,
		&autoLaunch, &launchJSON, &autoPromote, &promoteSec,
	)
	if err != nil {
		t.Fatal(err)
	}
	if autoRelay != 0 || threshold != 5 || drainSec != 45 || orderJSON != "[]" ||
		maxHops != 5 || maxDur != 180 || maxFail != 3 || halted != "" ||
		autoLaunch != 0 || launchJSON != "[]" || autoPromote != 0 || promoteSec != 30 {
		t.Fatalf("unexpected defaults: %d %d %d %s %d %d %d %q %d %s %d %d",
			autoRelay, threshold, drainSec, orderJSON, maxHops, maxDur, maxFail, halted, autoLaunch, launchJSON, autoPromote, promoteSec)
	}
	if _, err := s.DB().Exec("UPDATE controllers SET relay_threshold_pct = 99 WHERE controller_id = 'c1'"); err == nil {
		t.Fatal("out-of-range relay_threshold_pct accepted")
	}
	if _, err := s.DB().Exec(`INSERT INTO relay_runs (
relay_id, controller_id, root_instruction_id, source_instruction_id, source_session_id,
trigger_kind, trigger_key, state, hop_number, created_at, updated_at
) VALUES ('r1', 'c1', 'i1', 'i1', 's1', 'proactive_threshold', 'k1', 'draining', 1, 't', 't')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec(`INSERT INTO relay_runs (
relay_id, controller_id, root_instruction_id, source_instruction_id, source_session_id,
trigger_kind, trigger_key, state, hop_number, created_at, updated_at
) VALUES ('r2', 'c1', 'i1', 'i1', 's1', 'proactive_threshold', 'k1', 'draining', 1, 't', 't')`); err == nil {
		t.Fatal("duplicate (source_instruction_id, trigger_key) accepted")
	}
}

