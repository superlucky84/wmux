package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
)

var (
	accent = lipgloss.Color("#A6A0FF")
	muted  = lipgloss.Color("#8994A7")
	text   = lipgloss.Color("#E4E9F2")
	green  = lipgloss.Color("#8BD5B0")
	gold   = lipgloss.Color("#EBCB8B")
	red    = lipgloss.Color("#F28B82")
	border = lipgloss.Color("#384355")
)

func dim(s string) string { return lipgloss.NewStyle().Foreground(muted).Render(s) }

func panelStyle(width, height int, focused bool) lipgloss.Style {
	color := border
	if focused {
		color = accent
	}
	return lipgloss.NewStyle().Width(width).Height(height).Border(lipgloss.RoundedBorder()).BorderForeground(color).Padding(0, 1)
}

func panel(width, height int, title, content string, focused bool) string {
	label := lipgloss.NewStyle().Foreground(muted).Render(ansi.Truncate(title, max(1, width-4), "…"))
	if height > 3 {
		content = lipgloss.NewStyle().MaxHeight(height - 3).MaxWidth(max(1, width-4)).Render(content)
		label += "\n" + content
	}
	return panelStyle(width, height, focused).Render(label)
}

// resize applies a new terminal size without touching the draft, the cursor or the reading position.
func (t *Tower) resize(width, height int) {
	t.width, t.height = max(1, width), max(1, height)
	if t.width >= 36 {
		t.history.reflow(t.historyWidth()-4, t.entries)
	}
	focused := t.input.Focused()
	t.input.Focus()
	t.input.SetWidth(max(8, t.width-10))
	t.input.SetHeight(max(2, min(4, t.height-18)))
	t.input, _ = t.input.Update(nil)
	if !focused {
		t.input.Blur()
	}
}

const sessionsWidth, detailWidth = 28, 38

func (t *Tower) columns() (sessions, history, detail bool) {
	switch {
	case t.width >= 120:
		return true, true, true
	case t.width >= 96:
		return true, t.focus != focusDetail, t.focus == focusDetail
	}
	return t.focus == focusSessions, t.focus == focusInput, t.focus == focusDetail
}

func (t *Tower) historyWidth() int {
	w := t.width - 4
	if t.width >= 96 {
		w -= sessionsWidth + 2
	}
	if t.width >= 120 {
		w -= detailWidth + 2
	}
	return max(10, w)
}

type frameLayout struct {
	heading                 string
	page                    lipgloss.Style
	bodyHeight, inputHeight int
}

