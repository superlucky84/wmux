package tui

import (
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
)

func TestTUIRelayPanelToggleAndReset(t *testing.T) {
	m, f := newTestTower(t, 140, 36)
	f.snap.Towers[0].RelayHaltedReason = "최대 릴레이 횟수 도달"
	m.applySnapshot(f.snap)

	// Open /relay panel via slash command.
	typeText(m, "/relay")
	key(m, tea.KeyEnter)
	if m.overlay != overlayAutoRelay {
		t.Fatalf("overlay = %v, want overlayAutoRelay", m.overlay)
	}
	screen := ansi.Strip(m.Render())
	if !strings.Contains(screen, "토큰 자동 릴레이") || !strings.Contains(screen, "정지됨") {
		t.Fatalf("relay panel missing content:\n%s", screen)
	}

	// Toggle auto_relay with 'a', auto_promote with 'p', bump threshold with '+', reset halt with 'r'.
	letter(m, 'a')
	letter(m, 'p')
	letter(m, '+')
	letter(m, 'r')

	cfgCalls := f.called("relay.config")
	if len(cfgCalls) != 3 {
		t.Fatalf("expected 3 relay.config calls, got %d: %+v", len(cfgCalls), cfgCalls)
	}
	if cfgCalls[0].params["auto_relay"] != true {
		t.Fatalf("expected auto_relay=true, got %+v", cfgCalls[0].params)
	}
	if cfgCalls[1].params["auto_promote"] != true {
		t.Fatalf("expected auto_promote=true, got %+v", cfgCalls[1].params)
	}
	if cfgCalls[2].params["threshold_pct"] != float64(6) {
		t.Fatalf("expected threshold_pct=6, got %+v", cfgCalls[2].params)
	}
	if len(f.called("relay.reset")) != 1 {
		t.Fatalf("expected 1 relay.reset call, got %+v", f.called("relay.reset"))
	}

	// Close with Esc.
	key(m, tea.KeyEsc)
	if m.overlay != overlayNone {
		t.Fatalf("overlay after Esc = %v, want overlayNone", m.overlay)
	}

	// Quick slash command /relay off.
	typeText(m, "/relay off")
	key(m, tea.KeyEnter)
	cfgCalls = f.called("relay.config")
	if len(cfgCalls) != 4 || cfgCalls[3].params["auto_relay"] != false {
		t.Fatalf("expected /relay off call, got %+v", cfgCalls)
	}
}

func TestHeadingShowsRelayWithoutOverflow(t *testing.T) {
	m, f := newTestTower(t, 160, 36)
	f.snap.Towers[0].AutoRelay = true
	f.snap.Towers[0].RelayThresholdPct = 7
	f.snap.Towers[0].AutoPromote = true
	m.applySnapshot(f.snap)

	wide := ansi.Strip(m.heading())
	if !strings.Contains(wide, "릴레이 ON(7%)") || !strings.Contains(wide, "자동승격 ON") {
		t.Fatalf("wide heading missing relay pills:\n%s", wide)
	}

	// Narrow width drops optional pills rather than pushing out core sharing/automation state.
	m.width = 72
	narrow := ansi.Strip(m.heading())
	if !strings.Contains(narrow, "공유") {
		t.Fatalf("narrow heading lost core state:\n%s", narrow)
	}

	// Halted reason takes precedence over draining and ON pills on wide screens.
	m.width = 160
	f.snap.Towers[0].RelayDraining = 1
	m.applySnapshot(f.snap)
	draining := ansi.Strip(m.heading())
	if !strings.Contains(draining, "릴레이 정리 중") {
		t.Fatalf("draining heading missing gold pill:\n%s", draining)
	}

	f.snap.Towers[0].RelayHaltedReason = "후보 없음"
	m.applySnapshot(f.snap)
	halted := ansi.Strip(m.heading())
	if !strings.Contains(halted, "⚠ 릴레이 정지") {
		t.Fatalf("halted heading missing warning pill:\n%s", halted)
	}

	// Activity log formats relay & auto-promote events cleanly, including graceful aliases.
	names := eventNames{}
	ev := controller.Event{
		Kind: "relay.completed",
		Body: json.RawMessage(`{"source_alias":"A","target_alias":"B","hop_number":2}`),
	}
	if line := names.describe(ev); !strings.Contains(line, "A → B") || !strings.Contains(line, "#2") {
		t.Fatalf("unexpected relay.completed format: %q", line)
	}
	evGraceful := controller.Event{
		Kind: "relay.completed",
		Body: json.RawMessage(`{"source_alias":"A","target_alias":"B","graceful":true}`),
	}
	if line := names.describe(evGraceful); !strings.Contains(line, "선제 인계 완료 · A → B") {
		t.Fatalf("unexpected graceful relay.completed format: %q", line)
	}
	evAP := controller.Event{
		Kind: "handoff.auto_promoted",
		Body: json.RawMessage(`{"from_alias":"A","to_alias":"B"}`),
	}
	if line := names.describe(evAP); !strings.Contains(line, "A → B") {
		t.Fatalf("unexpected handoff.auto_promoted format: %q", line)
	}
}

func TestTUIRelaySlashValidationOrderAndSwitchTowerReset(t *testing.T) {
	m, f := newTestTower(t, 140, 36)

	// Invalid /relay arguments set noticeErr and do not issue RPC calls (M2).
	for _, bad := range []string{"/relay on abc", "/relay promote maybe", "/relay off extra", "/relay order"} {
		before := len(f.called("relay.config"))
		typeText(m, bad)
		key(m, tea.KeyEnter)
		if !m.noticeErr || len(f.called("relay.config")) != before {
			t.Fatalf("%q should error without calling relay.config: noticeErr=%v notice=%q calls=%d", bad, m.noticeErr, m.notice, len(f.called("relay.config")))
		}
	}

	// /relay order B,A and /relay order auto update order cleanly (M2).
	typeText(m, "/relay order B,A")
	key(m, tea.KeyEnter)
	calls := f.called("relay.config")
	if len(calls) != 1 {
		t.Fatalf("expected 1 relay.config call for order, got %d", len(calls))
	}
	if ord, ok := calls[0].params["order"].([]any); !ok || len(ord) != 2 || ord[0] != "B" || ord[1] != "A" {
		t.Fatalf("unexpected order payload: %+v", calls[0].params["order"])
	}

	typeText(m, "/relay order auto")
	key(m, tea.KeyEnter)
	calls = f.called("relay.config")
	if len(calls) != 2 {
		t.Fatalf("expected 2 relay.config calls, got %d", len(calls))
	}
	if ord, ok := calls[1].params["order"].([]any); !ok || len(ord) != 0 {
		t.Fatalf("expected empty order slice on auto, got %#v", calls[1].params["order"])
	}

	// Opening /relay overlay then switching tower clears cached autoRelay state and closes overlay (M2).
	typeText(m, "/relay")
	key(m, tea.KeyEnter)
	if m.overlay != overlayAutoRelay || !m.autoRelayLoaded {
		t.Fatalf("expected overlayAutoRelay loaded, got overlay=%v loaded=%v", m.overlay, m.autoRelayLoaded)
	}
	m.switchTower("other-tower", "")
	if m.overlay != overlayNone || m.autoRelayLoaded || m.autoRelay.ControllerID != "" {
		t.Fatalf("switchTower did not reset autoRelay overlay state: overlay=%v loaded=%v status=%+v", m.overlay, m.autoRelayLoaded, m.autoRelay)
	}
}
