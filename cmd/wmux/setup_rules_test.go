package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestCodexRulesCheckFindsOnlyTheMissingAllowRules(t *testing.T) {
	home := t.TempDir()
	if check, missing := codexRulesCheck(home); check.State != "missing" || len(missing) != 2 {
		t.Fatalf("no rules folder: %+v %v", check, missing)
	}
	os.MkdirAll(filepath.Join(home, "rules"), 0o700)
	// Spacing differs from the printed form, and a prompt rule for the same command does not count.
	os.WriteFile(filepath.Join(home, "rules", "default.rules"), []byte(
		"prefix_rule(pattern=[\"git\", \"add\"], decision=\"allow\")\nprefix_rule( pattern = [\"wmux\",\"handoff\"], decision = \"allow\" )\n"+
			"prefix_rule(pattern=[\"wmux\", \"report\"], decision=\"prompt\")\n"), 0o600)
	check, missing := codexRulesCheck(home)
	if check.State != "missing" || len(missing) != 1 || missing[0] != `prefix_rule(pattern=["wmux", "report"], decision="allow")` {
		t.Fatalf("one rule present: %+v %v", check, missing)
	}
	os.WriteFile(filepath.Join(home, "rules", "wmux.rules"), []byte(missing[0]+"\n"), 0o600)
	if check, missing := codexRulesCheck(home); check.State != "ok" || len(missing) != 0 {
		t.Fatalf("both rules present: %+v %v", check, missing)
	}
}

func TestApplyCodexRulesAppendsSafelyAndRefusesSymlink(t *testing.T) {
	home := t.TempDir()
	_, missing := codexRulesCheck(home)
	if len(missing) != 2 {
		t.Fatalf("expected 2 missing rules, got %v", missing)
	}
	target, err := applyCodexRules(home, missing[:1])
	if err != nil {
		t.Fatalf("apply first rule: %v", err)
	}
	fi, err := os.Stat(target)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("wmux.rules mode = %o (err=%v), want 0600", fi.Mode().Perm(), err)
	}
	// Loosen mode to 0644 and append second missing rule without trailing newline -> preserves first rule & tightens to 0600.
	os.WriteFile(target, []byte(missing[0]), 0o644)
	if _, err := applyCodexRules(home, missing[1:]); err != nil {
		t.Fatalf("apply second rule: %v", err)
	}
	if fi, err := os.Stat(target); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("wmux.rules mode after append = %o (err=%v), want 0600", fi.Mode().Perm(), err)
	}
	check, rem := codexRulesCheck(home)
	if check.State != "ok" || len(rem) != 0 {
		t.Fatalf("after applying both rules: %+v %v", check, rem)
	}

	// Symlink target must be refused.
	symHome := t.TempDir()
	os.MkdirAll(filepath.Join(symHome, "rules"), 0o700)
	realFile := filepath.Join(symHome, "real.rules")
	os.WriteFile(realFile, []byte(""), 0o600)
	os.Symlink(realFile, filepath.Join(symHome, "rules", "wmux.rules"))
	if _, err := applyCodexRules(symHome, missing); err == nil || !strings.Contains(err.Error(), "심볼릭 링크") {
		t.Fatalf("expected symlink refusal, got %v", err)
	}

	// FIFO target must be refused without blocking, and empty/relative home must be rejected.
	fifoHome := t.TempDir()
	os.MkdirAll(filepath.Join(fifoHome, "rules"), 0o700)
	if err := syscall.Mkfifo(filepath.Join(fifoHome, "rules", "wmux.rules"), 0o600); err == nil {
		if _, err := applyCodexRules(fifoHome, missing); err == nil || !strings.Contains(err.Error(), "일반 파일") {
			t.Fatalf("expected FIFO refusal, got %v", err)
		}
	}
	if _, err := applyCodexRules("", missing); err == nil {
		t.Fatalf("expected error for empty home")
	}
	if _, err := applyCodexRules(".codex", missing); err == nil {
		t.Fatalf("expected error for relative home")
	}
}