func (t *Tower) heading() string {
	w := t.width - 4
	title := lipgloss.NewStyle().Foreground(accent).Bold(true).Render("wmux")
	name := t.tower.Name
	if name == "" {
		name = t.towerID
	}
	main := "메인 없음"
	if t.tower.MainProvider != "" {
		model := t.tower.MainModel
		if model == "" {
			model = "모델 불명"
		}
		main = "메인 " + providerLabel(t.tower.MainProvider) + " / " + model
	}
	share, auto := "공유 OFF", "자동화 실행"
	if t.tower.SharingEnabled {
		share = "공유 ON"
	}
	if t.tower.AutomationPaused {
		auto = "자동화 일시정지"
		if t.tower.PausedReason != "" {
			auto += "(" + t.tower.PausedReason + ")"
		}
		// What is already handed stays; what waits is held until resume (9.1).
		waiting, inFlight, unknown := 0, 0, 0
		for _, in := range t.snap.Instructions {
			if in.ControllerID != t.towerID {
				continue
			}
			switch in.State {
			case "registered", "waiting_condition", "waiting_target":
				waiting++
			case "dispatching":
				inFlight++
			case "delivery_unknown":
				unknown++
			}
		}
		auto += fmt.Sprintf(" · 기다림 %d · 전송 중 %d · 결과 불명 %d", waiting, inFlight, unknown)
	}
	// Narrow screens drop detail, never the sharing and automation state (DESIGN 11).
	shortMain := "메인 없음"
	if t.tower.MainProvider != "" {
		shortMain = "메인 " + providerLabel(t.tower.MainProvider)
	}
	shortShare, shortAuto := "공유 OFF", "실행"
	if t.tower.SharingEnabled {
		shortShare = "공유 ON"
	}
	if t.tower.AutomationPaused {
		shortAuto = "일시정지"
	}
	status := name + "  ·  " + main + "  ·  " + share + "  ·  " + auto
	for _, candidate := range []string{status, name + " · " + shortMain + " · " + share + " · " + auto,
		shortShare + " · " + shortAuto + " · " + name} {
		status = candidate
		if lipgloss.Width(candidate) <= w-6 {
			break
		}
	}
	target := "대상 없음"
	if s, ok := t.session(t.selected); ok {
		target = "대상 " + s.Alias + " (" + providerLabel(s.Provider) + ")"
	}
	typed := strings.TrimSpace(t.input.Value())
	if strings.HasPrefix(typed, "!") {
		alias, _, _ := strings.Cut(strings.TrimPrefix(typed, "!"), " ")
		target = "대상 !" + alias
	}
	line2 := target + "  ·  시점 " + conditionLabel(t.timing)
	if t.hasMain() && !strings.HasPrefix(typed, "!") {
		line2 = "메인에게 (자연어 · !별칭은 직접 지시)  ·  고른 세션 " + strings.TrimPrefix(target, "대상 ")
		if t.mainBusy {
			line2 += "  ·  메인이 답하는 중…"
		}
		if t.proposal != nil {
			line2 += "  ·  제안 대기 F9"
		}
	}
	if t.editing != nil {
		line2 = "지시 " + t.editing.ID + " 고치는 중 · F5 저장 · Esc 취소"
	}
	if t.relay != nil {
		line2 = "중계 중: " + t.relay.from + "의 답변"
		if s, ok := t.session(t.relay.target); ok {
			line2 += " → " + s.Alias
		} else {
			line2 += " → (대상 고르는 중)"
		}
	}
	notice := ""
	if t.notice != "" {
		color := green
		if t.noticeErr {
			color = red
		}
		notice = lipgloss.NewStyle().Foreground(color).Render(ansi.Truncate(t.notice, w, "…"))
	}
	head := title + "  " + lipgloss.NewStyle().Foreground(text).Render(ansi.Truncate(status, max(1, w-6), "…"))
	return lipgloss.JoinVertical(lipgloss.Left, head, dim(ansi.Truncate(line2, w, "…")), notice)
}

func (t *Tower) layout() frameLayout {
	page := lipgloss.NewStyle().Padding(1, 2).MaxWidth(t.width).MaxHeight(t.height)
	heading := t.heading()
	inputHeight := t.input.Height() + 3
	body := max(3, t.height-page.GetVerticalFrameSize()-lipgloss.Height(heading)-inputHeight-1)
	return frameLayout{heading: heading, page: page, bodyHeight: body, inputHeight: inputHeight}
}

func (t *Tower) scrollHistory(direction int) {
	if t.width >= 36 && t.height >= 17 {
		t.history.scroll(max(1, t.layout().bodyHeight-3), direction)
	}
}

func (t *Tower) View() tea.View {
	content, cursor := t.renderFrame()
	v := tea.NewView(content)
	v.Cursor = cursor
	v.AltScreen = true
	v.KeyboardEnhancements.ReportAlternateKeys = true
	return v
}

// Render returns the frame as text (tests and `--snapshot`).
func (t *Tower) Render() string {
	content, _ := t.renderFrame()
	return content
}

