package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/store"
)

func TestNotifyOverlayViaPaletteAndToggle(t *testing.T) {
	m, f := newTestTower(t, 120, 32)
	typeText(m, "유지할 초안")

	// Open command palette with Ctrl+K, search "알림", and press Enter.
	ctrl(m, 'k')
	typeText(m, "알림")
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "/notify") {
		t.Fatalf("palette missing /notify:\n%s", screen)
	}
	key(m, tea.KeyEnter)
	if m.notify == nil || m.notify.loading || !m.notify.loaded {
		t.Fatalf("notify overlay not loaded: %+v", m.notify)
	}
	screen := ansi.Strip(m.Render())
	if !strings.Contains(screen, "알림 설정") || !strings.Contains(screen, "macOS 알림") || !strings.Contains(screen, "최종 보고 도착") {
		t.Fatalf("notify overlay missing expected items:\n%s", screen)
	}

	// Move down twice (enabled -> tmux -> macos) and toggle macOS on with Enter.
	key(m, tea.KeyDown)
	key(m, tea.KeyDown)
	key(m, tea.KeyEnter)
	if f.notify == nil || !f.notify.MacOS || !f.notify.Tmux || !f.notify.Enabled {
		t.Fatalf("macOS toggle did not persist: %+v", f.notify)
	}

	// Move down 3 more times (waiting -> response -> report) and toggle report off with Space.
	key(m, tea.KeyDown)
	key(m, tea.KeyDown)
	key(m, tea.KeyDown)
	key(m, tea.KeySpace)
	if slices.Contains(f.notify.Events, "report") {
		t.Fatalf("report event was not disabled: %+v", f.notify.Events)
	}

	// Press r (or Korean ㄱ) to reset to defaults.
	letter(m, 'ㄱ')
	want := store.DefaultNotifySettings()
	if f.notify.MacOS || !slices.Equal(f.notify.Events, want.Events) {
		t.Fatalf("reset did not restore defaults: got %+v want %+v", f.notify, want)
	}

	// Korean navigation (ㅓ=j, ㅏ=k) and quit (ㅂ=q) preserve draft.
	letter(m, 'ㅓ')
	letter(m, 'ㅏ')
	letter(m, 'ㅂ')
	if m.notify != nil {
		t.Fatal("notify overlay did not close on Korean q (ㅂ)")
	}
	if m.input.Value() != "유지할 초안" {
		t.Fatalf("draft changed after closing notify overlay: %q", m.input.Value())
	}
}

func TestNotifySlashCommandsAndTypoPreservesInput(t *testing.T) {
	m, f := newTestTower(t, 120, 30)

	// Invalid target keeps input intact so user can fix the typo.
	typeText(m, "/notify on macso")
	key(m, tea.KeyEnter)
	if m.input.Value() != "/notify on macso" {
		t.Fatalf("typo cleared input unexpectedly: %q", m.input.Value())
	}
	if !m.noticeErr {
		t.Fatalf("expected error notice for typo, got %q", m.notice)
	}
	m.input.Reset()

	// Quick slash toggle: /notify on macos
	typeText(m, "/notify on macos")
	key(m, tea.KeyEnter)
	if m.input.Value() != "" {
		t.Fatalf("slash command did not clear input: %q", m.input.Value())
	}
	if f.notify == nil || !f.notify.MacOS {
		t.Fatalf("quick /notify on macos failed: %+v", f.notify)
	}

	// Quick slash toggle: /notify off report
	typeText(m, "/notify off report")
	key(m, tea.KeyEnter)
	if slices.Contains(f.notify.Events, "report") {
		t.Fatalf("quick /notify off report failed: %+v", f.notify.Events)
	}

	// Quick /notify reset restores defaults.
	typeText(m, "/notify reset")
	key(m, tea.KeyEnter)
	if f.notify.MacOS || !slices.Contains(f.notify.Events, "report") {
		t.Fatalf("/notify reset failed: %+v", f.notify)
	}

	// Korean /알림 opens interactive overlay.
	typeText(m, "/알림")
	key(m, tea.KeyEnter)
	if m.notify == nil || !m.notify.loaded {
		t.Fatal("/알림 did not open loaded overlay")
	}
	key(m, tea.KeyEscape)
}

func TestNotifyLoadFailureBlocksOverwriteAndBackgroundSaveErrorSurfaces(t *testing.T) {
	m, f := newTestTower(t, 100, 20) // also exercises tight/compact layout (< 22 rows)
	f.fail["notify.get"] = errors.New("daemon timeout")

	// Opening when notify.get fails must NOT allow Space/Enter to overwrite settings with defaults.
	typeText(m, "/notify")
	key(m, tea.KeyEnter)
	if m.notify == nil || m.notify.loaded {
		t.Fatalf("expected unloaded error form, got %+v", m.notify)
	}
	screen := ansi.Strip(m.Render())
	if !strings.Contains(screen, "다시 불러오기") || strings.Contains(screen, "macOS 알림") {
		t.Fatalf("failed load should not render fake default rows:\n%s", screen)
	}
	key(m, tea.KeyEnter)
	key(m, tea.KeySpace)
	if len(f.called("notify.set")) != 0 {
		t.Fatalf("toggle while unloaded triggered notify.set: %+v", f.called("notify.set"))
	}

	// Press r to retry notify.get once daemon recovers.
	delete(f.fail, "notify.get")
	letter(m, 'r')
	if !m.notify.loaded {
		t.Fatalf("retry load did not succeed: %+v", m.notify)
	}
	compactScreen := ansi.Strip(m.Render())
	if !strings.Contains(compactScreen, "macOS 알림") || !strings.Contains(compactScreen, "Esc") {
		t.Fatalf("compact height screen clipped essential content:\n%s", compactScreen)
	}

	// If modal closes while save is in flight, a save error still surfaces via t.notice.
	form := m.notify
	key(m, tea.KeyEscape)
	m.Update(notifySavedMsg{form: form, err: errors.New("disk full")})
	if !m.noticeErr || !strings.Contains(m.notice, "disk full") {
		t.Fatalf("expected background save error in notice, got notice=%q err=%v", m.notice, m.noticeErr)
	}
}
