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

// promotePreviewMsg carries what `p` would promote, read before anything changes (DC-61).
type promotePreviewMsg struct {
	preview controller.PromotePreview
	err     error
}

// loadPromote asks the daemon what promoting the instruction would send.
func (t *Tower) loadPromote(insID string) tea.Cmd {
	backend, towerID := t.backend, t.towerID
	return func() tea.Msg {
		var p controller.PromotePreview
		err := call(backend, 10*time.Second, "instruction.promote_preview", map[string]any{
			"controller_id": towerID, "instruction_id": insID,
		}, &p)
		return promotePreviewMsg{preview: p, err: err}
	}
}

// promoteKey handles the confirm overlay: Enter or y promotes exactly the reply shown, Esc or n closes it.
func (t *Tower) promoteKey(s string) tea.Cmd {
	p := t.promote
	switch s {
	case "esc", "n", "q":
		t.overlay, t.promote = overlayNone, nil
		return nil
	case "enter", "y":
		t.overlay, t.promote = overlayNone, nil
		if p == nil {
			return nil
		}
		backend, towerID := t.backend, t.towerID
		return func() tea.Msg {
			var res controller.PromoteResult
			err := call(backend, 15*time.Second, "instruction.promote_handoff", map[string]any{
				"controller_id":  towerID,
				"instruction_id": p.InstructionID,
				"reply_id":       p.ReplyID,
			}, &res)
			if err != nil {
				return doneMsg{notice: "마지막 답변 승격", err: err}
			}
			from := res.FromAlias
			if from == "" {
				from = p.FromAlias
			}
			var notice string
			if res.Report {
				notice = from + "의 마지막 답변으로 최종 보고를 등록했습니다"
			} else {
				notice = fmt.Sprintf("%s의 마지막 답변으로 %s에게 인계를 승격했습니다 · 등록 %s", from, res.ToAlias, res.NextInstructionID)
			}
			if res.Truncated {
				notice += " (8 KiB 초과분 잘림)"
			}
			return doneMsg{notice: notice}
		}
	}
	return nil
}

// promoteView shows where the reply goes, when it arrived, its start and its ending, and a warning when it ends by
// asking the user: such a reply is usually not the finished result.
func (t *Tower) promoteView() string {
	p := t.promote
	if p == nil {
		return t.overlayBox("마지막 답변 승격 확인", "읽는 중…")
	}
	innerW := max(10, t.width-10)
	var b strings.Builder
	if p.Report {
		fmt.Fprintf(&b, "%s의 마지막 답변을 관제탑 최종 보고로 등록할까요?\n", p.FromAlias)
	} else {
		fmt.Fprintf(&b, "%s의 마지막 답변을 %s에게 인계로 넘길까요?\n", p.FromAlias, p.ToAlias)
	}
	meta := fmt.Sprintf("답변 %s · %d바이트", fullClock(p.CapturedAt), p.Bytes)
	if p.Truncated {
		meta += " · 8 KiB 초과분 잘림"
	}
	b.WriteString(dim(meta) + "\n")
	if p.Asking {
		warn := "⚠ 이 답변은 사용자에게 묻는 말로 끝납니다. 아직 결과가 아닐 수 있어요. 원래 pane에서 먼저 답하는 걸 권합니다."
		b.WriteString("\n" + lipgloss.NewStyle().Foreground(gold).Bold(true).Render(ansi.Hardwrap(warn, innerW, true)) + "\n")
	}
	b.WriteString("\n" + hairline(innerW) + "\n")
	lines := strings.Split(ansi.Hardwrap(ansi.Strip(p.Body), innerW, true), "\n")
	room := max(4, t.height-16)
	if len(lines) > room {
		head := room / 2
		tail := room - head - 1
		lines = append(append(append([]string{}, lines[:head]...), dim("  ⋯")), lines[len(lines)-tail:]...)
	}
	b.WriteString(strings.Join(lines, "\n"))
	b.WriteString("\n" + hairline(innerW) + "\n")
	b.WriteString(dim("Enter/y 승격  ·  Esc/n 취소  ·  승격 전에 새 답변이 오면 다시 확인합니다"))
	return t.overlayBox("마지막 답변 승격 확인", b.String())
}