func (t *Tower) renderFrame() (string, *tea.Cursor) {
	if t.width < 36 || t.height < 17 {
		return lipgloss.NewStyle().MaxWidth(t.width).MaxHeight(t.height).Render("wmux · 창을 조금 넓혀 주세요.\n작성 중인 입력은 보존됩니다.\nCtrl+C 종료"), nil
	}
	if t.fatal != "" {
		return lipgloss.NewStyle().Padding(1, 2).Render(t.fatal + "\nCtrl+C 종료"), nil
	}
	switch t.overlay {
	case overlayHelp:
		return t.overlayBox("도움말", helpText), nil
	case overlayDiagnostics:
		return t.overlayBox("진단  ·  로그인과 서비스별 기능 수준", t.diagnosticsText()), nil
	case overlayRelay:
		return t.overlayBox("중계 확인", t.relayText()), nil
	case overlayProposal:
		return t.overlayBox("메인 제안  ·  Enter 등록 · Esc 취소 · n 나중에", t.proposalText()), nil
	case overlayOffer:
		if o := t.offer; o != nil {
			body := o.alias + "(" + providerLabel(o.provider) + ")에는 관제탑에서 보낼 수 없습니다.\n" + dim(o.reason) + "\n\n" +
				"보낼 글을 복사하고, " + o.alias + "를 미리 고른 목록을 열까요?\n목록에서 Enter로 이동한 뒤 붙여 넣으세요(Cmd+V 또는 prefix+]).\n\n" +
				dim("보낼 글: "+clip(strings.Join(strings.Fields(o.text), " "), 60))
			return t.overlayBox("복사하고 이동  ·  Enter 복사하고 이동 · c 복사만 · Esc 취소", body), nil
		}
	case overlayList:
		var lines []string
		for i, row := range t.listRows() {
			line := ansi.Truncate(row.label, t.width-10, "…")
			if i == t.listCursor {
				line = lipgloss.NewStyle().Foreground(accent).Bold(true).Render("› " + line)
			} else {
				line = "  " + line
			}
			lines = append(lines, line)
		}
		lines = append(lines, "", dim("Enter: 탑이면 그 관제탑으로, 세션이면 그 세션을 대상으로 · 원래 pane 이동은 tmux 키(prefix+F12)"))
		return t.overlayBox("관제탑 · 세션", strings.Join(lines, "\n")), nil
	}
	w := t.width - 4
	l := t.layout()
	showSessions, showHistory, showDetail := t.columns()
	var parts []string
	if showSessions {
		width := sessionsWidth
		if t.width < 96 {
			width = w
		}
		parts = append(parts, panel(width, l.bodyHeight, fmt.Sprintf("세션  %d", len(t.sessions())), t.sessionList(width-4), t.focus == focusSessions))
	}
	if showHistory {
		parts = append(parts, panel(t.historyWidth(), l.bodyHeight, "기록", t.historyText(max(1, l.bodyHeight-3)), false))
	}
	if showDetail {
		width := detailWidth
		if t.width < 120 {
			width = w
			if t.width >= 96 {
				width = w - sessionsWidth - 2
			}
		}
		parts = append(parts, panel(width, l.bodyHeight, t.detailTitle(), t.detailText(width-4, l.bodyHeight-3), t.focus == focusDetail))
	}
	var body string
	for i, p := range parts {
		if i > 0 {
			body = lipgloss.JoinHorizontal(lipgloss.Top, body, "  ", p)
		} else {
			body = p
		}
	}
	before := lipgloss.JoinVertical(lipgloss.Left, l.heading, body)
	title := "메시지  ·  F5/Ctrl+S 보내기  ·  Enter 줄바꿈  ·  F7 시점"
	if t.restored {
		title = "메시지 (저장된 초안을 복원했습니다. 자동으로 보내지 않습니다)"
	}
	input := panel(w, l.inputHeight, title, t.input.View(), t.focus == focusInput)
	foot := dim(ansi.Truncate("Tab 포커스  F1 도움말  F2 상세  F3 목록  F4 일시정지  F6 공유  F7 시점  F8 진단  F9 제안  PgUp/PgDn 기록  Ctrl+C 종료", w, "…"))
	page := lipgloss.JoinVertical(lipgloss.Left, before, input, foot)
	var cursor *tea.Cursor
	if t.focus == focusInput {
		if cursor = t.input.Cursor(); cursor != nil {
			style := panelStyle(w, l.inputHeight, true)
			cursor.X += l.page.GetPaddingLeft() + style.GetBorderLeftSize() + style.GetPaddingLeft()
			cursor.Y += l.page.GetPaddingTop() + lipgloss.Height(before) + style.GetBorderTopSize() + style.GetPaddingTop() + 1
			if cursor.X < 0 || cursor.X >= t.width || cursor.Y < 0 || cursor.Y >= t.height {
				cursor = nil
			}
		}
	}
	return l.page.Render(page), cursor
}

