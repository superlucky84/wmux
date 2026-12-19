package templates

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/superlucky84/wmux/internal/controller"
)

func TestValidateNameAndParseJSON(t *testing.T) {
	for _, okName := range []string{"a", "impl-review-docs", "Team_1", "v2"} {
		if err := ValidateName(okName); err != nil {
			t.Errorf("ValidateName(%q) unexpected error: %v", okName, err)
		}
	}
	for _, bad := range []string{"", "../evil", "a/b", "-lead", "with space", ".hidden", strings.Repeat("a", 65)} {
		err := ValidateName(bad)
		if err == nil {
			t.Errorf("ValidateName(%q) expected error, got nil", bad)
		} else if !errors.Is(err, controller.ErrInvalid) {
			t.Errorf("ValidateName(%q) expected controller.ErrInvalid, got %v", bad, err)
		}
	}

	if _, err := ParseJSON([]byte(`{"name":"ok","unknown":1,"actions":[{"target":"A","body":"hi"}]}`)); err == nil {
		t.Fatal("expected strict unknown field error")
	}
	if _, err := ParseJSON([]byte(`{"name":"empty"}`)); err == nil {
		t.Fatal("expected error for template with neither sessions nor actions")
	}
	if _, err := ParseJSON([]byte(`{"name":"bad","actions":[{"target":"A","role":"backend","body":"hi"}]}`)); err == nil {
		t.Fatal("expected error for both target and role on action")
	}
	if _, err := ParseJSON([]byte(`{"name":"bad-attach","actions":[{"target":"A","body":"hi","when":"after_completion","attach":["B"]}]}`)); err == nil || !strings.Contains(err.Error(), "now") {
		t.Fatalf("expected error for attach action with non-now when, got %v", err)
	}

	// Total actions + handoffs must not exceed controller.MaxPlanActions.
	var manyHandoffs []HandoffSpec
	for i := 0; i < controller.MaxPlanActions; i++ {
		manyHandoffs = append(manyHandoffs, HandoffSpec{Target: "B", Body: "step"})
	}
	overLimit := Template{
		Name:    "over-limit",
		Actions: []ActionSpec{{Target: "A", Body: "start", Handoffs: manyHandoffs}},
	}
	if err := overLimit.Validate(); err == nil {
		t.Fatal("expected error when total actions + handoffs exceeds MaxPlanActions")
	}
}

func TestInterpolateSinglePassAndBuildPlan(t *testing.T) {
	// Single-pass guarantee: a variable value containing "{{other}}" must NOT be re-expanded.
	got, err := Interpolate("Topic={{topic}}", map[string]string{
		"topic": "literal {{secret}}",
		"secret": "SHOULD_NOT_APPEAR",
	})
	if err != nil {
		t.Fatalf("Interpolate: %v", err)
	}
	if got != "Topic=literal {{secret}}" {
		t.Fatalf("Interpolate re-expanded value: %q", got)
	}
	if _, err := Interpolate("Hello {{missing}}", map[string]string{}); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("expected missing var error, got %v", err)
	}

	// Builtin impl-review-docs resolves roles (case-insensitive) and builds a valid 3-step handoff plan.
	sessions := []controller.SessionSummary{
		{SessionID: "s1", Alias: "A", Role: "Backend", Epoch: 1},
		{SessionID: "s2", Alias: "B", Role: "reviewer", Epoch: 1},
		{SessionID: "s3", Alias: "C", Role: "docs", Epoch: 1},
		{SessionID: "s4", Alias: "D", Role: "backend", Epoch: 0}, // excluded must be ignored
	}
	tmpl := Builtins()[0]
	plan, err := BuildPlan(tmpl, map[string]string{"topic": "OAuth 로그인"}, sessions)
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].Target != "A" || len(plan.Actions[0].Handoffs) != 2 {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	if plan.Actions[0].Handoffs[0].Target != "B" || plan.Actions[0].Handoffs[1].Target != "C" {
		t.Fatalf("unexpected handoff targets: %+v", plan.Actions[0].Handoffs)
	}
	if !strings.Contains(plan.Actions[0].Body, "OAuth 로그인") {
		t.Fatalf("body not interpolated: %q", plan.Actions[0].Body)
	}

	// Ambiguous active role fails cleanly.
	sessions = append(sessions, controller.SessionSummary{SessionID: "s5", Alias: "E", Role: "backend", Epoch: 1})
	if _, err := BuildPlan(tmpl, map[string]string{"topic": "x"}, sessions); err == nil || !strings.Contains(err.Error(), "여러 개") {
		t.Fatalf("expected ambiguous role error, got %v", err)
	}

	// Declared optional var without explicit value defaults to empty string.
	optTmpl := Template{
		Name:    "opt-var",
		Vars:    []VarSpec{{Name: "note", Required: false}},
		Actions: []ActionSpec{{Target: "A", Body: "start{{note}}"}},
	}
	optPlan, err := BuildPlan(optTmpl, nil, sessions[:1])
	if err != nil {
		t.Fatalf("BuildPlan optional empty var: %v", err)
	}
	if optPlan.Actions[0].Body != "start" {
		t.Fatalf("optional empty var body = %q, want %q", optPlan.Actions[0].Body, "start")
	}
}

