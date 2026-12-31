package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/superlucky84/wmux/internal/store"
)

func samplePlan(t *testing.T) plan {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "docs with spaces")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range documents {
		if err = os.WriteFile(filepath.Join(dir, name), []byte("# Guide\n~~~\n## Phase 2 — example\n~~~\n## Phase 2 — build\n## Phase 4 — verify\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return plan{Version: 1, Project: root, Folder: dir, Phase: "2", External: true, Builder: store.EventModel{Provider: "codex", Effort: "medium"}, Reviewer: store.EventModel{Provider: "claude", Effort: "low"}}
}
func TestDocumentSelection(t *testing.T) {
	p := samplePlan(t)
	preview, err := inspectPlan(p)
	if err != nil || len(preview.Phases) != 2 || len(preview.Files) != 4 {
		t.Fatal(preview, err)
	}
	dst := filepath.Join(t.TempDir(), "event-v2", "last.json")
	if err := savePlan(dst, p, preview); err != nil {
		t.Fatal(err)
	}
	if got, err := readPlan(dst); err != nil || got != p {
		t.Fatal(got, err)
	}
	if len(store.EventTowers(filepath.Dir(filepath.Dir(dst)))) != 0 {
		t.Fatal("legacy reader saw V2")
	}
	if err := os.WriteFile(filepath.Join(p.Folder, "DESIGN.md"), []byte("revised"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := savePlan(dst, p, preview); err == nil || !strings.Contains(err.Error(), "변경") {
		t.Fatal("stale preview", err)
	}
	path := filepath.Join(p.Folder, "IMPLEMENT.md")
	for _, bad := range []string{"# No plan", "## Phase 2\n## Phase 2", "## Phase 3", "## Phase 2\n```"} {
		if err = os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if err = savePlan(dst, p, preview); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err = inspectPlan(p); err == nil || !strings.Contains(err.Error(), "IMPLEMENT.md") {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err = os.WriteFile(outside, []byte("## Phase 2"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	if _, err = inspectPlan(p); err == nil {
		t.Fatal("escaped project")
	}
}

func TestSetupKeys(t *testing.T) {
	p := samplePlan(t)
	path := filepath.Join(t.TempDir(), "state", "last.json")
	f := newSetup(path, p.Project)
	press := func(code rune) { f.Update(tea.KeyPressMsg{Code: code}) }
	f.p = p
	f.refresh()
	f.edit()
	press(tea.KeyEscape)
	if f.ready {
		t.Fatal("cancel created a team")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	press(tea.KeyTab)
	press(tea.KeyTab)
	press(tea.KeyRight)
	if f.p.Phase != "4" {
		t.Fatal(f.p)
	}
	press(tea.KeyTab)
	press(tea.KeyRight)
	if f.p.External {
		t.Fatal("switch designer")
	}
	for range 3 {
		press(tea.KeyTab)
	}
	press(tea.KeyLeft)
	if f.p.Designer.Effort != "xhigh" {
		t.Fatal(f.p)
	}
	for range 7 {
		press(tea.KeyTab)
	}
	press(tea.KeyEnter)
	if !f.ready {
		t.Fatal(f.focus, f.notice)
	}
	saved := f.p
	f = newSetup(path, p.Project)
	press(tea.KeyF3)
	if f.ready || f.p != saved || f.focus != phaseField {
		t.Fatal("restore must require confirmation", f.p)
	}
	press(tea.KeyTab)
	press(tea.KeyLeft)
	press(tea.KeyTab)
	if f.focus != firstAgent+3 || !f.p.External || f.p.Designer != (store.EventModel{}) {
		t.Fatal(f.p)
	}
}

func TestConfiguredTeam(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip(err)
	}
	ctx := t.Context()
	for _, external := range []bool{true, false} {
		p := samplePlan(t)
		p.External = external
		count := 2
		if !external {
			p.Designer = store.EventModel{Provider: "codex", Effort: "xhigh"}
			count++
		}
		err := withPlan(ctx, &p, func(d *lab) error {
			if len(d.team.members) != count {
				t.Fatal("wrong size")
			}
			if err := d.ask(t, "event", "status", "Phase 2"); err != nil {
				return err
			}
			if err := d.ask(t, "event", "send", "잠금"); err != nil {
				return err
			}
			if err := d.ask(t, "b", "status", "medium"); err != nil {
				return err
			}
			if external {
				if d.bridge.connect("other", p.Project, d.original) {
					t.Fatal("duplicate connection")
				}
				if err := d.ask(t, "event", "unlink", "일반 A 유지"); err != nil {
					return err
				}
			} else if err := d.ask(t, "d", "status", "xhigh"); err != nil {
				return err
			}
			if err := d.ask(t, "event", "stop", "종료 예정"); err != nil {
				return err
			}
			if err := d.ask(t, "event", "confirm", "종료 완료"); err != nil {
				return err
			}
			_, err := d.observe(ctx)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestCompoundPhases(t *testing.T) {
	data, err := os.ReadFile("../../docs/IMPLEMENT.md")
	if err != nil {
		t.Fatal(err)
	}
	got, err := phases(string(data))
	if err != nil || len(got) != strings.Count("\n"+string(data), "\n## Phase ") {
		t.Fatal(len(got), err)
	}
	for _, bad := range []string{"8?", "8a\n## Phase 8A", "8..1", "?"} {
		if _, err := phases("## Phase 1\n## Phase " + bad); err == nil {
			t.Fatal(bad)
		}
	}
	got, err = phases("## Phase 8H1\n## Phase 8.1\n## Phase 8A")
	if err != nil || len(got) != 3 || got[1].Number != "8.1" {
		t.Fatal(got, err)
	}
}