func (t *Tower) overlayBox(title, body string) string {
	w, h := t.width-4, t.height-2
	return lipgloss.NewStyle().Padding(1, 2).Render(panel(w, h, title+"  ·  Esc 닫기", body, true))
}

func (t *Tower) sessionList(width int) string {
	if !t.loaded {
		return dim("불러오는 중…")
	}
	if len(t.sessions()) == 0 {
		return dim("세션이 없습니다.\nwmux session invite 또는\n원래 CLI에서 !wmux join")
	}
	var rows []string
	for _, s := range t.sessions() {
		marker, color := "  ", muted
		if s.SessionID == t.selected {
			marker, color = "› ", accent
		}
		state := activityLabel(s.Activity)
		stateColor := green
		switch {
		case s.Epoch == 0:
			state, stateColor = "제외됨", muted
		case needsAttention(s.Activity):
			stateColor = gold
		case s.Activity == controller.ActivityWorking:
			stateColor = text
		case s.Activity == controller.ActivityUnknown || s.Activity == controller.ActivityExited:
			stateColor = muted
		}
		label := lipgloss.NewStyle().Foreground(color).Bold(s.SessionID == t.selected).Render(ansi.Truncate(marker+s.Alias+"  "+providerLabel(s.Provider), width, "…"))
		line := lipgloss.NewStyle().Foreground(stateColor).Render("   ● " + state)
		if s.Attention > 0 {
			line += lipgloss.NewStyle().Foreground(gold).Render(fmt.Sprintf("  주의 %d", s.Attention))
		}
		waiting := 0
		for _, in := range t.snap.Instructions {
			if in.Target.SessionID == s.SessionID && (in.State == "registered" || in.State == "waiting_condition" || in.State == "waiting_target") {
				waiting++
			}
		}
		rows = append(rows, label+"\n"+line+"\n"+dim(fmt.Sprintf("   대기 %d", waiting)))
	}
	return strings.Join(rows, "\n")
}

func (t *Tower) historyText(height int) string {
	if len(t.entries) == 0 {
		return dim("아직 기록이 없습니다.")
	}
	rows := t.history.visible(height)
	lines := make([]string, 0, len(rows))
	style := lipgloss.NewStyle().Foreground(text)
	for _, r := range rows {
		lines = append(lines, style.Render(r.text))
	}
	return strings.Join(lines, "\n")
}

func (t *Tower) detailTitle() string {
	alias := t.names.alias(t.selected)
	switch t.detail {
	case detailQueue:
		return alias + " 대기열  ·  s 지금 보내기 e 고치기 x 취소 t 다시 a 받음 n 안 받음 K/J 순서"
	case detailPreview:
		return alias + " 미리보기  ·  읽기 전용 · r 새로 고침"
	}
	return alias + " 답변  ·  c 복사  m 중계  y 완료 확인  r 새로 고침"
}