func TestSaveListGetDeleteAndPrecedence(t *testing.T) {
	home := filepath.Join(t.TempDir(), "state")
	proj := t.TempDir()

	// Save global template overriding builtin impl-review.
	globalTmpl := Template{
		Name:        "impl-review",
		Description: "custom global override",
		Actions:     []ActionSpec{{Target: "A", Body: "global step"}},
	}
	saved, err := Save(home, globalTmpl)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	fi, err := os.Stat(saved)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("saved mode = %o (err=%v), want 0600", fi.Mode().Perm(), err)
	}

	// Add project-level override for the same name.
	projDir := filepath.Join(proj, ".wmux", "templates")
	os.MkdirAll(projDir, 0o755)
	os.WriteFile(filepath.Join(projDir, "impl-review.json"), []byte(`{"name":"impl-review","description":"project override","actions":[{"target":"A","body":"proj step"}]}`), 0o644)

	gotProj, err := Get(home, proj, "impl-review")
	if err != nil || gotProj.Source != "project" || gotProj.Description != "project override" {
		t.Fatalf("project precedence failed: %+v (%v)", gotProj, err)
	}
	gotGlobal, err := Get(home, "", "impl-review")
	if err != nil || gotGlobal.Source != "global" || gotGlobal.Description != "custom global override" {
		t.Fatalf("global precedence failed: %+v (%v)", gotGlobal, err)
	}

	// Delete removes global file, falling back to builtin; deleting builtin fails cleanly.
	if _, err := Delete(home, "impl-review"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	gotBuiltin, err := Get(home, "", "impl-review")
	if err != nil || gotBuiltin.Source != "builtin" {
		t.Fatalf("expected builtin fallback after delete, got %+v (%v)", gotBuiltin, err)
	}
	if _, err := Delete(home, "impl-review"); err == nil {
		t.Fatal("expected error deleting non-user/builtin preset")
	}

	// Symlink and FIFO targets are refused by Save/Delete.
	realFile := filepath.Join(t.TempDir(), "real.json")
	os.WriteFile(realFile, []byte("{}"), 0o600)
	os.Symlink(realFile, filepath.Join(Dir(home), "sym.json"))
	if _, err := Save(home, Template{Name: "sym", Actions: []ActionSpec{{Target: "A", Body: "x"}}}); err == nil {
		t.Fatal("expected symlink refusal on Save")
	}
	if _, err := Delete(home, "sym"); err == nil {
		t.Fatal("expected symlink refusal on Delete")
	}
	if err := syscall.Mkfifo(filepath.Join(Dir(home), "pipe.json"), 0o600); err == nil {
		if _, err := Save(home, Template{Name: "pipe", Actions: []ActionSpec{{Target: "A", Body: "x"}}}); err == nil {
			t.Fatal("expected FIFO refusal on Save")
		}
	}

	// Filename mismatch is skipped in List and rejected in Get.
	if err := os.WriteFile(filepath.Join(projDir, "mismatch.json"), []byte(`{"name":"other-name","actions":[{"target":"A","body":"hi"}]}`), 0o644); err != nil {
		t.Fatalf("write mismatch.json: %v", err)
	}
	listed, err := List(home, proj)
	if err != nil {
		t.Fatalf("List with mismatch: %v", err)
	}
	for _, item := range listed {
		if item.Name == "other-name" || item.Name == "mismatch" {
			t.Fatalf("mismatched filename template should not appear in List: %+v", item)
		}
	}
	if _, err := Get(home, proj, "mismatch"); err == nil {
		t.Fatal("expected error from Get on filename-vs-name mismatch")
	}

	// Malformed project override fails cleanly in Get instead of silently falling back to builtin.
	if err := os.WriteFile(filepath.Join(projDir, "impl-review.json"), []byte(`{invalid json`), 0o644); err != nil {
		t.Fatalf("write broken override: %v", err)
	}
	if _, err := Get(home, proj, "impl-review"); err == nil {
		t.Fatal("expected error from Get on malformed project override, not silent fallback")
	}

	// Symlinked global templates directory is refused by Get and Delete.
	symHome := filepath.Join(t.TempDir(), "symhome")
	targetDir := t.TempDir()
	os.MkdirAll(symHome, 0o700)
	os.WriteFile(filepath.Join(targetDir, "victim.json"), []byte(`{"name":"victim","actions":[{"target":"A","body":"hi"}]}`), 0o600)
	os.Symlink(targetDir, filepath.Join(symHome, "templates"))
	if _, err := Get(symHome, "", "victim"); err == nil {
		t.Fatal("expected error from Get when templates dir is a symlink")
	}
	if _, err := Delete(symHome, "victim"); err == nil {
		t.Fatal("expected error from Delete when templates dir is a symlink")
	}
	if _, err := os.Stat(filepath.Join(targetDir, "victim.json")); err != nil {
		t.Fatalf("victim.json outside templates dir was unexpectedly deleted: %v", err)
	}
}

