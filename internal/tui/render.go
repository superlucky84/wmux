package tui

import (
	"fmt"
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
)

var (
	accent = lipgloss.Color("#A6A0FF")
	cyan   = lipgloss.Color("#7DCFFF")
	muted  = lipgloss.Color("#8994A7")
	text   = lipgloss.Color("#E4E9F2")
	green  = lipgloss.Color("#8BD5B0")
	gold   = lipgloss.Color("#EBCB8B")
	red    = lipgloss.Color("#F28B82")
	border = lipgloss.Color("#384355")
)

func dim(s string) string { return lipgloss.NewStyle().Foreground(muted).Render(s) }

func activityStyle(s controller.SessionSummary) (icon string, c color.Color) {
	switch {
	case s.Epoch == 0:
		return "○", muted
	case s.PairingPending:
		return "◎", gold
	case s.Activity == controller.ActivityIdle:
		return "●", green
	case s.Activity == controller.ActivityWorking:
		return "◉", cyan
	case s.Activity == controller.ActivityWaitingInput || s.Activity == controller.ActivityWaitingPermission:
		return "▲", gold
	case s.Activity == controller.ActivityError:
		return "✕", red
	default:
		return "○", muted
	}
}

func panelStyle(width, height int, focused bool) lipgloss.Style {
	color := border
	if focused {
		color = accent
	}
	return lipgloss.NewStyle().Width(width).Height(height).Border(lipgloss.RoundedBorder()).BorderForeground(color).Padding(0, 1)
}

func panel(width, height int, title, content string, focused bool) string {
	label := ansi.Truncate(title, max(1, width-4), "…")
	if !strings.Contains(title, "\x1b[") {
		label = lipgloss.NewStyle().Foreground(muted).Render(label)
	}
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
	chosen := 0
	candidates := []string{status, name + " · " + shortMain + " · " + share + " · " + auto,
		shortShare + " · " + shortAuto + " · " + name}
	for i, candidate := range candidates {
		status, chosen = candidate, i
		if lipgloss.Width(candidate) <= w-6 {
			break
		}
	}
	shareStyle := lipgloss.NewStyle().Foreground(muted)
	if t.tower.SharingEnabled {
		shareStyle = lipgloss.NewStyle().Foreground(green).Bold(true)
	}
	autoStyle := lipgloss.NewStyle().Foreground(green)
	if t.tower.AutomationPaused {
		autoStyle = lipgloss.NewStyle().Foreground(gold).Bold(true)
	}
	nameStyled := lipgloss.NewStyle().Foreground(text).Bold(true).Render(name)
	var styledStatus string
	switch chosen {
	case 0:
		styledStatus = nameStyled + dim("  ·  "+main+"  ·  ") + shareStyle.Render(share) + dim("  ·  ") + autoStyle.Render(auto)
	case 1:
		styledStatus = nameStyled + dim(" · "+shortMain+" · ") + shareStyle.Render(share) + dim(" · ") + autoStyle.Render(auto)
	default:
		styledStatus = shareStyle.Render(shortShare) + dim(" · ") + autoStyle.Render(shortAuto) + dim(" · ") + nameStyled
	}
	if lipgloss.Width(ansi.Strip(styledStatus)) > max(1, w-6) {
		styledStatus = ansi.Truncate(styledStatus, max(1, w-6), "…")
	}

	target := "대상 없음"
	projHint := ""
	if s, ok := t.session(t.selected); ok {
		target = "대상 " + s.Alias + " (" + providerLabel(s.Provider) + ")"
		if p := shortProject(s.ProjectRoot); p != "" {
			projHint = " · " + p
		}
	}
	typed := strings.TrimSpace(t.input.Value())
	if strings.HasPrefix(typed, "!") {
		alias, _, _ := strings.Cut(strings.TrimPrefix(typed, "!"), " ")
		target = "대상 !" + alias
		projHint = ""
	}
	timing := "시점 " + conditionLabel(t.timing)
	line2Plain := target + "  ·  " + timing + projHint
	line2 := lipgloss.NewStyle().Foreground(accent).Render(target) + dim("  ·  "+timing+projHint)
	if t.hasMain() && !strings.HasPrefix(typed, "!") {
		line2Plain = "메인에게  ·  !지시 " + timing + "  ·  고른 세션 " + strings.TrimPrefix(target, "대상 ") + projHint
		if t.mainBusy {
			line2Plain += "  ·  메인이 답하는 중…"
		}
		if t.proposal != nil {
			line2Plain += "  ·  제안 대기 Ctrl+K"
		}
		line2 = dim(line2Plain)
	}
	if t.editing != nil {
		line2Plain = "지시 " + t.editing.ID + " 고치는 중 · Enter 저장 · Esc 취소"
		line2 = lipgloss.NewStyle().Foreground(gold).Render(line2Plain)
	}
	if t.relay != nil {
		line2Plain = "중계 중: " + t.relay.from + "의 답변"
		if s, ok := t.session(t.relay.target); ok {
			line2Plain += " → " + s.Alias
		} else {
			line2Plain += " → (대상 고르는 중)"
		}
		line2 = lipgloss.NewStyle().Foreground(gold).Render(line2Plain)
	}
	if lipgloss.Width(line2Plain) > w {
		line2 = ansi.Truncate(line2, w, "…")
	}

	line3 := ""
	switch {
	case t.notice != "":
		color := green
		if t.noticeErr {
			color = red
		}
		line3 = lipgloss.NewStyle().Foreground(color).Render(ansi.Truncate(t.notice, w, "…"))
	case t.width < 120:
		line3 = ansi.Truncate(t.tabStrip(), w, "…")
	case t.tower.AutomationPaused:
		line3 = lipgloss.NewStyle().Foreground(gold).Render(ansi.Truncate("일시정지 중 · /pause 또는 Ctrl+K로 재개 (직접 지시는 나감)", w, "…"))
	case len(t.sessions()) == 0:
		line3 = dim(ansi.Truncate("Ctrl+L 실행 중인 에이전트 · Ctrl+N 관제탑에 초대", w, "…"))
	default:
		line3 = dim(ansi.Truncate("Ctrl+O 선택한 세션 pane 바로 이동  ·  Ctrl+K 모든 명령  ·  Ctrl+N 초대  ·  Esc 세션 목록", w, "…"))
	}
	head := title + "  " + styledStatus
	return lipgloss.JoinVertical(lipgloss.Left, head, line2, line3)
}

