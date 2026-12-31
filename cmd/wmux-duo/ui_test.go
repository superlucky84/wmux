//go:build duo

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/store"
)

func TestEventScreen(t *testing.T) {
	dir := t.TempDir()
	m := newEventUI(t.Context(), store.EventTower{Demo: true, Project: dir, Name: "sample"}, nil)
	key := func(code rune) {
		t.Helper()
		_, cmd := m.Update(tea.KeyPressMsg{Code: code})
		for cmd != nil {
			_, cmd = m.Update(cmd())
		}
	}
	key(tea.KeyEnter)
	m.input.SetValue("인사말")
	key(tea.KeyEnter)
	if m.flow.pending.ID != "" {
		t.Fatal("sent before confirmation")
	}
	key('y')
	if m.flow.ticket == "" || strings.Contains(m.View().Content, m.flow.ticket) {
		t.Fatal(m.View().Content)
	}
	key(tea.KeyEnter)
	if m.page != "files" {
		t.Fatal(m.page)
	}
	key(tea.KeyEnter)
	if m.page != "confirm" {
		t.Fatal(m.page)
	}
	key('y')
	if m.flow.ticket == "" || m.flow.revisions != 1 {
		t.Fatal(m.View().Content)
	}
	if b, e := os.ReadFile(filepath.Join(dir, "hello.txt")); e != nil || string(b) != "안녕하세요!\n" {
		t.Fatal(e, string(b))
	}
}

func TestExactPathsAndTestGate(t *testing.T) {
	dir := t.TempDir()
	for path, data := range map[string]string{"IMPLEMENT.md": "## Phase 1 — first\n## Phase 2 — second", " report.txt ": "wanted", "report.txt": "private"} {
		if e := os.WriteFile(filepath.Join(dir, path), []byte(data), 0600); e != nil {
			t.Fatal(e)
		}
	}
	m := newEventUI(t.Context(), store.EventTower{Project: dir, Demo: true}, nil)
	if err := m.flow.plan("IMPLEMENT.md"); err != nil {
		t.Fatal(err)
	}
	m.choose(option{action: "phase", value: "1"})
	m.selected = nil
	for _, item := range m.items {
		if item.action == "file" && item.value == " report.txt " {
			m.choose(item)
			break
		}
	}
	m.choose(option{action: "submit"})
	if !strings.Contains(m.View().Content, `" report.txt "`) {
		t.Fatal(m.View().Content)
	}
	cmd := m.confirmNow()
	if !strings.Contains(m.flow.prompt(), "wanted") || strings.Contains(m.flow.prompt(), "private") {
		t.Fatal(m.flow.prompt())
	}
	for cmd != nil {
		_, cmd = m.Update(cmd())
	}
	for name, want := range map[string]string{" report.txt ": "안녕하세요!\n", "report.txt": "private"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(b) != want {
			t.Fatal(name, string(b), err)
		}
	}
	if m.items[0].action != "tested" || strings.Contains(m.View().Content, "Phase 2") {
		t.Fatal(m.items)
	}
	m.choose(m.items[0])
	m.confirmNow()
	if m.items[0].action != "phase" || m.items[0].value != "2" {
		t.Fatal(m.items)
	}
	m.confirm("revise", "retry")
	for cmd = m.confirmNow(); cmd != nil; {
		_, cmd = m.Update(cmd())
	}
	if m.flow.canAdvance() {
		t.Fatal("revised content requires retest")
	}
}

