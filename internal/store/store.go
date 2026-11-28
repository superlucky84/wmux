//go:build unix

// Package store owns the wmux product database: a private SQLite file with versioned migrations.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // database/sql driver "sqlite"
)

// DatabaseName is the SQLite file inside the state directory.
const DatabaseName = "wmux.sqlite"

// ErrSchemaTooNew reports a database written by a newer wmux. It is left untouched.
var ErrSchemaTooNew = errors.New("database schema is newer than this wmux")

//go:embed schema/*.sql
var schemaFiles embed.FS

// Store is the open product database. Writes go through a single connection, so transactions are serialized.
type Store struct {
	db   *sql.DB
	path string
}

type migration struct {
	version int
	name    string
	sql     string
}

func migrations() ([]migration, error) {
	entries, err := fs.ReadDir(schemaFiles, "schema")
	if err != nil {
		return nil, err
	}
	var list []migration
	for _, entry := range entries {
		name := entry.Name()
		number, _, ok := strings.Cut(name, "_")
		version, err := strconv.Atoi(number)
		if !ok || err != nil || version <= 0 {
			return nil, fmt.Errorf("migration file name %q does not start with a version", name)
		}
		body, err := schemaFiles.ReadFile("schema/" + name)
		if err != nil {
			return nil, err
		}
		list = append(list, migration{version: version, name: name, sql: string(body)})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].version < list[j].version })
	for i, item := range list {
		if item.version != i+1 {
			return nil, fmt.Errorf("migrations must be numbered 1..n without gaps; found %d at position %d", item.version, i+1)
		}
	}
	return list, nil
}

// SupportedVersion is the newest schema this build can read and write.
func SupportedVersion() int {
	list, err := migrations()
	if err != nil {
		return 0
	}
	return len(list)
}

// Open checks the state directory, creates or opens the database with private permissions, and applies pending
// migrations. A database from a newer wmux is refused before anything is written to it.
func Open(ctx context.Context, home string) (*Store, error) {
	list, err := migrations()
	if err != nil {
		return nil, err
	}
	if err := EnsurePrivateDir(home); err != nil {
		return nil, err
	}
	path := filepath.Join(home, DatabaseName)
	if err := EnsurePrivateFile(path); err != nil {
		return nil, err
	}
	query := url.Values{}
	for _, pragma := range []string{"foreign_keys(1)", "journal_mode(WAL)", "busy_timeout(5000)", "synchronous(FULL)"} {
		query.Add("_pragma", pragma)
	}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path, RawQuery: query.Encode()}).String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetConnMaxLifetime(0)
	s := &Store{db: db, path: path}
	if err := s.check(ctx); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.migrate(ctx, list); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) check(ctx context.Context) error {
	var mode string
	if err := s.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	var foreignKeys int
	if err := s.db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		return err
	}
	if mode != "wal" || foreignKeys != 1 {
		return fmt.Errorf("database settings not applied: journal_mode=%s foreign_keys=%d", mode, foreignKeys)
	}
	return nil
}

func (s *Store) migrate(ctx context.Context, list []migration) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
  version    INTEGER PRIMARY KEY CHECK (version > 0),
  name       TEXT NOT NULL,
  applied_at TEXT NOT NULL)`); err != nil {
		return fmt.Errorf("prepare migrations: %w", err)
	}
	current, err := s.Version(ctx)
	if err != nil {
		return err
	}
	if current > len(list) {
		return fmt.Errorf("%w: database version %d, supported %d", ErrSchemaTooNew, current, len(list))
	}
	if current > 0 && current < len(list) {
		// An update: keep a consistent copy of the old database before changing it (DESIGN 14.1).
		if _, err := s.Backup(ctx, fmt.Sprintf("v%d", current)); err != nil {
			return fmt.Errorf("back up before migration: %w", err)
		}
	}
	for _, item := range list[current:] {
		if err := s.apply(ctx, item); err != nil {
			return fmt.Errorf("migration %s: %w", item.name, err)
		}
	}
	return nil
}

func (s *Store) apply(ctx context.Context, item migration) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Another process may have applied it between the version read and this transaction.
	var done int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM schema_migrations WHERE version = ?", item.version).Scan(&done); err != nil {
		return err
	}
	if done > 0 {
		return tx.Commit()
	}
	if _, err := tx.ExecContext(ctx, item.sql); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)",
		item.version, item.name, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	return tx.Commit()
}

// Version is the highest applied migration, 0 for a new database.
func (s *Store) Version(ctx context.Context) (int, error) {
	var version sql.NullInt64
	if err := s.db.QueryRowContext(ctx, "SELECT max(version) FROM schema_migrations").Scan(&version); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return int(version.Int64), nil
}

// Path is the database file.
func (s *Store) Path() string { return s.path }

// DB exposes the handle to packages that own the product tables. Callers keep transactions short.
func (s *Store) DB() *sql.DB { return s.db }

// Close releases the database.
func (s *Store) Close() error { return s.db.Close() }

// Backup writes a consistent copy of the database to backups/wmux-LABEL-TIME.sqlite (0600) and returns its path.
func (s *Store) Backup(ctx context.Context, label string) (string, error) {
	dir := filepath.Join(filepath.Dir(s.path), "backups")
	if err := EnsurePrivateDir(dir); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "wmux-"+label+"-"+time.Now().UTC().Format("20060102T150405.000000000Z")+".sqlite")
	if err := EnsurePrivateFile(path); err != nil {
		return "", err
	}
	os.Remove(path) // VACUUM INTO needs a missing target; the private check above refused an unsafe one
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return "", err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return "", err
	}
	return path, nil
}
