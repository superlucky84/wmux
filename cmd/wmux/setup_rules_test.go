package main

import (
	"encoding/json"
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

func TestClaudePatternMatchers(t *testing.T) {
	allowYes := []string{
		"Bash",
		"Bash(*)",
		"Bash(:*)",
		"Bash(wmux:*)",
		"Bash(wmux *)",
		"Bash(wmux handoff:*)",
		"Bash(wmux handoff *)",
	}
	for _, pat := range allowYes {
		if !claudeAllowCovers(pat, "handoff") {
			t.Errorf("claudeAllowCovers(%q, handoff) = false, want true", pat)
		}
		if !claudeRuleBlocks(pat, "handoff") {
			t.Errorf("claudeRuleBlocks(%q, handoff) = false, want true", pat)
		}
	}
	allowNo := []string{
		"",
		"Bash(wmux)",
		"Bash(wmux handoff)",
		"Bash(wmux  handoff :*)",
		"Bash(wmux handoff :*)",
		"Bash(wmux  handoff:*)",
		"Bash(wmux handoff-extra:*)",
		"Bash(wmux*)",
		"Bash(wmux handoff*)",
		"Bash(wmux handoff --for *)",
		"Bash(wmux handoff --for:*)",
		"Bash(wmux report:*)",
		"Read(wmux handoff:*)",
		"Bash(git add:*)",
	}
	for _, pat := range allowNo {
		if claudeAllowCovers(pat, "handoff") {
			t.Errorf("claudeAllowCovers(%q, handoff) = true, want false", pat)
		}
	}

	// Conservative deny/ask matcher must also catch broader globs and narrower flag-scoped rules.
	blockYes := []string{
		"Bash(wmux*)",
		"Bash(wmux handoff*)",
		"Bash(wmux handoff)",
		"Bash(wmux handoff --for *)",
		"Bash(wmux handoff --for:*)",
	}
	for _, pat := range blockYes {
		if !claudeRuleBlocks(pat, "handoff") {
			t.Errorf("claudeRuleBlocks(%q, handoff) = false, want true", pat)
		}
	}
	for _, pat := range []string{"", "Bash(wmux report:*)", "Bash(wmux handoff-extra:*)", "Read(wmux handoff:*)"} {
		if claudeRuleBlocks(pat, "handoff") {
			t.Errorf("claudeRuleBlocks(%q, handoff) = true, want false", pat)
		}
	}
}

func TestClaudeRulesCheckReadsSettingsAndRespectsDenyAndAsk(t *testing.T) {
	// 0. Empty home (e.g. HOME and CLAUDE_CONFIG_DIR unset) returns missing safely without reading cwd.
	emptyRes := claudeRulesCheck("")
	if emptyRes.check.State != "missing" || len(emptyRes.missingAllow) != 2 {
		t.Fatalf("empty home: %+v", emptyRes)
	}

	// 1. Missing folder -> both missing, and snippet is valid JSON.
	home := t.TempDir()
	res := claudeRulesCheck(home)
	if res.check.State != "missing" || len(res.missingAllow) != 2 || len(res.denied) != 0 || len(res.asked) != 0 {
		t.Fatalf("empty dir: %+v", res)
	}
	var snippet struct {
		Permissions struct {
			Allow []string `json:"allow"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal([]byte(formatClaudeAllowSnippet(res.missingAllow)), &snippet); err != nil {
		t.Fatalf("snippet invalid JSON: %v\n%s", err, formatClaudeAllowSnippet(res.missingAllow))
	}
	if len(snippet.Permissions.Allow) != 2 || snippet.Permissions.Allow[0] != "Bash(wmux handoff:*)" || snippet.Permissions.Allow[1] != "Bash(wmux report:*)" {
		t.Fatalf("snippet allow = %v", snippet.Permissions.Allow)
	}

	// 2. Partial rule in settings.json + remaining rule in settings.local.json -> ok.
	os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"permissions":{"allow":["Bash(wmux handoff:*)"]}}`), 0o600)
	res = claudeRulesCheck(home)
	if res.check.State != "missing" || len(res.missingAllow) != 1 || res.missingAllow[0] != "Bash(wmux report:*)" {
		t.Fatalf("partial: %+v", res)
	}
	os.WriteFile(filepath.Join(home, "settings.local.json"), []byte(`{"permissions":{"allow":["Bash(wmux report *)"]}}`), 0o600)
	res = claudeRulesCheck(home)
	if res.check.State != "ok" || len(res.missingAllow) != 0 || len(res.denied) != 0 || len(res.asked) != 0 {
		t.Fatalf("both present across files: %+v", res)
	}

	// 3. Cross-file precedence: allow in settings.json overridden by narrow deny in settings.local.json.
	// Since allow already covers report, missingAllow must stay empty (no redundant allow snippet).
	denyHome := t.TempDir()
	os.WriteFile(filepath.Join(denyHome, "settings.json"), []byte(`{"permissions":{"allow":["Bash(wmux:*)"]}}`), 0o600)
	os.WriteFile(filepath.Join(denyHome, "settings.local.json"), []byte(`{"permissions":{"deny":["Bash(wmux report --for *)"]}}`), 0o600)
	res = claudeRulesCheck(denyHome)
	if res.check.State != "missing" || len(res.missingAllow) != 0 || len(res.denied) != 1 || res.denied[0] != "report" {
		t.Fatalf("cross-file deny override: %+v", res)
	}
	if !strings.Contains(res.check.Detail, "permissions.deny") {
		t.Fatalf("expected deny detail, got %q", res.check.Detail)
	}

	// 4. permissions.ask overrides permissions.allow (glob form in settings.json + allow in settings.local.json).
	askHome := t.TempDir()
	os.WriteFile(filepath.Join(askHome, "settings.json"), []byte(`{"permissions":{"ask":["Bash(wmux*)"]}}`), 0o600)
	os.WriteFile(filepath.Join(askHome, "settings.local.json"), []byte(`{"permissions":{"allow":["Bash(wmux handoff:*)","Bash(wmux report:*)"]}}`), 0o600)
	res = claudeRulesCheck(askHome)
	if res.check.State != "missing" || len(res.missingAllow) != 0 || len(res.asked) != 2 {
		t.Fatalf("ask override: %+v", res)
	}
	if !strings.Contains(res.check.Detail, "permissions.ask") {
		t.Fatalf("expected ask detail, got %q", res.check.Detail)
	}

	// 5. Combined deny + malformed JSON in other file preserves BOTH reasons in detail.
	comboHome := t.TempDir()
	os.WriteFile(filepath.Join(comboHome, "settings.json"), []byte(`{"permissions":{"allow":["Bash(wmux:*)"],"deny":["Bash(wmux handoff:*)"]}}`), 0o600)
	os.WriteFile(filepath.Join(comboHome, "settings.local.json"), []byte(`{bad json`), 0o600)
	res = claudeRulesCheck(comboHome)
	if res.check.State != "missing" || !strings.Contains(res.check.Detail, "settings.local.json") || !strings.Contains(res.check.Detail, "permissions.deny") {
		t.Fatalf("combo deny + parseErr: %+v", res)
	}

	// 6. Valid allow in settings.json + malformed JSON in settings.local.json -> ok with parse warning note.
	okWarnHome := t.TempDir()
	os.WriteFile(filepath.Join(okWarnHome, "settings.json"), []byte(`{"permissions":{"allow":["Bash(wmux:*)"]}}`), 0o600)
	os.WriteFile(filepath.Join(okWarnHome, "settings.local.json"), []byte(`{bad json`), 0o600)
	res = claudeRulesCheck(okWarnHome)
	if res.check.State != "ok" || !strings.Contains(res.check.Detail, "settings.local.json") {
		t.Fatalf("ok + parseErr note: %+v", res)
	}

	// 7. Oversized (> 1 MiB) settings file and FIFO are rejected non-blockingly and surfaced cleanly.
	bigHome := t.TempDir()
	os.WriteFile(filepath.Join(bigHome, "settings.json"), []byte(strings.Repeat(" ", (1<<20)+16)), 0o600)
	res = claudeRulesCheck(bigHome)
	if res.check.State != "missing" || !strings.Contains(res.check.Detail, "settings.json") {
		t.Fatalf("oversized settings.json: %+v", res)
	}
	fifoHome := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(fifoHome, "settings.json"), 0o600); err == nil {
		res = claudeRulesCheck(fifoHome)
		if res.check.State != "missing" || len(res.missingAllow) != 2 {
			t.Fatalf("fifo settings.json: %+v", res)
		}
	}

	// 8. CLAUDE_CONFIG_DIR override and empty/whitespace fallback to ~/.claude.
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	if got := claudeHome(); got != home {
		t.Fatalf("claudeHome() = %q, want %q", got, home)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "   ")
	userHome, _ := os.UserHomeDir()
	if got := claudeHome(); got != filepath.Join(userHome, ".claude") {
		t.Fatalf("claudeHome() fallback = %q, want %q", got, filepath.Join(userHome, ".claude"))
	}
}