func TestErrorDetailsAndRecovery(t *testing.T) {
	home := t.TempDir()
	record, err := store.NewEventTower(home, "demo", "", true, store.EventTeam{})
	if err != nil {
		t.Fatal(err)
	}
	record.TeamHome = filepath.Join(home, "missing")
	record.Project = record.TeamHome
	if _, err = openEventTeam(t.Context(), home, &record); err == nil {
		t.Fatal("lost team opened")
	}
	m := newEventUI(t.Context(), record, nil)
	m.width, m.height = 38, 15
	msg := strings.Repeat("partial write failure ", 25) + "applied.txt"
	m.flow.pending = request{ID: "one"}
	m.Update(result{event: m.flow.pending, err: errors.New(msg)})
	if m.page != "read" || m.preview != msg {
		t.Fatal(m.preview)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m.choose(m.items[0])
	if m.preview != msg {
		t.Fatal("lost error details")
	}
	m.recovery = true
	m.home = home
	m.menu()
	for _, item := range m.items {
		if item.action == "goal" || item.action == "stop" {
			t.Fatal(item)
		}
	}
	m.choose(m.items[len(m.items)-1])
	if len(store.EventTowers(home)) != 1 {
		t.Fatal("forgot without confirmation")
	}
	m.confirmNow()
	if len(store.EventTowers(home)) != 0 {
		t.Fatal("bookmark still present")
	}
}

func TestTrioReadiness(t *testing.T) {
	team := store.EventTeam{}.Defaults()
	team.Developer = team.Designer
	m := newEventUI(t.Context(), store.EventTower{Team: team}, nil)
	for i, role := range team.Roles() {
		m.roles = append(m.roles, daemon.DuoRole{Role: role.Role, Connected: i != 2})
		if m.connected() {
			t.Fatal("partial team ready")
		}
	}
	m.roles[2].Connected = true
	if !m.connected() || m.flow.mode != store.EventTrio || !strings.Contains(m.View().Content, "개발자") {
		t.Fatal(m.View().Content)
	}
}

func TestCrossReviewScreen(t *testing.T) {
	team := store.EventTeam{CrossReview: true, Designer: store.EventModel{Provider: "codex"}, Developer: store.EventModel{Provider: "claude"}}
	m := newEventUI(t.Context(), store.EventTower{Project: t.TempDir(), Team: team}, nil)
	for _, r := range team.Roles() {
		m.roles = append(m.roles, daemon.DuoRole{Role: r.Role, Provider: r.Provider, Connected: true})
	}
	m.menu()
	if !m.connected() || m.flow.mode != store.EventCrossReview || !strings.Contains(m.View().Content, "2인 교차 리뷰") {
		t.Fatal(m.View().Content)
	}
	f := m.flow
	if err := f.begin("goal"); err != nil {
		t.Fatal(err)
	}
	if m.roleTitle(reviewer) != "B 설계 리뷰" {
		t.Fatal(m.roleTitle(reviewer))
	}
	submit := func(a reply) {
		t.Helper()
		if err := f.accept(t.Context(), f.pending, a); err != nil {
			t.Fatal(err)
		}
	}
	submit(reply{Body: "## Phase 1 — first"})
	submit(reply{Verdict: "approve", Feedback: "설계 확인"})
	if err := f.decide("approve", f.ticket, "1 out.txt"); err != nil {
		t.Fatal(err)
	}
	if m.roleTitle(reviewer) != "A 구현 리뷰" {
		t.Fatal(m.roleTitle(reviewer))
	}
	submit(reply{Body: "implementation"})
	submit(reply{Verdict: "approve", Feedback: "구현 확인"})
	m.choose(option{action: "read"})
	if !strings.Contains(m.preview, "B · 승인\n│ 설계 확인") || !strings.Contains(m.preview, "A · 승인\n│ 구현 확인") {
		t.Fatal(m.preview)
	}
}

func TestCrossReviewLimitScreen(t *testing.T) {
	team := store.EventTeam{CrossReview: true, Designer: store.EventModel{Provider: "codex"}, Developer: store.EventModel{Provider: "claude"}}
	m := newEventUI(t.Context(), store.EventTower{Project: t.TempDir(), Team: team}, nil)
	f := m.flow
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	check(f.begin("goal"))
	submit := func(a reply) { t.Helper(); check(f.accept(t.Context(), f.pending, a)) }
	submit(reply{Body: "## Phase 1 — first"})
	submit(reply{Verdict: "approve", Feedback: "설계확인"})
	check(f.decide("approve", f.ticket, "1 output.txt"))
	for i := 0; i < 3; i++ {
		submit(reply{Body: "draft"})
		submit(reply{Verdict: "revise", Feedback: "수정필요"})
	}
	submit(reply{Body: "edited"})
	last := "검토의견\nA · 승인\n사용자 · 수정 요청\n" + strings.Repeat("긴문장", 600) + "\n마지막줄"
	_, cmd := m.Update(result{event: f.pending, answer: reply{Verdict: "revise", Feedback: last}})
	if cmd != nil || !f.limitReached || f.revisions != 3 || f.ticket != "" || f.pending.ID != "" || f.feedback != last || len(f.phaseReviews) != 4 || f.phaseReviews[3].Decision != "revise" {
		t.Fatal("revision limit did not stop safely")
	}
	for _, width := range []int{100, 32, 65} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 16})
		for _, want := range []string{"마지막 반려 사유", "│ 마지막줄", "│ A · 승인", "│ 사용자 · 수정 요청", "B · 승인\n│ 설계확인", "A · 수정 요청\n│ 검토의견"} {
			if !strings.Contains(m.preview, want) {
				t.Fatalf("missing %q at width %d", want, width)
			}
		}
		for _, line := range strings.Split(m.preview, "\n") {
			if strings.HasPrefix(line, "│ ") && ansi.StringWidth(line) > width-6 {
				t.Fatalf("quote overflows width %d: %q", width, line)
			}
			if strings.Contains(line, "긴") && !strings.HasPrefix(line, "│ ") || line == "A · 승인" || line == "사용자 · 수정 요청" {
				t.Fatal("unquoted review", line)
			}
		}
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.items[0].action != "read" {
		t.Fatal(m.items)
	}
	for _, it := range m.items {
		switch it.action {
		case "tested", "phase", "note", "finish":
			t.Fatal(it)
		}
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.page != "review" || !strings.Contains(m.preview, "마지막줄") {
		t.Fatal("last review inaccessible")
	}
	check(f.begin("next"))
	m.menu()
	if m.preview != "" || f.limitReached || len(f.phaseReviews) != 0 || len(f.designReviews) != 0 || m.items[0].action == "read" {
		t.Fatal("stale review")
	}
}
