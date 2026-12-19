package tui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/templates"
)

func TestParseTemplateRunArgs(t *testing.T) {
	name, vars, err := parseTemplateRunArgs("impl-review-docs topic=로그인 기능 리팩터링")
	if err != nil || name != "impl-review-docs" || vars["topic"] != "로그인 기능 리팩터링" {
		t.Fatalf("unquoted trailing = (%q, %v, %v)", name, vars, err)
	}
	name, vars, err = parseTemplateRunArgs(`impl-review-docs topic="OAuth 로그인" branch='feat/auth'`)
	if err != nil || name != "impl-review-docs" || vars["topic"] != "OAuth 로그인" || vars["branch"] != "feat/auth" {
		t.Fatalf("quoted multi = (%q, %v, %v)", name, vars, err)
	}
	if _, _, err := parseTemplateRunArgs(`impl-review-docs topic="unclosed`); err == nil {
		t.Fatal("expected unclosed quote error")
	}
	if _, _, err := parseTemplateRunArgs(`impl-review-docs notkv`); err == nil {
		t.Fatal("expected missing '=' error")
	}
}

type templateFakeBackend struct {
	*fakeBackend
	list        []templates.Template
	dryLaunch   []templates.SessionSpec
	proposal    controller.Proposal
	launchedCnt int
	proposedCnt int
}

func (f *templateFakeBackend) Call(ctx context.Context, method string, params, out any) error {
	data, _ := json.Marshal(params)
	var p map[string]any
	json.Unmarshal(data, &p)
	var res any
	switch method {
	case "template.list":
		res = f.list
	case "template.get":
		name, _ := p["name"].(string)
		for _, item := range f.list {
			if item.Name == name {
				res = item
				break
			}
		}
	case "template.launch_sessions":
		if dry, _ := p["dry_run"].(bool); dry {
			res = map[string]any{"to_launch": f.dryLaunch, "skipped": []string{"A"}}
		} else {
			f.launchedCnt++
			res = map[string]any{
				"launched": []map[string]any{{"alias": "B", "pairing_code": "PAIR99"}},
				"skipped":  []string{"A"},
			}
		}
	case "template.propose":
		f.proposedCnt++
		res = f.proposal
	default:
		return f.fakeBackend.Call(ctx, method, params, out)
	}
	if out != nil && res != nil {
		raw, _ := json.Marshal(res)
		return json.Unmarshal(raw, out)
	}
	return nil
}

func TestTUITemplateListPrefillProposeAndConfirmLaunch(t *testing.T) {
	base := &fakeBackend{
		snap: controller.Snapshot{
			Towers: []controller.TowerSummary{{
				Controller:     controller.Controller{ID: "c1", Name: "alpha"},
				SharingEnabled: true,
				Sessions: []controller.SessionSummary{
					{SessionID: "sa", Alias: "A", Role: "backend", Provider: "codex", ProjectRoot: "/tmp/proj", Epoch: 1, Activity: controller.ActivityIdle},
					{SessionID: "sb", Alias: "B", Role: "reviewer", Provider: "claude", ProjectRoot: "/tmp/proj", Epoch: 1, Activity: controller.ActivityIdle},
				},
			}},
		},
	}
	fb := &templateFakeBackend{
		fakeBackend: base,
		list: []templates.Template{
			templates.Builtins()[1], // impl-review (requires topic)
			{
				Name:        "dev-set",
				Description: "세션 세트 + 리뷰",
				Source:      "global",
				Sessions:    []templates.SessionSpec{{Alias: "B", Provider: "claude", Role: "reviewer", ProjectRoot: "/tmp/proj", Placement: "split"}},
				Actions:     []templates.ActionSpec{{Target: "A", Body: "작업 시작"}},
			},
		},
		dryLaunch: []templates.SessionSpec{{Alias: "B", Provider: "claude", Role: "reviewer", ProjectRoot: "/tmp/proj", Placement: "split"}},
		proposal: controller.Proposal{
			ID:           "prp_tmpl1",
			ControllerID: "c1",
			State:        "proposed",
			Actions: []controller.ResolvedAction{
				{Type: "send", Target: controller.SessionRef{SessionID: "sa", Epoch: 1}, TargetAlias: "A", Condition: controller.Immediate, Body: "로그인 작업 구현"},
			},
		},
	}

	tw := NewTower(fb, "c1", 140, 34)
	run(tw, loadSnapshot(fb)())

	// 1. `/run` with no args opens template list overlay; Enter on impl-review prefills required var in input and clears stale completion.
	tw.completion = &completionState{kind: "slash", candidates: []string{"/run"}}
	tw.input.SetValue("/run")
	run(tw, tea.KeyPressMsg{Code: tea.KeyEnter})
	if tw.tmpl == nil || len(tw.tmpl.list) != 2 {
		t.Fatalf("expected template list overlay with 2 items, got %+v", tw.tmpl)
	}
	if !strings.Contains(ansi.Strip(tw.Render()), "impl-review") {
		t.Fatalf("template overlay missing impl-review")
	}
	run(tw, tea.KeyPressMsg{Code: tea.KeyEnter})
	if tw.tmpl != nil {
		t.Fatalf("expected template overlay closed after prefill")
	}
	if tw.completion != nil {
		t.Fatalf("expected stale completion cleared on prefill, got %+v", tw.completion)
	}
	if tw.input.Value() != "/run impl-review topic=" {
		t.Fatalf("prefilled input = %q, want %q", tw.input.Value(), "/run impl-review topic=")
	}

	// 2. `/run impl-review topic=로그인` creates a proposal and opens overlayProposal (human approval gate!).
	tw.input.SetValue("/run impl-review topic=로그인")
	run(tw, tea.KeyPressMsg{Code: tea.KeyEnter})
	if fb.proposedCnt != 1 || tw.overlay != overlayProposal || tw.proposal == nil || tw.proposal.ID != "prp_tmpl1" {
		t.Fatalf("expected overlayProposal for prp_tmpl1, got overlay=%v prop=%+v count=%d", tw.overlay, tw.proposal, fb.proposedCnt)
	}
	tw.overlay = overlayNone
	tw.proposal = nil

	// 3. `/run dev-set` opens session-launch confirmation overlay first; Enter confirms launch then opens proposal.
	tw.input.SetValue("/run dev-set")
	run(tw, tea.KeyPressMsg{Code: tea.KeyEnter})
	if tw.tmpl == nil || tw.tmpl.confirmName != "dev-set" {
		t.Fatalf("expected session launch confirm overlay, got %+v", tw.tmpl)
	}
	if !strings.Contains(ansi.Strip(tw.Render()), "프리셋 세션 실행 확인") {
		t.Fatalf("confirm overlay missing title")
	}
	run(tw, tea.KeyPressMsg{Code: tea.KeyEnter})
	if fb.launchedCnt != 1 || fb.proposedCnt != 2 || tw.overlay != overlayProposal {
		t.Fatalf("after confirm: launched=%d proposed=%d overlay=%v", fb.launchedCnt, fb.proposedCnt, tw.overlay)
	}
	if !strings.Contains(tw.notice, "!wmux join --code PAIR99") {
		t.Fatalf("expected Codex pairing code in notice, got %q", tw.notice)
	}
}
