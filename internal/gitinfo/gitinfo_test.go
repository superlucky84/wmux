package gitinfo

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestReadNormalRepoAndSubdir(t *testing.T) {
	root := t.TempDir()
	gitDir := filepath.Join(root, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/feat/issue-7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "a", "b", "c")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	got := Read(root)
	if got.Branch != "feat/issue-7" || got.Worktree {
		t.Fatalf("Read(root) = %+v, want Branch=feat/issue-7 Worktree=false", got)
	}
	gotSub := Read(sub)
	if gotSub.Branch != "feat/issue-7" || gotSub.Worktree {
		t.Fatalf("Read(sub) = %+v, want Branch=feat/issue-7 Worktree=false", gotSub)
	}
}

func TestReadDetachedHEAD(t *testing.T) {
	root := t.TempDir()
	gitDir := filepath.Join(root, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("0123456789abcdef0123456789abcdef01234567\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := Read(root)
	if got.Branch != "@0123456" || got.Worktree {
		t.Fatalf("Read(detached) = %+v, want Branch=@0123456 Worktree=false", got)
	}
}

func TestReadLinkedWorktree(t *testing.T) {
	base := t.TempDir()
	commonGit := filepath.Join(base, "repo", ".git")
	wtGitDir := filepath.Join(commonGit, "worktrees", "wt-ui")
	if err := os.MkdirAll(wtGitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtGitDir, "HEAD"), []byte("ref: refs/heads/wt/ui\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtGitDir, "commondir"), []byte("../..\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	wtDir := filepath.Join(base, "wt-ui")
	if err := os.MkdirAll(filepath.Join(wtDir, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Test relative gitdir pointer inside .git file.
	rel, err := filepath.Rel(wtDir, wtGitDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtDir, ".git"), []byte("gitdir: "+rel+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := Read(filepath.Join(wtDir, "nested"))
	if got.Branch != "wt/ui" || !got.Worktree {
		t.Fatalf("Read(worktree) = %+v, want Branch=wt/ui Worktree=true", got)
	}
}

func TestReadControlCharsAndNonGit(t *testing.T) {
	if got := Read(""); got != (Info{}) {
		t.Fatalf("Read(\"\") = %+v, want empty", got)
	}
	nonGit := t.TempDir()
	if got := Read(nonGit); got != (Info{}) {
		t.Fatalf("Read(nonGit) = %+v, want empty", got)
	}

	root := t.TempDir()
	gitDir := filepath.Join(root, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/feat\x1b[31m-clean\x00\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := Read(root)
	if got.Branch != "feat[31m-clean" {
		t.Fatalf("Read(control) = %q, want control bytes stripped", got.Branch)
	}
}

func TestReadSkipsFIFOHeadWithoutBlocking(t *testing.T) {
	root := t.TempDir()
	gitDir := filepath.Join(root, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(gitDir, "HEAD")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	if got := Read(root); got != (Info{}) {
		t.Fatalf("Read(fifo HEAD) = %+v, want empty Info", got)
	}
}
