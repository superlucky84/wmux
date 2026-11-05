package store_test

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// These tables are disposable driver fixtures, not the product schema.
const schema = `
CREATE TABLE runs (
  id TEXT PRIMARY KEY,
  prompt TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('queued','dispatching','accepted','delivery_unknown'))
);
CREATE TABLE events (
  id INTEGER PRIMARY KEY,
  run_id TEXT NOT NULL REFERENCES runs(id),
  kind TEXT NOT NULL
);`

type executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func execute(t *testing.T, db executor, query string, args ...any) sql.Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	result, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func openDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	u := url.URL{Scheme: "file", Path: path}
	q := u.Query()
	for _, pragma := range []string{"foreign_keys(1)", "busy_timeout(2000)", "journal_mode(WAL)", "synchronous(FULL)"} {
		q.Add("_pragma", pragma)
	}
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	return db
}

func stateOf(t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	var state string
	if err := db.QueryRowContext(t.Context(), "SELECT state FROM runs WHERE id=?", id).Scan(&state); err != nil {
		t.Fatal(err)
	}
	return state
}

func TestTransactionRollbackAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue.sqlite")
	db := openDB(t, path)
	execute(t, db, schema)
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	execute(t, tx, "INSERT INTO runs VALUES (?,?,?)", "rolled-back", "discard", "queued")
	execute(t, tx, "INSERT INTO events(run_id,kind) VALUES (?,?)", "rolled-back", "registered")
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM events").Scan(&count); err != nil || count != 0 {
		t.Fatalf("rollback left events: count=%d err=%v", count, err)
	}
	prompt := "한글 초안 그대로\nsecond line\twith tab"
	execute(t, db, "INSERT INTO runs VALUES (?,?,?)", "persisted", prompt, "queued")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openDB(t, path)
	var actual, version string
	if err := reopened.QueryRow("SELECT prompt FROM runs WHERE id='persisted'").Scan(&actual); err != nil || actual != prompt {
		t.Fatalf("reopened prompt mismatch: err=%v", err)
	}
	if err := reopened.QueryRow("SELECT sqlite_version()").Scan(&version); err != nil {
		t.Fatal(err)
	}
	t.Logf("driver=modernc.org/sqlite@v1.61.1 sqlite=%s go=%s platform=%s/%s", version, runtime.Version(), runtime.GOOS, runtime.GOARCH)
}

func TestForeignKeysAndUniqueDispatchIDs(t *testing.T) {
	db := openDB(t, filepath.Join(t.TempDir(), "queue.sqlite"))
	execute(t, db, schema)
	execute(t, db, "INSERT INTO runs VALUES ('dispatch-id','one','queued')")
	if _, err := db.Exec("INSERT INTO runs VALUES ('dispatch-id','duplicate','queued')"); err == nil {
		t.Fatal("duplicate dispatch ID accepted")
	}
	if _, err := db.Exec("INSERT INTO events(run_id,kind) VALUES ('missing','registered')"); err == nil {
		t.Fatal("foreign key violation accepted")
	}
	if _, err := db.Exec("INSERT INTO runs VALUES ('bad','value','undefined')"); err == nil {
		t.Fatal("invalid fixture state accepted")
	}
}

func TestWALReaderSnapshotDoesNotBlockWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue.sqlite")
	writer := openDB(t, path)
	execute(t, writer, schema)
	execute(t, writer, "INSERT INTO runs VALUES ('run','payload','queued')")
	reader := openDB(t, path)
	tx, err := reader.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var before, snapshot string
	if err := tx.QueryRow("SELECT state FROM runs WHERE id='run'").Scan(&before); err != nil {
		t.Fatal(err)
	}
	execute(t, writer, "UPDATE runs SET state='dispatching' WHERE id='run'")
	if err := tx.QueryRow("SELECT state FROM runs WHERE id='run'").Scan(&snapshot); err != nil {
		t.Fatal(err)
	}
	if before != "queued" || snapshot != "queued" || stateOf(t, writer, "run") != "dispatching" {
		t.Fatal("reader snapshot or concurrent writer commit changed unexpectedly")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if stateOf(t, reader, "run") != "dispatching" {
		t.Fatal("new read did not see writer commit")
	}
}

func TestConcurrentClaimHasSingleWinner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue.sqlite")
	first := openDB(t, path)
	execute(t, first, schema)
	execute(t, first, "INSERT INTO runs VALUES ('run','payload','queued')")
	second := openDB(t, path)
	start := make(chan struct{})
	type outcome struct {
		changed int64
		err     error
	}
	results := make(chan outcome, 2)
	for _, db := range []*sql.DB{first, second} {
		go func(db *sql.DB) {
			<-start
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			result, err := db.ExecContext(ctx, "UPDATE runs SET state='dispatching' WHERE id='run' AND state='queued'")
			if err != nil {
				results <- outcome{err: err}
				return
			}
			count, err := result.RowsAffected()
			results <- outcome{changed: count, err: err}
		}(db)
	}
	close(start)
	var changed int64
	for range 2 {
		result := <-results
		if result.err != nil {
			t.Fatal(result.err)
		}
		changed += result.changed
	}
	if changed != 1 {
		t.Fatalf("claim count=%d, want 1", changed)
	}
}

func TestWALCommittedStateSurvivesProcessExit(t *testing.T) {
	if path := os.Getenv("WMUX_SQLITE_CRASH_FIXTURE"); path != "" {
		db := openDB(t, path)
		execute(t, db, schema)
		execute(t, db, "INSERT INTO runs VALUES ('run','한글 복구','dispatching')")
		tx, err := db.BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		execute(t, tx, "UPDATE runs SET state='accepted' WHERE id='run'")
		// Deliberately leave the transaction and DB unclosed in this owned child.
		os.Exit(17)
	}
	path := filepath.Join(t.TempDir(), "queue.sqlite")
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWALCommittedStateSurvivesProcessExit$")
	command.Env = append(os.Environ(), "WMUX_SQLITE_CRASH_FIXTURE="+path)
	output, err := command.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 17 {
		t.Fatalf("helper did not reach deliberate exit: %v\n%s", err, output)
	}
	db := openDB(t, path)
	if stateOf(t, db, "run") != "dispatching" {
		t.Fatal("committed dispatching state lost or uncommitted acceptance leaked")
	}
	var integrity string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("integrity=%s err=%v", integrity, err)
	}
	var busy, log, checkpointed int
	if err := db.QueryRow("PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &log, &checkpointed); err != nil || busy != 0 {
		t.Fatalf("checkpoint busy=%d err=%v", busy, err)
	}
}
