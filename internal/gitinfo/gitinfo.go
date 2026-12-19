// Package gitinfo reads lightweight git branch and worktree metadata directly from .git files without spawning git.
package gitinfo

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"
)

// Info describes the current git branch (or detached short SHA) and whether dir is a linked git worktree.
type Info struct {
	Branch   string
	Worktree bool
}

// Read inspects dir (walking up parent directories to find .git) and returns its current branch and worktree flag.
// Returns zero Info when dir is empty, unreadable, or not inside a git repository.
func Read(dir string) Info {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return Info{}
	}
	cur := filepath.Clean(dir)
	var gitDir string
	worktree := false
	for depth := 0; depth < 32; depth++ {
		dotGit := filepath.Join(cur, ".git")
		fi, err := os.Lstat(dotGit)
		if err == nil {
			if fi.IsDir() {
				gitDir = dotGit
				break
			}
			if fi.Mode().IsRegular() {
				resolved, wt := resolveGitDirFile(dotGit)
				if resolved != "" {
					gitDir, worktree = resolved, wt
					break
				}
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	if gitDir == "" {
		return Info{}
	}
	headData, err := readSmallFile(filepath.Join(gitDir, "HEAD"), 1024)
	if err != nil {
		return Info{}
	}
	branch := parseHEAD(string(headData))
	if branch == "" {
		return Info{}
	}
	return Info{Branch: branch, Worktree: worktree}
}

func resolveGitDirFile(dotGitFile string) (string, bool) {
	data, err := readSmallFile(dotGitFile, 4096)
	if err != nil {
		return "", false
	}
	line := strings.TrimSpace(string(data))
	if i := strings.IndexAny(line, "\r\n"); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	const prefix = "gitdir:"
	if len(line) < len(prefix) || !strings.EqualFold(line[:len(prefix)], prefix) {
		return "", false
	}
	target := strings.TrimSpace(line[len(prefix):])
	if target == "" {
		return "", false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(dotGitFile), target)
	}
	target = filepath.Clean(target)
	// Linked worktrees have a `commondir` file inside their worktree gitdir (typically <repo>/.git/worktrees/<name>).
	wt := false
	if _, err := os.Stat(filepath.Join(target, "commondir")); err == nil {
		wt = true
	} else if strings.Contains(filepath.ToSlash(target), "/.git/worktrees/") {
		wt = true
	}
	return target, wt
}

func parseHEAD(raw string) string {
	line := strings.TrimSpace(raw)
	if i := strings.IndexAny(line, "\r\n"); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	const refPrefix = "ref:"
	if strings.HasPrefix(line, refPrefix) {
		ref := strings.TrimSpace(line[len(refPrefix):])
		ref = strings.TrimPrefix(ref, "refs/heads/")
		ref = sanitize(ref)
		return ref
	}
	// Detached HEAD: show short 7-character commit SHA with "@" prefix.
	if len(line) >= 7 && isHex(line) {
		return "@" + line[:7]
	}
	return ""
}

func isHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return len(s) > 0
}

func sanitize(s string) string {
	var b strings.Builder
	for _, r := range s {
		if !unicode.IsControl(r) {
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

func readSmallFile(path string, limit int64) ([]byte, error) {
	// Open non-blocking and verify regular file before reading so FIFOs/devices can never stall daemon RPCs.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file")
	}
	return io.ReadAll(io.LimitReader(f, limit))
}