func (t *Tower) detailText(width, height int) string {
	switch t.detail {
	case detailQueue:
		list := t.instructions()
		if len(list) == 0 {
			return dim("등록한 지시가 없습니다.")
		}
		var lines []string
		for i, in := range list {
			marker := "  "
			if i == t.queueCursor && t.focus == focusDetail {
				marker = "› "
			}
			state := instructionStateLabel(in.State)
			if in.State == "registered" && in.ConfirmRequested && in.ConfirmedAt == "" {
				state = "확인 필요(s)"
			} else if in.State == "registered" && in.ConfirmedAt != "" {
				state = "보내기 확인됨"
			}
			label := fmt.Sprintf("%s%s · %s · %s · %s", marker, originLabel(in.Origin), state, conditionLabel(in.Condition), clip(in.Body, 40))
			color := text
			if in.State == "delivery_unknown" || in.State == "not_sent" || in.State == "waiting_target" || (in.ConfirmRequested && in.ConfirmedAt == "") {
				color = gold
			}
			lines = append(lines, lipgloss.NewStyle().Foreground(color).Render(ansi.Truncate(label, width, "…")))
			reason := t.waiting[in.ID]
			if reason == "" {
				reason = in.WaitReason
			}
			if reason != "" {
				lines = append(lines, dim(ansi.Truncate("    보내지 않은 이유: "+reason, width, "…")))
			}
		}
		if t.queueCursor < len(list) && t.attemptsFor == list[t.queueCursor].ID {
			lines = append(lines, "", dim("전달 내역"))
			if len(t.attempts) == 0 {
				lines = append(lines, dim("  아직 보낸 적이 없습니다."))
			}
			for _, a := range t.attempts {
				line := "  " + clock(a.StartedAt) + "  " + instructionStateLabel(a.State)
				if a.Receipt != "" {
					line += " · " + a.Receipt
				}
				if a.Reason != "" {
					line += " · " + clip(a.Reason, 40)
				}
				lines = append(lines, ansi.Truncate(line, width, "…"))
			}
		}
		return strings.Join(lines, "\n")
	case detailPreview:
		if t.previewErr != "" {
			return lipgloss.NewStyle().Foreground(red).Render("미리보기를 읽지 못했습니다: " + t.previewErr)
		}
		if t.previewFor != t.selected {
			return dim("r 또는 Enter로 원래 화면의 끝을 읽습니다.\n가입한 세션의 pane만, 결합을 다시 확인한 뒤 읽고 저장하지 않습니다.")
		}
		lines := t.preview
		if len(lines) > height {
			lines = lines[len(lines)-height:]
		}
		for i := range lines {
			lines[i] = ansi.Truncate(lines[i], width, "…")
		}
		return strings.Join(lines, "\n")
	}
	if t.repliesFor != t.selected {
		return dim("불러오는 중…")
	}
	if len(t.replies) == 0 {
		return dim("저장된 답변이 없습니다.")
	}
	var lines []string
	for i, r := range t.replies {
		marker := "  "
		if i == t.replyCursor {
			marker = "› "
		}
		lines = append(lines, ansi.Truncate(fmt.Sprintf("%s%s  %s  %s", marker, clock(r.CapturedAt), taskStateLabel(r.TaskState), clip(r.Content, 60)), width, "…"))
		if len(lines) >= max(3, height/2) {
			break
		}
	}
	if r, ok := t.currentReply(); ok {
		lines = append(lines, "", dim("선택한 답변"))
		wrapped := strings.Split(ansi.Hardwrap(r.Content, width, true), "\n")
		room := max(1, height-len(lines))
		if len(wrapped) > room {
			wrapped = append(wrapped[:room-1], dim("…"))
		}
		lines = append(lines, wrapped...)
	}
	return strings.Join(lines, "\n")
}

func (t *Tower) proposalText() string {
	p := t.proposal
	if p == nil {
		return dim("확인을 기다리는 제안이 없습니다.")
	}
	width := max(10, t.width-12)
	var lines []string
	for i, a := range p.Actions {
		switch a.Type {
		case "send":
			when := conditionLabel(a.Condition)
			if a.Condition != controller.Immediate {
				when = a.SourceAlias + "의 현재 작업 " + map[controller.ConditionKind]string{"after_response": "응답 후",
					"after_task_completion": "완료 후(그 작업의 마지막 답변을 함께 보냄)"}[a.Condition]
			}
			lines = append(lines, fmt.Sprintf("%d. %s에 보내기 · %s", i+1, a.TargetAlias, when))
			for _, l := range strings.Split(ansi.Hardwrap(a.Body, width, true), "\n") {
				lines = append(lines, "     "+l)
			}
		case "cancel":
			lines = append(lines, fmt.Sprintf("%d. 지시 %s 취소", i+1, a.InstructionID))
		}
	}
	lines = append(lines, "", dim("등록하면 같은 내용 그대로 한 번에 등록합니다. 그사이 상태가 바뀌었으면 아무것도 등록하지 않습니다."),
		dim("전달은 서비스의 전달 수준을 따릅니다(지금 보내기는 limited에서도, 조건부는 verified에서만)."))
	return strings.Join(lines, "\n")
}

