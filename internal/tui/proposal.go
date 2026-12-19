package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/transport"
)

type proposalEditorState struct {
	proposalID string
	cursor     int
	excluded   map[int]bool
	edits      map[int]string
	editing    bool
	submitting bool
	input      textarea.Model
	err        string
}

type proposalDecidedMsg struct {
	proposalID string
	reject     bool
	notice     string
	err        error
}

func (t *Tower) ensureProposalState() *proposalEditorState {
	p := t.proposal
	if p == nil {
		t.propState = nil
		return nil
	}
	if t.propState == nil || t.propState.proposalID != p.ID {
		t.propState = &proposalEditorState{
			proposalID: p.ID,
			excluded:   map[int]bool{},
			edits:      map[int]string{},
		}
	}
	if len(p.Actions) == 0 {
		t.propState.cursor = 0
	} else if t.propState.cursor >= len(p.Actions) {
		t.propState.cursor = len(p.Actions) - 1
	} else if t.propState.cursor < 0 {
		t.propState.cursor = 0
	}
	return t.propState
}

func (t *Tower) proposalEditing() bool {
	return t.overlay == overlayProposal && t.propState != nil && t.propState.editing
}

func (t *Tower) proposalSelectedCount() int {
	p := t.proposal
	if p == nil {
		return 0
	}
	st := t.ensureProposalState()
	n := 0
	for i := range p.Actions {
		if !st.excluded[i] {
			n++
		}
	}
	return n
}

func (t *Tower) startProposalEdit(st *proposalEditorState, body string) {
	in := textarea.New()
	in.ShowLineNumbers = false
	in.Prompt = "  "
	in.CharLimit = 0
	in.MaxContentHeight = 1 << 20
	in.SetWidth(max(16, t.width-16))
	in.SetHeight(min(6, max(3, strings.Count(body, "\n")+2)))
	in.MaxHeight = 8
	in.SetValue(body)
	in.Focus()
	st.input = in
	st.editing = true
	st.err = ""
}

func (t *Tower) proposalEditMsg(msg tea.Msg) tea.Cmd {
	st := t.ensureProposalState()
	if st == nil || !st.editing {
		return nil
	}
	if k, ok := msg.(tea.KeyPressMsg); ok {
		s := commandKey(k)
		switch {
		case s == "esc":
			st.editing = false
			st.err = ""
			return nil
		case isNewlineKey(k):
			var cmd tea.Cmd
			st.input, cmd = st.input.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			return cmd
		case s == "enter" || isSubmitKey(k):
			body := strings.TrimSpace(st.input.Value())
			if body == "" {
				st.err = "보낼 내용이 비어 있습니다."
				return nil
			}
			if len(body) > controller.MaxPlanBody {
				st.err = fmt.Sprintf("내용이 %d바이트를 넘습니다.", controller.MaxPlanBody)
				return nil
			}
			if st.cursor < len(t.proposal.Actions) && body == t.proposal.Actions[st.cursor].Body {
				delete(st.edits, st.cursor)
			} else {
				st.edits[st.cursor] = body
			}
			// Editing an excluded action automatically re-includes it so the user's edit is not lost.
			delete(st.excluded, st.cursor)
			st.editing = false
			st.err = ""
			return nil
		}
	}
	var cmd tea.Cmd
	st.input, cmd = st.input.Update(msg)
	return cmd
}

