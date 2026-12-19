package main

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/superlucky84/wmux/internal/templates"
)

func TestTemplateCLISaveRunProposeAndConfirmEndToEnd(t *testing.T) {
	w := newJoinWorld(t)

	// 1. template list includes built-in presets.
	listOut, err := w.cli("template", "list", "--json")
	if err != nil {
		t.Fatalf("template list: %v %s", err, listOut)
	}
	var list []templates.Template
	if err := json.Unmarshal([]byte(listOut), &list); err != nil || len(list) < 2 {
		t.Fatalf("template list json err=%v list=%+v", err, list)
	}

	// 1b. template show supports `<name> --flags` ordering as well.
	showOut, err := w.cli("template", "show", "impl-review-docs", "--json", "--dir", w.dir)
	if err != nil {
		t.Fatalf("template show: %v %s", err, showOut)
	}
	var shown templates.Template
	if err := json.Unmarshal([]byte(showOut), &shown); err != nil || shown.Name != "impl-review-docs" {
		t.Fatalf("template show json err=%v got=%+v", err, shown)
	}

	// 2. Invite 3 sessions and assign roles: backend, reviewer, docs.
	roles := map[string]string{"A": "backend", "B": "reviewer", "C": "docs"}
	for _, alias := range []string{"A", "B", "C"} {
		pane := w.agent("codex", "WMUX_FAKE_AGENT=idle")
		if out, err := w.cli("session", "invite", "--tower", w.tower, "--pane", pane, "--alias", alias); err != nil {
			t.Fatalf("invite %s: %v %s", alias, err, out)
		}
		sess, _ := w.session(alias)
		if out, err := w.cli("session", "role", "--tower", w.tower, "--session", sess.SessionID, roles[alias]); err != nil {
			t.Fatalf("role %s: %v %s", alias, err, out)
		}
	}
	if out, err := w.cli("sharing", "on", "--tower", w.tower); err != nil {
		t.Fatalf("sharing on: %v %s", err, out)
	}
	if out, err := w.cli("automation", "resume", "--tower", w.tower); err != nil {
		t.Fatalf("resume: %v %s", err, out)
	}

	// 3. Running built-in impl-review-docs creates a Proposal (does NOT register instructions until confirmed!).
	runOut, err := w.cli("template", "run", "impl-review-docs", "--tower", w.tower, "--var", "topic=인증 개선")
	if err != nil {
		t.Fatalf("template run: %v %s", err, runOut)
	}
	idMatch := regexp.MustCompile(`제안 (prp_[A-Za-z0-9]+)`).FindStringSubmatch(runOut)
	if idMatch == nil {
		t.Fatalf("expected proposal ID in output:\n%s", runOut)
	}
	queueBefore, _ := w.cli("queue", "--tower", w.tower)
	if !strings.Contains(queueBefore, "대기열이 비어 있습니다") {
		t.Fatalf("instructions registered before user confirmation:\n%s", queueBefore)
	}

	// Confirm the proposal via standard CLI -> registers the 3-step handoff chain!
	confOut, err := w.cli("proposal", "confirm", "--tower", w.tower, idMatch[1])
	if err != nil || !strings.Contains(confOut, "등록했습니다: ins_") {
		t.Fatalf("proposal confirm: %v %s", err, confOut)
	}
	queueAfter, _ := w.cli("queue", "--tower", w.tower, "--to", "A")
	if !strings.Contains(queueAfter, "인증 개선") || !strings.Contains(queueAfter, "인계") {
		t.Fatalf("queue after confirm missing handoff:\n%s", queueAfter)
	}

	// 3b. Flags-first ordering also works for template run.
	runFlagsFirst, err := w.cli("template", "run", "--tower", w.tower, "--var", "topic=플래그우선", "impl-review")
	if err != nil || !strings.Contains(runFlagsFirst, "제안 prp_") {
		t.Fatalf("template run flags-first: %v %s", err, runFlagsFirst)
	}

	// 4. Save a custom session-set template via stdin, verify dry-run preview without --yes, then delete it.
	customJSON := `{
		"name": "my-team",
		"description": "테스트 세션 세트",
		"sessions": [
			{"alias": "A", "provider": "codex", "role": "backend", "project_root": "` + w.dir + `"},
			{"alias": "D", "provider": "codex", "role": "qa", "project_root": "` + w.dir + `"}
		]
	}`
	var saveOut bytes.Buffer
	if err := runWithIO([]string{"template", "save", "--stdin"}, strings.NewReader(customJSON), &saveOut); err != nil {
		t.Fatalf("template save --stdin: %v %s", err, saveOut.String())
	}
	previewOut, err := w.cli("template", "run", "my-team", "--tower", w.tower)
	if err != nil {
		t.Fatalf("template run dry preview: %v %s", err, previewOut)
	}
	if !strings.Contains(previewOut, "미리보기") || !strings.Contains(previewOut, "+ D (codex [qa])") || !strings.Contains(previewOut, "건너뜀: A") {
		t.Fatalf("unexpected dry preview:\n%s", previewOut)
	}
	if delOut, err := w.cli("template", "delete", "my-team"); err != nil || !strings.Contains(delOut, "삭제했습니다") {
		t.Fatalf("template delete: %v %s", err, delOut)
	}
}