func (t *Tower) tabStrip() string {
	active := lipgloss.NewStyle().Foreground(accent).Bold(true)
	tab := func(label string, on bool) string {
		if on {
			return active.Render("[" + label + "]")
		}
		return dim(" " + label + " ")
	}
	detailName := map[detailMode]string{detailReplies: "답변", detailQueue: "대기열", detailPreview: "미리보기"}[t.detail]
	if t.width >= 96 {
		return tab("세션 "+itoa(len(t.sessions())), t.focus == focusSessions) + "  " +
			tab("기록", t.focus == focusInput) + "  " +
			tab("상세·"+detailName, t.focus == focusDetail) + dim("  (Tab 전환)")
	}
	return tab("1 기록", t.focus == focusInput) + " " +
		tab("2 세션("+itoa(len(t.sessions()))+")", t.focus == focusSessions) + " " +
		tab("3 "+detailName, t.focus == focusDetail)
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
	if t.invite != nil {
		return t.overlayPanel("세션 초대", t.inviteText()), nil
	}
	switch t.overlay {
	case overlayPalette:
		return t.overlayBox("명령 팔레트", t.paletteText()), nil
	case overlayHelp:
		return t.overlayBox("도움말", helpText), nil
	case overlayDiagnostics:
		return t.overlayBox("진단  ·  로그인과 서비스별 기능 수준", t.diagnosticsText()), nil
	case overlayRelay:
		return t.overlayBox("중계 확인", t.relayText()), nil
	case overlayProposal:
		return t.overlayBox("메인 제안  ·  Enter 등록 · Esc 취소 · n 나중에", t.proposalText()), nil
	case overlayExclude:
		if s, ok := t.session(t.selected); ok {
			if s.Epoch == 0 {
				body := fmt.Sprintf("제외된 세션 %s (%s)을(를) 목록에서 완전히 삭제할까요?\n\n"+
					"• 원래 실행 중인 CLI와 대화 기록은 건드리지 않습니다.\n"+
					"• 삭제하면 별칭 %s을(를) 다시 사용할 수 있습니다.\n\n"+
					"%s", s.Alias, providerLabel(s.Provider), s.Alias, dim("Enter/y 삭제  ·  Esc/n 취소"))
				return t.overlayBox("제외된 세션 삭제 확인", body), nil
			}
			held := 0
			for _, in := range t.snap.Instructions {
				if in.Target.SessionID == s.SessionID && in.State == "registered" {
					held++
				}
			}
			body := fmt.Sprintf("%s (%s) 세션을 이 관제탑에서 제외할까요?\n\n"+
				"• 원래 실행 중인 CLI와 대화는 종료되지 않고 그대로 유지됩니다.\n"+
				"• 전송 대기 중인 사용자 지시 %d개는 보류(waiting_target)로 바뀝니다.\n"+
				"• d를 누르면 제외와 동시에 목록에서 바로 삭제합니다(별칭 재사용 가능).\n\n"+
				"%s", s.Alias, providerLabel(s.Provider), held, dim("Enter/y 제외  ·  d 제외 후 삭제  ·  Esc/n 취소"))
			return t.overlayBox("세션 제외 확인", body), nil
		}
	case overlayDeleteTower:
		if tw := t.deleteTower; tw != nil {
			active := 0
			for _, s := range tw.Sessions {
				if s.Epoch > 0 {
					active++
				}
			}
			body := fmt.Sprintf("관제탑 '%s'을(를) 삭제할까요?\n\n"+
				"• 참여 중인 세션 %d개는 관제에서 해제됩니다 (원래 CLI와 대화는 유지됩니다).\n"+
				"• 저장된 초안과 대기 중인 지시가 정리됩니다.\n\n"+
				"%s", tw.Name, active, dim("Enter/y 삭제  ·  Esc/n 취소"))
			return t.overlayBox("관제탑 삭제 확인", body), nil
		}
	case overlayOffer:
		if o := t.offer; o != nil {
			body := o.alias + "(" + providerLabel(o.provider) + ")에는 관제탑에서 직접 보낼 수 없습니다.\n" + dim(o.reason) + "\n\n" +
				"보낼 글을 복사하고 " + o.alias + "의 원래 pane으로 바로 이동할까요?\n이동한 뒤 붙여 넣으세요(Cmd+V 또는 prefix+]).\n\n" +
				dim("보낼 글: "+clip(strings.Join(strings.Fields(o.text), " "), 60))
			return t.overlayBox("복사 후 바로 이동  ·  Enter 복사 후 이동 · c 복사만", body), nil
		}
	case overlayList:
		var lines []string
		rows := t.listRows()
		visible := max(1, t.height-9)
		cursor := rowIndex(rows, t.listCursor)
		start := listStart(len(rows), cursor, visible)
		for i, row := range rows[start:min(len(rows), start+visible)] {
			line := ansi.Truncate(row.label, max(1, t.width-10), "…")
			if start+i == cursor {
				line = lipgloss.NewStyle().Foreground(accent).Bold(true).Render("› " + line)
			} else {
				line = "  " + line
			}
			lines = append(lines, line)
		}
		lines = append(lines, "", dim("Enter 전환/선택  ·  g pane 이동  ·  d 탑/세션 삭제"),
			dim("u 미참여  ·  r 에이전트 새로 고침"))
		if t.listAgents != nil && t.listAgents.err != nil {
			lines = append(lines, dim("실행 중인 에이전트 목록을 읽지 못했습니다."))
		}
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
		parts = append(parts, panel(t.historyWidth(), l.bodyHeight, "기록 · 타임라인", t.historyText(max(1, l.bodyHeight-3)), false))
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
	title := "메시지  ·  Enter 보내기 · Shift+Enter/Ctrl+J 줄바꿈 · /명령"
	if hint := t.slashHint(); hint != "" && t.editing == nil && t.relay == nil {
		title = lipgloss.NewStyle().Foreground(cyan).Render(hint)
	} else if t.restored {
		title = "메시지 (저장된 초안을 복원했습니다. 자동으로 보내지 않습니다)"
	}
	input := panel(w, l.inputHeight, title, t.input.View(), t.focus == focusInput)
	var keys string
	switch {
	case t.prefix:
		keys = "Ctrl+G 대기  g pane이동  i 초대  x 제외  w 목록  d 상세  t 시점  p 정지  a 공유  ? 도움말  Esc 취소"
	case t.focus == focusSessions:
		keys = "↑↓/1-9 선택 · Enter/g pane이동 · Space/Esc 입력 · i 초대 · w 목록 · x 제외 · Ctrl+K 명령 · Ctrl+C 종료"
	case t.focus == focusDetail:
		keys = "1 답변 · 2 대기열 · 3 미리보기 · g pane이동 · Esc 입력 · Tab 포커스 · Ctrl+K 명령 · Ctrl+C 종료"
	default:
		keys = "Ctrl+K 명령 · Ctrl+O pane이동 · Ctrl+N 초대 · Ctrl+L 목록 · Esc 세션 · Tab 포커스 · Ctrl+C 종료"
	}
	foot := dim(ansi.Truncate(keys, w, "…"))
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
	return t.overlayPanel(title+"  ·  Esc 닫기", body)
}

func (t *Tower) overlayPanel(title, body string) string {
	w, h := t.width-4, t.height-2
	return lipgloss.NewStyle().Padding(1, 2).Render(panel(w, h, title, body, true))
}

func (t *Tower) sessionList(width int) string {
	if !t.loaded {
		return dim("불러오는 중…")
	}
	if len(t.sessions()) == 0 {
		return dim("Ctrl+L 실행 중인 에이전트\nCtrl+N 관제탑에 초대")
	}
	var rows []string
	for i, s := range t.sessions() {
		marker, color := "  ", text
		if s.SessionID == t.selected {
			marker, color = "› ", accent
		}
		if s.Epoch == 0 {
			color = muted
		}
		icon, stateColor := activityStyle(s)
		state := sessionActivityLabel(s)
		num := ""
		if i < 9 {
			num = itoa(i+1) + " "
		}
		label := lipgloss.NewStyle().Foreground(color).Bold(s.SessionID == t.selected).Render(
			ansi.Truncate(marker+num+s.Alias+"  "+providerLabel(s.Provider), width, "…"))
		statusStyle := lipgloss.NewStyle().Foreground(stateColor)
		if needsAttention(s.Activity) {
			statusStyle = statusStyle.Bold(true)
		}
		line := statusStyle.Render("   " + icon + " " + state)
		if s.Attention > 0 {
			line += lipgloss.NewStyle().Foreground(gold).Bold(true).Render(fmt.Sprintf("  주의 %d", s.Attention))
		}
		waiting := 0
		for _, in := range t.snap.Instructions {
			if in.Target.SessionID == s.SessionID && (in.State == "registered" || in.State == "waiting_condition" || in.State == "waiting_target") {
				waiting++
			}
		}
		card := label + "\n" + ansi.Truncate(line, width, "…")
		var meta []string
		if waiting > 0 {
			meta = append(meta, fmt.Sprintf("예약 %d", waiting))
		}
		if proj := shortProject(s.ProjectRoot); proj != "" {
			meta = append(meta, proj)
		}
		if len(meta) > 0 {
			card += "\n" + dim(ansi.Truncate("   "+strings.Join(meta, " · "), width, "…"))
		}
		rows = append(rows, card)
	}
	return strings.Join(rows, "\n")
}

func styleTimelineRow(row string) string {
	if strings.HasPrefix(row, "          │ ") {
		return "          " + lipgloss.NewStyle().Foreground(green).Render("│ ") +
			lipgloss.NewStyle().Foreground(text).Render(strings.TrimPrefix(row, "          │ "))
	}
	if len(row) >= 10 && row[2] == ':' && row[5] == ':' && row[8] == ' ' && row[9] == ' ' {
		stamp, body := row[:8], row[10:]
		bodyStyle := lipgloss.NewStyle().Foreground(text)
		switch {
		case strings.HasPrefix(body, "→ "):
			bodyStyle = lipgloss.NewStyle().Foreground(cyan)
		case strings.Contains(body, "오류") || strings.Contains(body, "실패") || strings.Contains(body, "거절"):
			bodyStyle = lipgloss.NewStyle().Foreground(red)
		case strings.Contains(body, "권한 대기") || strings.Contains(body, "질문 대기") || strings.Contains(body, "확인 필요") ||
			strings.Contains(body, "결과 불명") || strings.Contains(body, "일시정지") || strings.Contains(body, "한도"):
			bodyStyle = lipgloss.NewStyle().Foreground(gold)
		case strings.Contains(body, "응답 종료") || strings.Contains(body, "작업 완료") || strings.HasSuffix(body, "접수"):
			bodyStyle = lipgloss.NewStyle().Foreground(green)
		case strings.HasSuffix(body, " 준비") || strings.HasSuffix(body, " 작업 중"):
			bodyStyle = lipgloss.NewStyle().Foreground(muted)
		}
		return dim(stamp) + "  " + bodyStyle.Render(body)
	}
	return lipgloss.NewStyle().Foreground(text).Render(row)
}

func (t *Tower) historyText(height int) string {
	if len(t.entries) == 0 {
		return dim("아직 기록이 없습니다.")
	}
	rows := t.history.visible(height)
	lines := make([]string, 0, len(rows))
	for _, r := range rows {
		lines = append(lines, styleTimelineRow(r.text))
	}
	return strings.Join(lines, "\n")
}

func (t *Tower) detailTitle() string {
	alias := t.names.alias(t.selected)
	active := lipgloss.NewStyle().Foreground(accent).Bold(true)
	tab := func(label string, on bool) string {
		if on {
			return active.Render("[" + label + "]")
		}
		return dim(label)
	}
	qLabel := "대기열"
	if n := len(t.instructions()); n > 0 {
		qLabel += "(" + itoa(n) + ")"
	}
	return lipgloss.NewStyle().Foreground(text).Bold(true).Render(alias) + "  " +
		tab("답변", t.detail == detailReplies) + " " +
		tab(qLabel, t.detail == detailQueue) + " " +
		tab("미리보기", t.detail == detailPreview)
}

func (t *Tower) detailFooter(width int) string {
	var keys string
	switch t.detail {
	case detailQueue:
		keys = "s 지금 · e 고침 · x 취소 · t 다시 · a/n 정리 · K/J 순서"
	case detailPreview:
		keys = "r 새로 고침 · g 원래 pane 이동 (읽기 전용)"
	default:
		keys = "c 복사 · m 중계 · y 완료 확인 · r 갱신 · g pane이동"
	}
	return dim(ansi.Truncate(keys, width, "…"))
}

func (t *Tower) detailText(width, height int) string {
	bodyHeight := height
	showFoot := height >= 5
	if showFoot {
		bodyHeight = height - 2
	}
	body := t.detailBody(width, max(1, bodyHeight))
	if !showFoot {
		return body
	}
	return body + "\n\n" + t.detailFooter(width)
}

func (t *Tower) detailBody(width, height int) string {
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

const helpText = `보내기       Enter (줄바꿈: Shift+Enter · Alt+Enter · Ctrl+J · 붙여넣기는 제출 안 함)
대상         !별칭 내용 (직접 지시) · 그 밖의 글은 메인 에이전트에게 (메인이 없으면 고른 세션)
한 번에 실행 (입력창에서도 바로 동작 · 초안 유지)
  Ctrl+K     명령 팔레트 (모든 기능을 검색하고 Enter로 실행)
  Ctrl+O     선택한 세션의 원래 pane으로 바로 이동 (팝업 없이 1-step 이동)
  Ctrl+N     세션 초대 (실행 중인 pane 선택 → 별칭 입력, Tab 추천 별칭 · Codex c 복사 / g 이동)
  Ctrl+L     관제탑 · 실행 중인 에이전트 목록 (u 미참여 · g pane 이동)
  Esc        입력창 ↔ 세션 목록 전환 (세션 목록에서는 아래 한 글자 키를 바로 누름)
슬래시 명령  입력창에 /명령 + Enter (세션에 /명령을 그대로 보내려면 !별칭 /명령)
  /go [별칭] 원래 pane 바로 이동 · /invite 초대 · /list 목록 · /exclude [별칭] 제외 · /remove 삭제
  /pause     자동 전달 일시정지·재개 · /share 공유 켜기·끄기 · /timing 전달 시점 전환
  /detail    상세 탭 전환 · /diag 진단 · /proposal 메인 제안 · /delete-tower 탑 삭제 · /help 도움말
세션 목록    ↑↓ / j·k / 1-9 선택 · Enter / g pane 이동 · Space / Esc 입력창
             i 초대 · w 목록 · x 제외/삭제 · p 일시정지 · a 공유 · t 시점 · v 진단 · ? 도움말
상세 패널    Tab 전환 · 1 답변 · 2 대기열 · 3 미리보기 · [ / ] 탭 순환 · g pane 이동 · Esc 입력
  답변       ↑↓ 고르기, c 복사, m 중계, y 작업 완료 확인, r 새로 고침
  대기열     s 지금 보내기(확인 필요), e 고치기, x 취소, t 다시 보내기, a 받음 / n 안 받음, K/J 순서
  미리보기   r 새로 고침 (읽기 전용, 키를 보내지 않음)
기록         PgUp / PgDn (끝에 닿으면 최신을 따라감)
tmux 팝업    어디서나 prefix+v (목록에서 t: 소속 관제탑으로 바로 이동, n: 새 관제탑)
종료         Ctrl+C (초안은 저장되고 다음에 복원)
이전 키 호환 Ctrl+G 뒤 g/i/x/w/d/t/m/p/a/v/?/k/j, F1–F9, Ctrl+S, Ctrl+Enter 도 계속 동작합니다.`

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