func (t *Tower) proposalKey(k tea.KeyPressMsg, s, action string) tea.Cmd {
	p := t.proposal
	st := t.ensureProposalState()
	if p == nil || st == nil {
		t.overlay = overlayNone
		return nil
	}
	if st.submitting {
		return nil
	}
	if st.editing {
		return t.proposalEditMsg(k)
	}
	if action == "proposal" {
		s = "n"
	}
	switch s {
	case "up", "k":
		if st.cursor > 0 {
			st.cursor--
			st.err = ""
			t.ensureProposalCursorVisible()
		}
	case "down", "j":
		if st.cursor+1 < len(p.Actions) {
			st.cursor++
			st.err = ""
			t.ensureProposalCursorVisible()
		}
	case "pgup":
		lines, height := t.overlayLines()
		end := max(0, len(lines)-height)
		t.scroll = max(0, min(t.scroll, end)-max(1, height/2))
	case "pgdown":
		lines, height := t.overlayLines()
		end := max(0, len(lines)-height)
		t.scroll = min(end, t.scroll+max(1, height/2))
	case " ", "space":
		if st.cursor < len(p.Actions) {
			st.excluded[st.cursor] = !st.excluded[st.cursor]
			if !st.excluded[st.cursor] {
				delete(st.excluded, st.cursor)
			}
			st.err = ""
		}
	case "e":
		if st.cursor < len(p.Actions) {
			a := p.Actions[st.cursor]
			if a.Type != "send" {
				st.err = "취소 동작은 본문을 수정할 수 없습니다. Space로 포함/제외만 선택하세요."
				return nil
			}
			body := a.Body
			if edited, ok := st.edits[st.cursor]; ok {
				body = edited
			}
			t.startProposalEdit(st, body)
		}
	case "enter", "y":
		var overrides []controller.ActionOverride
		anyEdited := false
		for i, a := range p.Actions {
			if st.excluded[i] {
				continue
			}
			ov := controller.ActionOverride{Index: i}
			if edited, ok := st.edits[i]; ok && edited != a.Body {
				ov.EditBody = true
				ov.Body = edited
				anyEdited = true
			}
			overrides = append(overrides, ov)
		}
		if len(overrides) == 0 {
			st.err = "승인할 동작을 하나 이상 선택하세요 (Space로 선택, Esc로 거절)."
			return nil
		}
		params := map[string]any{"controller_id": t.towerID, "proposal_id": p.ID}
		notice := "제안을 등록했습니다"
		partial := len(overrides) < len(p.Actions)
		if partial || anyEdited {
			params["actions"] = overrides
			switch {
			case partial && anyEdited:
				notice = fmt.Sprintf("수정한 선택 동작 %d/%d개를 등록했습니다", len(overrides), len(p.Actions))
			case partial:
				notice = fmt.Sprintf("선택한 동작 %d/%d개를 등록했습니다", len(overrides), len(p.Actions))
			default:
				notice = "수정한 제안을 등록했습니다"
			}
		}
		st.submitting, st.err = true, ""
		backend, proposalID := t.backend, p.ID
		return func() tea.Msg {
			err := call(backend, 15*time.Second, "main.confirm", params, nil)
			return proposalDecidedMsg{proposalID: proposalID, notice: notice, err: err}
		}
	case "esc", "x":
		st.submitting, st.err = true, ""
		backend, towerID, proposalID := t.backend, t.towerID, p.ID
		return func() tea.Msg {
			err := call(backend, 15*time.Second, "main.reject", map[string]any{
				"controller_id": towerID,
				"proposal_id":   proposalID,
			}, nil)
			return proposalDecidedMsg{proposalID: proposalID, reject: true, notice: "제안을 취소했습니다", err: err}
		}
	case "n":
		t.overlay = overlayNone
		t.setNotice("Ctrl+K 또는 /proposal로 대기 중인 제안을 다시 열 수 있습니다.", false)
	}
	return nil
}

func isProposalTerminalError(err error) bool {
	var coded *transport.Error
	if errors.As(err, &coded) && (coded.Code == "proposal_changed" || coded.Code == "not_found") {
		return true
	}
	return errors.Is(err, controller.ErrProposalChanged) || errors.Is(err, controller.ErrNotFound)
}

func (t *Tower) ensureProposalCursorVisible() {
	if t.overlay != overlayProposal || t.proposalEditing() {
		return
	}
	lines, focusStart, focusEnd := t.proposalRendered()
	height := max(1, t.height-8)
	maxTop := max(0, len(lines)-height)
	top := min(t.scroll, maxTop)
	if focusStart < top {
		top = focusStart
	} else if focusEnd >= top+height {
		top = min(maxTop, max(focusStart, focusEnd-height+1))
	}
	t.scroll = top
}