func TestResolveSessionsSkipsActiveAndInterpolatesRoot(t *testing.T) {
	tmpl := Template{
		Name: "dev-team",
		Vars: []VarSpec{{Name: "repo", Required: true}},
		Sessions: []SessionSpec{
			{Alias: "A", Provider: "codex", Role: "backend", ProjectRoot: "{{repo}}"},
			{Alias: "B", Provider: "claude", Role: "reviewer", ProjectRoot: "{{repo}}", Placement: "split"},
		},
	}
	existing := []controller.SessionSummary{
		{SessionID: "s1", Alias: "A", Epoch: 1},
	}
	toLaunch, skipped, err := ResolveSessions(tmpl, map[string]string{"repo": "/tmp/myproj"}, existing, "")
	if err != nil {
		t.Fatalf("ResolveSessions: %v", err)
	}
	if len(skipped) != 1 || skipped[0] != "A" {
		t.Fatalf("skipped = %v, want [A]", skipped)
	}
	if len(toLaunch) != 1 || toLaunch[0].Alias != "B" || toLaunch[0].ProjectRoot != "/tmp/myproj" || toLaunch[0].Placement != "split" {
		t.Fatalf("toLaunch = %+v", toLaunch)
	}
	if _, _, err := ResolveSessions(tmpl, map[string]string{"repo": "relative/path"}, nil, ""); err == nil {
		t.Fatal("expected error for relative project_root")
	}

	// Excluded (Epoch == 0) alias collision fails cleanly instead of trying to launch a duplicate alias.
	excluded := []controller.SessionSummary{{SessionID: "s_ex", Alias: "B", Epoch: 0}}
	if _, _, err := ResolveSessions(tmpl, map[string]string{"repo": "/tmp/myproj"}, excluded, ""); err == nil || !strings.Contains(err.Error(), "제외된 세션") {
		t.Fatalf("expected excluded alias collision error, got %v", err)
	}
}
