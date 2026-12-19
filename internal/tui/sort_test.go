package tui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
)

func TestSessionSortGroupingHeadersShortcutsAndManualMove(t *testing.T) {
	m, f := newTestTower(t, 140, 34)
	f.snap.Towers[0].SessionSort = controller.SessionSortTmux
	f.snap.Towers[0].Sessions[0].TmuxSession = "alpha"
	f.snap.Towers[0].Sessions[1].TmuxSession = "beta"
	f.snap.Towers[0].Sessions[0].ProjectRoot = "/work/proj-a"
	f.snap.Towers[0].Sessions[1].ProjectRoot = "/work/proj-b"
	m.applySnapshot(f.snap)

	screen := ansi.Strip(m.Render())
	for _, want := range []string{"tmux별", "▸ tmux: alpha", "▸ tmux: beta"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("tmux-grouped session list missing %q:\n%s", want, screen)
		}
	}

	// Project grouping renders project headers.
	f.snap.Towers[0].SessionSort = controller.SessionSortProject
	m.applySnapshot(f.snap)
	screen = ansi.Strip(m.Render())
	for _, want := range []string{"프로젝트별", "▸ proj-a", "▸ proj-b"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("project-grouped session list missing %q:\n%s", want, screen)
		}
	}

	// Default created mode shows tmux:<name> in card meta line.
	f.snap.Towers[0].SessionSort = controller.SessionSortCreated
	m.applySnapshot(f.snap)
	screen = ansi.Strip(m.Render())
	if !strings.Contains(screen, "tmux:alpha") {
		t.Fatalf("created mode card missing tmux:alpha meta:\n%s", screen)
	}

	// Slash command /sort tmux and invalid /sort bad.
	typeText(m, "/sort tmux")
	key(m, tea.KeyEnter)
	sortCalls := f.called("tower.sort")
	if len(sortCalls) != 1 || sortCalls[0].params["session_sort"] != "tmux" {
		t.Fatalf("unexpected tower.sort calls for /sort tmux: %+v", sortCalls)
	}

	typeText(m, "/sort nope")
	key(m, tea.KeyEnter)
	if !m.noticeErr || len(f.called("tower.sort")) != 1 {
		t.Fatalf("invalid /sort should not call RPC: err=%v calls=%d", m.noticeErr, len(f.called("tower.sort")))
	}

	// Session list 's' cycles sort mode (created -> tmux), and 'J'/'K' call session.move.
	key(m, tea.KeyTab) // focus sessions (A selected at index 0)
	letter(m, 's')
	sortCalls = f.called("tower.sort")
	if len(sortCalls) != 2 || sortCalls[1].params["session_sort"] != "tmux" {
		t.Fatalf("expected 's' to cycle created -> tmux, got %+v", sortCalls)
	}

	letter(m, 'J')
	moveCalls := f.called("session.move")
	if len(moveCalls) != 1 || moveCalls[0].params["session_id"] != "sa" || moveCalls[0].params["index"] != float64(1) {
		t.Fatalf("expected 'J' to move A to index 1, got %+v", moveCalls)
	}

	// Activity log formatting for controller.session_sort and session.moved.
	names := eventNames{aliases: map[string]string{"sa": "A"}}
	stamp := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC).Format(controller.StampFormat)
	sortLine := names.describe(controller.Event{
		Kind: "controller.session_sort", Body: json.RawMessage(`{"session_sort":"tmux"}`), CreatedAt: stamp,
	})
	if !strings.Contains(sortLine, "세션 목록 정렬 변경: tmux 세션별") {
		t.Fatalf("session_sort format = %q", sortLine)
	}
	moveLine := names.describe(controller.Event{
		Kind: "session.moved", Subject: "sa", Body: json.RawMessage(`{"session_id":"sa","alias":"A","index":1}`), CreatedAt: stamp,
	})
	if !strings.Contains(moveLine, "A 세션 위치 이동 (#2)") {
		t.Fatalf("session.moved format = %q", moveLine)
	}

	// Internal session.tmux_updated triggers snapshot refresh without polluting timeline entries.
	entriesBefore := len(m.entries)
	m.appendEvent(controller.Event{
		Kind: "session.tmux_updated", Subject: "sa", Body: json.RawMessage(`{"session_id":"sa","tmux_session":"renamed"}`), CreatedAt: stamp,
	})
	if len(m.entries) != entriesBefore {
		t.Fatalf("session.tmux_updated polluted timeline: before=%d after=%d", entriesBefore, len(m.entries))
	}

	// Case-sensitive tmux session names (Work vs work) stay in distinct groups; colliding project basenames disambiguate.
	f.snap.Towers[0].SessionSort = controller.SessionSortTmux
	f.snap.Towers[0].Sessions[0].TmuxSession = "Work"
	f.snap.Towers[0].Sessions[1].TmuxSession = "work"
	m.applySnapshot(f.snap)
	screen = ansi.Strip(m.Render())
	if !strings.Contains(screen, "▸ tmux: Work") || !strings.Contains(screen, "▸ tmux: work") {
		t.Fatalf("case-sensitive tmux groups merged:\n%s", screen)
	}

	f.snap.Towers[0].SessionSort = controller.SessionSortProject
	f.snap.Towers[0].Sessions[0].ProjectRoot = "/work/v1/app/"
	f.snap.Towers[0].Sessions[1].ProjectRoot = "/work/v2/app"
	m.applySnapshot(f.snap)
	screen = ansi.Strip(m.Render())
	if !strings.Contains(screen, "▸ v1/app") || !strings.Contains(screen, "▸ v2/app") {
		t.Fatalf("colliding project basenames not disambiguated:\n%s", screen)
	}

	// Mid-group viewport continuity: scrolling to a second card in the same group preserves its group header when height allows.
	f.snap.Towers[0].SessionSort = controller.SessionSortTmux
	f.snap.Towers[0].Sessions[0].TmuxSession = "shared"
	f.snap.Towers[0].Sessions[1].TmuxSession = "shared"
	m.applySnapshot(f.snap)
	m.selected = "sb"
	m.sessionTop = 1
	out, above, _ := m.sessionListView(30, 5)
	if above != 1 || !strings.Contains(ansi.Strip(out), "▸ tmux: shared") {
		t.Fatalf("expected mid-group header preserved on scrolled viewport: above=%d\n%s", above, ansi.Strip(out))
	}
}
