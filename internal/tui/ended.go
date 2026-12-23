package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
)

// Clearing ended sessions (DC-65): after a state refresh the tower offers to remove, in one step, the sessions whose
// CLI is gone. It always asks: after the Mac restarts every session has ended, and a removed one can no longer be
// resumed with `u`.

type refreshedMsg struct {
	towerID   string
	refreshed int
	snap      controller.Snapshot
	err       error
}

func (t *Tower) refreshSessions() tea.Cmd {
	backend, towerID := t.backend, t.towerID
	return func() tea.Msg {
		var out map[string]int
		msg := refreshedMsg{towerID: towerID}
		if msg.err = call(backend, 10*time.Second, "session.refresh", map[string]any{"controller_id": towerID}, &out); msg.err != nil {
			return msg
		}
		msg.refreshed = out["refreshed"]
		msg.err = call(backend, 10*time.Second, "snapshot", struct{}{}, &msg.snap)
		return msg
	}
}

// endedSessions lists the members whose CLI is known to be gone. A session the user excluded but kept in the list is
// not one of them.
func endedSessions(list []controller.SessionSummary) []controller.SessionSummary {
	var out []controller.SessionSummary
	for _, s := range list {
		if s.Epoch > 0 && s.Activity == controller.ActivityExited {
			out = append(out, s)
		}
	}
	return out
}

func (t *Tower) applyRefreshed(msg refreshedMsg) {
	notice := "세션 상태 " + itoa(msg.refreshed) + "개를 다시 확인했습니다"
	ended := endedSessions(t.sessions())
	switch {
	case msg.towerID != t.towerID || len(ended) == 0:
	case t.modalOpen() || t.focus == focusInput && t.input.Value() != "":
		// The answer arrives a moment after the key: it must not take the keys of something the user went on to.
		notice += " · 종료된 세션 " + itoa(len(ended)) + "개는 세션 목록에서 R로 정리할 수 있습니다"
	default:
		t.ended, t.overlay = ended, overlayEnded
	}
	t.setNotice(notice, false)
}

// modalOpen reports whether something other than the three columns has the keys.
func (t *Tower) modalOpen() bool {
	return t.overlay != overlayNone || t.invite != nil || t.launch != nil || t.cont != nil || t.rename != nil || t.role != nil ||
		t.mainForm != nil || t.notify != nil || t.tmpl != nil || t.relay != nil || t.prefix
}

func (t *Tower) endedKey(s string) tea.Cmd {
	switch s {
	case "y": // not Enter: the screen opens a moment after `R`, when Enter may be meant for the session list
		list := t.ended
		t.ended, t.overlay = nil, overlayNone
		return t.removeEnded(list)
	case "esc", "q", "n":
		t.ended, t.overlay = nil, overlayNone
		t.setNotice("종료된 세션을 그대로 두었습니다.", false)
	}
	return nil
}

// removeEnded removes each listed session at the epoch the user saw: one resumed meanwhile is refused by the daemon.
func (t *Tower) removeEnded(list []controller.SessionSummary) tea.Cmd {
	backend, towerID := t.backend, t.towerID
	return func() tea.Msg {
		var removed, failed []string
		for _, s := range list {
			err := call(backend, 10*time.Second, "session.remove", map[string]any{"controller_id": towerID, "session_id": s.SessionID,
				"session": controller.SessionRef{SessionID: s.SessionID, Epoch: s.Epoch}, "exclude_first": true}, nil)
			if err != nil {
				failed = append(failed, s.Alias+": "+err.Error())
				continue
			}
			removed = append(removed, s.Alias)
		}
		notice := fmt.Sprintf("종료된 세션 %d개를 정리했습니다(%s)", len(removed), strings.Join(removed, ", "))
		if len(failed) > 0 {
			notice = fmt.Sprintf("종료된 세션 %d개 중 %d개를 정리했습니다 · 실패 %d개(%s)", len(list), len(removed), len(failed), strings.Join(failed, "; "))
		}
		return batchDoneMsg{towerID: towerID, notice: notice, isErr: len(failed) > 0}
	}
}

func (t *Tower) endedView() string {
	waiting := map[string]int{}
	total := 0
	for _, in := range t.snap.Instructions {
		switch in.State {
		case "registered", "waiting_condition", "waiting_target", "not_sent":
			waiting[in.Target.SessionID]++
		}
	}
	for _, s := range t.ended {
		total += waiting[s.SessionID]
	}
	width := max(10, t.width-8)
	wrap := func(s string) []string { return strings.Split(ansi.Wrap(s, width, ""), "\n") }
	head := wrap(fmt.Sprintf("CLI가 종료된 세션 %d개를 목록에서 정리할까요?", len(t.ended)))
	var notes []string
	if total > 0 {
		notes = append(notes, wrap(fmt.Sprintf("• 보내지 않은 지시 %d개는 취소됩니다.", total))...)
	}
	notes = append(notes, wrap("• 정리한 세션은 u(대화 재개)로 다시 열 수 없습니다.")...)
	notes = append(notes, wrap("• CLI에 저장된 대화 기록은 지우지 않습니다.")...)
	keys := wrap("y 모두 정리  ·  Esc/n 그대로 두기")
	for i := range keys {
		keys[i] = dim(keys[i])
	}

	// The panel keeps height-6 body lines. The list gives way first, then the blank lines, so that what happens and
	// the keys always show.
	gap := []string{""}
	room := t.height - 6 - len(head) - len(notes) - len(keys)
	if room-3 >= min(len(t.ended), 2) {
		room -= 3
	} else {
		gap = nil
	}
	rows := t.ended
	if len(rows) > room {
		rows = rows[:max(0, room-1)]
	}
	lines := append(head, gap...)
	for _, s := range rows {
		line := "  " + s.Alias + " (" + providerLabel(s.Provider) + ")"
		if s.UnreadReply {
			line += lipgloss.NewStyle().Foreground(green).Render(" · ★ 새 응답")
		}
		if n := waiting[s.SessionID]; n > 0 {
			line += lipgloss.NewStyle().Foreground(gold).Render(fmt.Sprintf(" · 대기 지시 %d개", n))
		}
		lines = append(lines, ansi.Truncate(line, width, "…"))
	}
	if hidden := len(t.ended) - len(rows); hidden > 0 {
		lines = append(lines, dim(fmt.Sprintf("  외 %d개", hidden)))
	}
	lines = append(lines, gap...)
	lines = append(lines, notes...)
	lines = append(lines, gap...)
	lines = append(lines, keys...)
	return t.overlayBox("종료된 세션 정리", strings.Join(lines, "\n"))
}
