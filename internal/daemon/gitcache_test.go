package daemon

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDaemonGitInfoCacheTTL(t *testing.T) {
	repo := t.TempDir()
	gitDir := filepath.Join(repo, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	headPath := filepath.Join(gitDir, "HEAD")
	if err := os.WriteFile(headPath, []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	d := &Daemon{Now: func() time.Time { return now }}

	if got := d.gitInfo(repo); got.Branch != "main" {
		t.Fatalf("initial gitInfo = %+v, want main", got)
	}

	// Switch branch on disk; within 5s TTL cache returns cached branch.
	if err := os.WriteFile(headPath, []byte("ref: refs/heads/feat/next\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	now = now.Add(3 * time.Second)
	if got := d.gitInfo(repo); got.Branch != "main" {
		t.Fatalf("within TTL gitInfo = %+v, want cached main", got)
	}

	// After TTL expires, cache refreshes from disk.
	now = now.Add(3 * time.Second)
	if got := d.gitInfo(repo); got.Branch != "feat/next" {
		t.Fatalf("after TTL gitInfo = %+v, want feat/next", got)
	}
}