func (t *Tower) relayText() string {
	r := t.relay
	if r == nil {
		return ""
	}
	target := t.names.alias(r.target)
	width := max(10, t.width-10)
	content := ansi.Hardwrap(r.reply.Content, width, true)
	if r.reply.Truncated {
		content += "\n" + dim("(답변이 잘려 저장됐습니다)")
	}
	note := r.note
	if note == "" {
		note = dim("(없음)")
	}
	return "출처: " + r.from + " · 작업 " + r.reply.TaskRunID + " · " + clock(r.reply.CapturedAt) + "\n대상: " + target +
		"\n\n추가 지시:\n" + note + "\n\n전달될 답변 전체:\n" + content + "\n\n" + dim("Enter 보내기  ·  Esc 돌아가기")
}

func (t *Tower) diagnosticsText() string {
	if t.diagErr != "" {
		return lipgloss.NewStyle().Foreground(red).Render("읽지 못했습니다: " + t.diagErr)
	}
	if t.diag == nil {
		return dim("확인 중… (CLI 로그인 상태를 묻습니다)")
	}
	var b strings.Builder
	for _, p := range t.diag {
		fmt.Fprintf(&b, "%s  로그인 %s  %s\n", providerLabel(p.Provider), p.Login, dim(p.LoginDetail))
		for _, c := range []string{"bind", "observe", "submit", "receiptLookup", "interrupt", "resume", "restart", "mainPlan"} {
			s := p.Capabilities[c]
			if s.Level == "" {
				s.Level = "unknown"
			}
			fmt.Fprintf(&b, "  %-14s %-12s %s\n", c, s.Level, dim(clip(s.Reason, 70)))
		}
		b.WriteString("\n")
	}
	b.WriteString(dim("limited: 사용자가 지금 보낸 지시만 전달 · unknown/unsupported: 전달하지 않음 (DESIGN 5.10)"))
	return b.String()
}

const helpText = `보내기       F5 또는 Ctrl+S (Enter는 줄바꿈, 상태 갱신으로 보내지지 않음)
대상         !별칭 내용 (직접 지시) · 그 밖의 글은 메인 에이전트에게 (메인이 없으면 고른 세션)
메인 제안    메인은 계획을 제안만 합니다. Enter 등록 · Esc 취소 · n 나중에 · F9 다시 열기
시점         F7: 지금 → 응답 후 → 완료 후 (목록에서 고른 세션의 현재 작업 기준)
포커스       Tab / Shift+Tab: 입력 → 세션 → 상세
세션 목록    ↑↓ 고르기, Enter 입력창으로
상세         F2: 답변 → 대기열 → 미리보기
  답변       ↑↓ 고르기, c 복사(tmux 버퍼와 macOS 클립보드), m 다른 세션에 중계, y 이 답변으로 완료 확인, r 새로 고침
  대기열     s 지금 보내기(조건이 맞은 지시, 확인 필요 표시), e 고치기, x 취소, t 다시 보내기(안 보냄), a 받음 / n 안 받음(결과 불명 정리), K/J 순서
  미리보기   r 새로 고침 (읽기 전용, 키를 보내지 않음)
기록         PgUp / PgDn (끝에 닿으면 최신을 따라감)
일시정지     F4: 자동 전달(규칙·메인 조건부·자율 메시지) 멈춤·재개. 지금 보내는 직접 지시는 나감
공유         F6: 에이전트끼리의 peers·tell·inbox 켜기·끄기 (끄면 넘기지 않은 자율 메시지 취소)
진단         F8: 로그인과 서비스별 기능 수준
목록         F3: 관제탑을 바꾸거나 대상 세션 고르기 (초안은 탑마다 따로 보존)
원래 pane    tmux의 wmux 키(기본 prefix+F12)로 목록을 열고 Enter
종료         Ctrl+C (초안은 저장되고 다음에 복원)`

// RenderOnce loads the tower from the daemon and draws one frame (for `wmux ui --snapshot` and checks).
func RenderOnce(t *Tower) string {
	for _, cmd := range []tea.Cmd{loadSnapshot(t.backend), loadHistory(t.backend, t.towerID)} {
		t.Update(cmd())
	}
	if t.selected != "" {
		if msg := loadReplies(t.backend, t.towerID, t.selected)(); msg != nil {
			t.Update(msg)
		}
	}
	return t.Render()
}
