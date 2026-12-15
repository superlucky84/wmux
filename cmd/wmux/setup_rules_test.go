package main

import (
	"os"
	"path/filepath"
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
