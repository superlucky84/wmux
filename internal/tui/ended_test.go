package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
)

func endedTower(t *testing.T, w, h int) (*Tower, *fakeBackend) {
	t.Helper()
	m, f := newTestTower(t, w, h)
	f.snap.Towers[0].Sessions = []controller.SessionSummary{
		{SessionID: "sa", Number: 1, Alias: "A", Provider: "claude", Epoch: 1, Activity: controller.ActivityIdle},
		{SessionID: "sb", Number: 2, Alias: "B", Provider: "codex", Epoch: 3, Activity: controller.ActivityExited, UnreadReply: true},
		{SessionID: "sc", Number: 3, Alias: "C", Provider: "claude", Epoch: 2, Activity: controller.ActivityExited},
		// Excluded by the user but kept in the list on purpose.
		{SessionID: "sd", Number: 4, Alias: "D", Provider: "claude", Epoch: 0, Activity: controller.ActivityExited},
	}
	f.snap.Instructions = []controller.Instruction{
		{ID: "i1", ControllerID: "c1", State: "registered", Target: controller.SessionRef{SessionID: "sc", Epoch: 2}},
		{ID: "i2", ControllerID: "c1", State: "accepted", Target: controller.SessionRef{SessionID: "sc", Epoch: 2}},
		{ID: "i3", ControllerID: "c1", State: "registered", Target: controller.SessionRef{SessionID: "sa", Epoch: 1}},
	}
	return m, f
}

func TestRefreshOffersToRemoveEverySessionWhoseCLIEnded(t *testing.T) {
	m, f := endedTower(t, 130, 34)
	key(m, tea.KeyEscape) // session list
	letter(m, 'R')
	screen := ansi.Strip(m.Render())
	if m.overlay != overlayEnded {
		t.Fatalf("R did not offer to clear the ended sessions:\n%s", screen)
	}
	for _, want := range []string{"종료된 세션 2개", "B (Codex) · ★ 새 응답", "C (Claude) · 대기 지시 1개", "지시 1개는 취소", "다시 열 수 없습니다", "y 모두 정리"} {
		if !strings.Contains(screen, want) {
			t.Errorf("screen lacks %q:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "A (Claude)") || strings.Contains(screen, "D (Claude)") {
		t.Fatalf("offers a running or an excluded session:\n%s", screen)
	}

	// Enter may still be meant for the session list, and Esc keeps everything.
	key(m, tea.KeyEnter)
	if m.overlay != overlayEnded || len(f.called("session.remove")) != 0 {
		t.Fatal("Enter removed the ended sessions")
	}
	key(m, tea.KeyEscape)
	if m.overlay != overlayNone || len(f.called("session.remove")) != 0 {
		t.Fatal("Esc did not keep the ended sessions")
	}

	letter(m, 'R')
	letter(m, 'ㅛ') // y on the Korean layout
	calls := f.called("session.remove")
	if len(calls) != 2 || m.overlay != overlayNone {
		t.Fatalf("remove calls: %+v", calls)
	}
	for i, want := range []struct {
		id    string
		epoch float64
	}{{"sb", 3}, {"sc", 2}} {
		ref, _ := calls[i].params["session"].(map[string]any)
		if calls[i].params["controller_id"] != "c1" || calls[i].params["session_id"] != want.id || calls[i].params["exclude_first"] != true ||
			ref["session_id"] != want.id || ref["epoch"] != want.epoch {
			t.Fatalf("remove call %d: %+v", i, calls[i].params)
		}
	}
	if m.noticeErr || !strings.Contains(m.notice, "2개를 정리했습니다(B, C)") {
		t.Fatalf("notice %q", m.notice)
	}

	f.fail["session.remove"] = errors.New("stale membership")
	letter(m, 'R')
	letter(m, 'y')
	if !m.noticeErr || !strings.Contains(m.notice, "실패 2개") {
		t.Fatalf("failed removal notice %q", m.notice)
	}
}

func TestRefreshOnlyAsksWhenItCanTakeTheKeys(t *testing.T) {
	// Nothing ended: the refresh only reports.
	m, f := newTestTower(t, 130, 34)
	key(m, tea.KeyEscape)
	letter(m, 'R')
	if m.overlay != overlayNone || !strings.Contains(m.notice, "다시 확인했습니다") || strings.Contains(m.notice, "종료된") {
		t.Fatalf("overlay %v notice %q", m.overlay, m.notice)
	}

	// The answer comes after the user began to type, or opened something else, or moved to another tower.
	m, f = endedTower(t, 130, 34)
	msg := m.refreshSessions()()
	typeText(m, "안녕")
	run(m, msg)
	if m.overlay != overlayNone || !strings.Contains(m.notice, "세션 목록에서 R로") || m.input.Value() != "안녕" {
		t.Fatalf("took the keys while typing: overlay %v notice %q input %q", m.overlay, m.notice, m.input.Value())
	}
	key(m, tea.KeyEscape)
	letter(m, '?')
	run(m, msg)
	if m.overlay != overlayHelp {
		t.Fatalf("replaced the open screen: %v", m.overlay)
	}
	key(m, tea.KeyEscape)
	f.snap.Towers = append(f.snap.Towers, controller.TowerSummary{Controller: controller.Controller{ID: "c2", Name: "다른 탑"},
		Sessions: []controller.SessionSummary{{SessionID: "sz", Alias: "Z", Provider: "claude", Epoch: 1, Activity: controller.ActivityExited}}})
	run(m, loadSnapshot(f)())
	msg = m.refreshSessions()()
	m.switchTower("c2", "")
	run(m, msg)
	if m.towerID != "c2" || m.overlay != overlayNone {
		t.Fatalf("offered in another tower: %s %v", m.towerID, m.overlay)
	}

	// An empty input is free: /refresh asks too.
	m, _ = endedTower(t, 130, 34)
	typeText(m, "/refresh")
	key(m, tea.KeyEnter)
	if m.overlay != overlayEnded || m.input.Value() != "" {
		t.Fatalf("/refresh: overlay %v input %q", m.overlay, m.input.Value())
	}
}

func TestEndedListAlwaysShowsWhatHappensAndTheKeys(t *testing.T) {
	for _, size := range [][2]int{{130, 34}, {80, 24}, {40, 17}, {36, 17}} {
		m, f := endedTower(t, size[0], size[1])
		for i := range 30 {
			f.snap.Towers[0].Sessions = append(f.snap.Towers[0].Sessions, controller.SessionSummary{SessionID: fmt.Sprint("x", i),
				Alias: fmt.Sprintf("아주-긴-별칭을-가진-세션-%02d", i), Provider: "antigravity", Epoch: 1, Activity: controller.ActivityExited, UnreadReply: true})
		}
		key(m, tea.KeyEscape)
		letter(m, 'R')
		screen := ansi.Strip(m.Render())
		flat := strings.Join(strings.Fields(strings.NewReplacer("│", " ", "\n", " ").Replace(screen)), "")
		for _, want := range []string{"종료된세션32개", "외", "지시1개는취소됩니다", "다시열수없습니다", "대화기록은지우지않습니다", "y모두정리·Esc/n그대로두기"} {
			if !strings.Contains(flat, want) {
				t.Errorf("%v lacks %q:\n%s", size, want, screen)
			}
		}
	}
}