func (t *Tower) proposalRendered() (lines []string, focusStart, focusEnd int) {
	p := t.proposal
	if p == nil {
		return []string{dim("확인을 기다리는 제안이 없습니다.")}, 0, 0
	}
	st := t.ensureProposalState()
	width := max(10, t.width-12)
	selectedCount := t.proposalSelectedCount()
	lines = append(lines, dim(fmt.Sprintf("선택한 동작 %d/%d개  ·  ↑↓ 이동 · Space 포함/제외 · e 본문 수정 · Enter 승인 · n 나중에 · Esc 거절", selectedCount, len(p.Actions))), "")
	for i, a := range p.Actions {
		focused := i == st.cursor
		excluded := st.excluded[i]
		editedBody, isEdited := st.edits[i]
		if focused {
			focusStart = len(lines)
		}
		cursorMark := "  "
		if focused {
			cursorMark = lipgloss.NewStyle().Foreground(accent).Bold(true).Render("› ")
		}
		check := lipgloss.NewStyle().Foreground(green).Bold(true).Render("[x]")
		if excluded {
			check = dim("[ ]")
		}
		editBadge := ""
		if isEdited {
			editBadge = " " + pill("수정됨", cyan, surface, true)
		}
		switch a.Type {
		case "send":
			when := conditionLabel(a.Condition)
			if a.Condition != controller.Immediate {
				when = a.SourceAlias + "의 현재 작업 " + map[controller.ConditionKind]string{"after_response": "응답 후",
					"after_task_completion": "완료 후(그 작업의 마지막 답변을 함께 보냄)"}[a.Condition]
			}
			headText := fmt.Sprintf("%d. %s에 보내기", i+1, a.TargetAlias)
			var headStyled string
			if excluded {
				headStyled = dim(headText + " (제외됨)")
			} else if focused {
				headStyled = lipgloss.NewStyle().Foreground(accent).Bold(true).Render(headText)
			} else {
				headStyled = lipgloss.NewStyle().Foreground(text).Bold(true).Render(headText)
			}
			lines = append(lines, cursorMark+check+" "+headStyled+editBadge+" "+dim("· "+when))
			body := a.Body
			if isEdited {
				body = editedBody
			}
			bodyStyle := lipgloss.NewStyle().Foreground(text)
			if excluded {
				bodyStyle = lipgloss.NewStyle().Foreground(muted)
			}
			for _, l := range strings.Split(ansi.Hardwrap(body, max(10, width-7), true), "\n") {
				lines = append(lines, "       "+bodyStyle.Render(l))
			}
			for _, item := range a.Attachments {
				lines = append(lines, dim("       첨부 · "+item.Alias+" · "+clock(item.CapturedAt)+" · "+ansi.Strip(item.Preview)))
			}
			for _, step := range a.Handoffs {
				for _, l := range strings.Split(ansi.Hardwrap("       → "+step.Target+"에 인계 · "+step.Body, max(10, width-7), true), "\n") {
					lines = append(lines, dim(l))
				}
			}
		case "cancel":
			headText := fmt.Sprintf("%d. 지시 %s 취소", i+1, a.InstructionID)
			if excluded {
				headText += " (제외됨)"
			}
			headStyled := lipgloss.NewStyle().Foreground(text).Render(headText)
			if excluded {
				headStyled = dim(headText)
			} else if focused {
				headStyled = lipgloss.NewStyle().Foreground(accent).Bold(true).Render(headText)
			}
			lines = append(lines, cursorMark+check+" "+headStyled)
		}
		if focused {
			focusEnd = len(lines) - 1
		}
	}
	if st.editing {
		lines = append(lines, "", hairline(width),
			lipgloss.NewStyle().Foreground(accent).Bold(true).Render(fmt.Sprintf("동작 #%d 본문 수정", st.cursor+1))+
				"  "+dim("Enter 저장 · Shift+Enter 줄바꿈 · Esc 편집 취소"))
		lines = append(lines, strings.Split(st.input.View(), "\n")...)
	}
	if st.submitting {
		lines = append(lines, "", dim("제안을 처리하는 중…"))
	}
	if st.err != "" {
		lines = append(lines, "", lipgloss.NewStyle().Foreground(red).Render(st.err))
	}
	lines = append(lines, "", dim("등록하면 확인한 동작만 한 번에 등록합니다. 그사이 상태가 바뀌었으면 아무것도 등록하지 않습니다."),
		dim("전달은 서비스의 전달 수준을 따릅니다(지금 보내기는 limited에서도, 조건부는 verified에서만)."))
	return lines, focusStart, focusEnd
}

func (t *Tower) proposalText() string {
	lines, _, _ := t.proposalRendered()
	return strings.Join(lines, "\n")
}
