package tui

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
)

// RQ-56: a tower without a main warns in its header at every width, and /main picks one.
func TestTowerWithoutMainWarnsAndPicksOne(t *testing.T) {
	m, f := newTestTower(t, 160, 36)
	screen := ansi.Strip(m.Render())
	if !strings.Contains(screen, "⚠ 메인 없음 · /main") {
		t.Fatalf("no warning in the header:\n%s", screen)
	}
	for _, width := range []int{100, 70, 46} { // 46 is the sidebar
		m.width = width
		if head := strings.SplitN(ansi.Strip(m.Render()), "\n", 2)[0]; !strings.Contains(head, "⚠ 메인 없음") || !strings.Contains(head, "공유 OFF") {
			t.Fatalf("width %d header: %q", width, head)
		}
	}
	m.width = 160
	if items := m.paletteItems(); items[0].action != "goto" || items[1].action != "main" {
		t.Fatalf("palette starts with %s, %s", items[0].action, items[1].action)
	}

	typeText(m, "/main")
	key(m, tea.KeyEnter)
	if m.mainForm == nil {
		t.Fatalf("/main did not open the chooser: %q", m.notice)
	}
	screen = ansi.Strip(m.Render())
	if !strings.Contains(screen, "[Claude]") || !strings.Contains(screen, "sonnet") || !strings.Contains(screen, "로그인됨") || strings.Contains(screen, "없음  ") {
		t.Fatalf("chooser:\n%s", screen)
	}
	key(m, tea.KeyDown) // model
	key(m, tea.KeyRight)
	key(m, tea.KeyRight)

	// A refusal stays on the form and keeps the choice.
	f.fail = map[string]error{"tower.set_main": errors.New("로그인이 필요합니다")}
	key(m, tea.KeyEnter)
	if m.mainForm == nil || m.mainForm.submitting || !strings.Contains(ansi.Strip(m.Render()), "로그인이 필요합니다") {
		t.Fatalf("refusal not shown:\n%s", ansi.Strip(m.Render()))
	}
	f.fail = nil
	f.snap.Towers[0].MainProvider, f.snap.Towers[0].MainModel = "claude", "opus"
	key(m, tea.KeyEnter)
	calls := f.called("tower.set_main")
	if len(calls) != 2 || calls[1].params["controller_id"] != "c1" || calls[1].params["main_provider"] != "claude" || calls[1].params["main_model"] != "opus" {
		t.Fatalf("tower.set_main calls: %+v", calls)
	}
	screen = ansi.Strip(m.Render())
	if m.mainForm != nil || strings.Contains(screen, "메인 없음") || !strings.Contains(screen, "메인 Claude / opus") {
		t.Fatalf("after choosing:\n%s", screen)
	}

	// Plain text now goes to the main; /main does not replace it.
	typeText(m, "/main")
	key(m, tea.KeyEnter)
	if m.mainForm != nil || !strings.Contains(m.notice, "이미 Claude / opus") {
		t.Fatalf("/main with a main: %q", m.notice)
	}
	typeText(m, "정리해 줘")
	key(m, tea.KeyEnter)
	if asked := f.called("main.ask"); len(asked) != 1 || asked[0].params["text"] != "정리해 줘" {
		t.Fatalf("main.ask calls: %+v", asked)
	}
	line := eventNames{}.describe(controller.Event{Kind: "controller.main_set", Body: json.RawMessage(`{"main_provider":"claude","main_model":"opus"}`)})
	if !strings.Contains(line, "Claude / opus") {
		t.Fatalf("log line %q", line)
	}
}

func TestMainChooserEscKeepsTheTowerAsItWas(t *testing.T) {
	m, f := newTestTower(t, 120, 30)
	typeText(m, "/main")
	key(m, tea.KeyEnter)
	key(m, tea.KeyEscape)
	if m.mainForm != nil || len(f.called("tower.set_main")) != 0 {
		t.Fatalf("Esc: form %v, calls %d", m.mainForm, len(f.called("tower.set_main")))
	}
}
