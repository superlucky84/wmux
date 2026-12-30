package tui

import (
	"fmt"
	"image/color"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/store"
)

var (
	accent        = lipgloss.Color("#8B8DFF")
	cyan          = lipgloss.Color("#79D4FF")
	muted         = lipgloss.Color("#7B8499")
	subtle        = lipgloss.Color("#4B5569")
	text          = lipgloss.Color("#E6ECF8")
	green         = lipgloss.Color("#7AD9A8")
	gold          = lipgloss.Color("#F0C674")
	red           = lipgloss.Color("#F48787")
	border        = lipgloss.Color("#2D3548")
	surface       = lipgloss.Color("#1A1F2C")
	surfaceActive = lipgloss.Color("#232B3E")
	keyText       = lipgloss.Color("#BAC4DB")

	// Each provider gets its own color so a session's CLI is recognizable at a glance.
	claudeColor      = lipgloss.Color("#E8916A") // warm coral
	codexColor       = lipgloss.Color("#3DDBD9") // aqua
	antigravityColor = lipgloss.Color("#F38BC8") // pink
)

func providerColor(p string) color.Color {
	switch p {
	case "claude":
		return claudeColor
	case "codex":
		return codexColor
	case "antigravity":
		return antigravityColor
	}
	return keyText
}

// providerTag renders a provider's label in its own color.
func providerTag(p string) string {
	return lipgloss.NewStyle().Foreground(providerColor(p)).Bold(true).Render(providerLabel(p))
}

// colorizeProviders renders s with base, painting provider labels in their own colors.
func colorizeProviders(s string, base lipgloss.Style) string {
	labels := map[string]string{"Claude": "claude", "Codex": "codex", "Antigravity": "antigravity"}
	var b strings.Builder
	for s != "" {
		at, label := -1, ""
		for l := range labels {
			if i := strings.Index(s, l); i >= 0 && (at < 0 || i < at) {
				at, label = i, l
			}
		}
		if at < 0 {
			b.WriteString(base.Render(s))
			break
		}
		if at > 0 {
			b.WriteString(base.Render(s[:at]))
		}
		b.WriteString(providerTag(labels[label]))
		s = s[at+len(label):]
	}
	return b.String()
}

func dim(s string) string { return lipgloss.NewStyle().Foreground(muted).Render(s) }

func hairline(width int) string {
	return lipgloss.NewStyle().Foreground(border).Render(strings.Repeat("─", max(1, width)))
}

func vDivider(height int) string {
	if height <= 0 {
		return ""
	}
	st := lipgloss.NewStyle().Foreground(border)
	bar := st.Render("│")
	cross := st.Render("┼")
	lines := make([]string, height)
	for i := range lines {
		if i == 1 {
			lines[i] = cross
		} else {
			lines[i] = bar
		}
	}
	return strings.Join(lines, "\n")
}

func keyHint(pairs ...string) string {
	if len(pairs) == 0 {
		return ""
	}
	sep := lipgloss.NewStyle().Foreground(subtle).Render("  ·  ")
	kStyle := lipgloss.NewStyle().Foreground(keyText)
	dStyle := lipgloss.NewStyle().Foreground(muted)
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, kStyle.Render(pairs[i])+" "+dStyle.Render(pairs[i+1]))
	}
	return strings.Join(parts, sep)
}

func pill(label string, fg, bg color.Color, bold bool) string {
	st := lipgloss.NewStyle().Foreground(fg).Background(bg).Padding(0, 1)
	if bold {
		st = st.Bold(true)
	}
	return st.Render(label)
}

func activityStyle(s controller.SessionSummary) (icon string, c color.Color) {
	switch {
	case s.Epoch == 0:
		return "○", muted
	case s.PairingPending:
		return "◎", gold
	case s.Activity == controller.ActivityIdle && s.UnreadReply:
		return "★", green
	case s.Activity == controller.ActivityIdle:
		return "●", muted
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
	c := border
	if focused {
		c = accent
	}
	return lipgloss.NewStyle().Width(width).Height(height).Border(lipgloss.RoundedBorder()).BorderForeground(c).Padding(0, 1)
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

// columnView renders one borderless workspace column with a subtle accent header and hairline rule.
func columnView(width, height int, title, content string, focused bool) string {
	innerW := max(1, width-2)
	prefix := "  "
	if focused {
		prefix = lipgloss.NewStyle().Foreground(accent).Bold(true).Render("▎") + " "
	}
	header := ansi.Truncate(title, max(1, innerW-2), "…")
	if !strings.Contains(title, "\x1b[") {
		if focused {
			header = lipgloss.NewStyle().Foreground(text).Bold(true).Render(header)
		} else {
			header = lipgloss.NewStyle().Foreground(muted).Render(header)
		}
	}
	topLine := lipgloss.NewStyle().Width(width).Render(prefix + header)
	if height <= 1 {
		return topLine
	}
	ruleColor := border
	if focused {
		ruleColor = accent
	}
	rule := lipgloss.NewStyle().Foreground(ruleColor).Render(strings.Repeat("─", max(1, width)))
	if height == 2 {
		return lipgloss.JoinVertical(lipgloss.Left, topLine, rule)
	}
	bodyH := height - 2
	body := lipgloss.NewStyle().
		Padding(0, 1).
		Width(width).
		Height(bodyH).
		MaxWidth(width).
		MaxHeight(bodyH).
		Render(content)
	return lipgloss.NewStyle().Width(width).Height(height).MaxWidth(width).MaxHeight(height).
		Render(lipgloss.JoinVertical(lipgloss.Left, topLine, rule, body))
}

// resize applies a new terminal size without touching the draft, the cursor or the reading position.
func (t *Tower) resize(width, height int) {
	t.width, t.height = max(1, width), max(1, height)
	if t.width >= 36 {
		t.history.reflow(t.historyContentWidth(), t.entries)
	}
	focused := t.input.Focused()
	t.input.Focus()
	// The input starts as one line and grows with its content up to this many rows.
	t.input.MaxHeight = max(1, min(8, t.height-20))
	t.input.SetWidth(max(8, t.width-6))
	t.input, _ = t.input.Update(nil)
	if !focused {
		t.input.Blur()
	}
}

func (t *Tower) columns() (sessions, history, detail bool) {
	switch {
	case t.width >= 120:
		return true, true, t.detailShown()
	case t.width >= 96:
		return true, t.focus != focusDetail, t.focus == focusDetail
	}
	return t.focus == focusSessions, t.focus == focusInput, t.focus == focusDetail
}

// columnWidths allocates conversation-first column widths:
// - Wide (>=120): Sessions (32..40) · Activity Log (fills the rest) · Detail (38..60, collapsible with Ctrl+D).
// - Medium (96..119): Sessions (30) + one main column (Activity Log or Detail).
// - Narrow (<96): Full-width active column.
func (t *Tower) columnWidths() (sessW, detailW, histW int) {
	w := max(10, t.width-2)
	switch {
	case t.width >= 120:
		sessW = min(40, max(32, w*22/100))
		detailW = min(60, max(38, w*30/100))
		if !t.detailShown() {
			return sessW, detailW, max(20, w-sessW-1)
		}
		histW = w - sessW - detailW - 2 // 2 vertical hairline dividers
		if histW < 40 {
			detailW = max(30, w-sessW-2-40)
			histW = max(20, w-sessW-detailW-2)
		}
		return sessW, detailW, histW
	case t.width >= 96:
		sessW = 30
		mainW := max(20, w-sessW-1)
		return sessW, mainW, mainW
	default:
		return w, w, w
	}
}

func (t *Tower) historyWidth() int {
	_, _, histW := t.columnWidths()
	return histW
}

func (t *Tower) historyContentWidth() int {
	return max(10, t.historyWidth()-2)
}

type frameLayout struct {
	heading                 string
	page                    lipgloss.Style
	bodyHeight, inputHeight int
}

func (t *Tower) heading() string {
	w := max(10, t.width-2)
	brand := lipgloss.NewStyle().Foreground(accent).Bold(true).Render("◆ wmux")
	name := t.tower.Name
	if name == "" {
		name = t.towerID
	}
	main, shortMain := "메인 없음", "메인 없음"
	noMain := t.loaded && !t.hasMain()
	if noMain {
		main, shortMain = noMainLabel+" · /main", noMainLabel
	}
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
	var optPlain []string
	var optStyled []string
	if t.tower.MainReadReplies {
		optPlain = append(optPlain, " 메인읽기 ON ")
		optStyled = append(optStyled, pill("메인읽기 ON", cyan, surface, true))
	}
	if t.tower.AutoComplete {
		sec := t.tower.AutoCompleteAfterSec
		if sec <= 0 {
			sec = controller.DefaultAutoCompleteAfterSec
		}
		tag := fmt.Sprintf("자동완료 %d초", sec)
		optPlain = append(optPlain, " "+tag+" ")
		optStyled = append(optStyled, pill(tag, cyan, surface, true))
	}
	if t.tower.RelayHaltedReason != "" {
		tag := "⚠ 릴레이 정지"
		optPlain = append(optPlain, " "+tag+" ")
		optStyled = append(optStyled, pill(tag, red, surface, true))
	} else if t.tower.RelayDraining > 0 {
		tag := "릴레이 정리 중"
		optPlain = append(optPlain, " "+tag+" ")
		optStyled = append(optStyled, pill(tag, gold, surface, true))
	} else if t.tower.AutoRelay {
		pct := t.tower.RelayThresholdPct
		if pct <= 0 {
			pct = controller.DefaultRelayThresholdPct
		}
		tag := fmt.Sprintf("릴레이 ON(%d%%)", pct)
		optPlain = append(optPlain, " "+tag+" ")
		optStyled = append(optStyled, pill(tag, green, surface, true))
	}
	if t.tower.AutoPromote {
		tag := "자동승격 ON"
		optPlain = append(optPlain, " "+tag+" ")
		optStyled = append(optStyled, pill(tag, cyan, surface, true))
	}
	fullWithOpts := status
	if len(optPlain) > 0 {
		fullWithOpts = status + "  ·  " + strings.Join(optPlain, "  ·  ")
	}
	chosen := 0
	candidates := []string{fullWithOpts, status, name + " · " + shortMain + " · " + share + " · " + auto,
		shortShare + " · " + shortAuto + " · " + name}
	if noMain {
		candidates[3] = shortShare + " · " + shortAuto + " · " + shortMain + " · " + name
	}
	for i, candidate := range candidates {
		status, chosen = candidate, i
		if lipgloss.Width(candidate) <= w-8 {
			break
		}
	}
	shareStyled := lipgloss.NewStyle().Foreground(muted).Render(share)
	if t.tower.SharingEnabled {
		shareStyled = pill(share, green, surface, true)
	}
	autoStyled := lipgloss.NewStyle().Foreground(green).Render(auto)
	if t.tower.AutomationPaused {
		autoStyled = pill(auto, gold, surface, true)
	}
	shortShareStyled := lipgloss.NewStyle().Foreground(muted).Render(shortShare)
	if t.tower.SharingEnabled {
		shortShareStyled = lipgloss.NewStyle().Foreground(green).Bold(true).Render(shortShare)
	}
	shortAutoStyled := lipgloss.NewStyle().Foreground(green).Render(shortAuto)
	if t.tower.AutomationPaused {
		shortAutoStyled = lipgloss.NewStyle().Foreground(gold).Bold(true).Render(shortAuto)
	}
	mainStyled, shortMainStyled := dim(main), dim(shortMain)
	if noMain {
		mainStyled = pill(main, gold, surface, true)
		shortMainStyled = lipgloss.NewStyle().Foreground(gold).Bold(true).Render(shortMain)
	}
	nameStyled := lipgloss.NewStyle().Foreground(text).Bold(true).Render(name)
	sep := lipgloss.NewStyle().Foreground(subtle).Render("  ·  ")
	tightSep := lipgloss.NewStyle().Foreground(subtle).Render(" · ")
	var styledStatus string
	switch chosen {
	case 0:
		styledStatus = nameStyled + sep + mainStyled + sep + shareStyled + sep + autoStyled
		if len(optStyled) > 0 {
			styledStatus += sep + strings.Join(optStyled, sep)
		}
	case 1:
		styledStatus = nameStyled + sep + mainStyled + sep + shareStyled + sep + autoStyled
	case 2:
		styledStatus = nameStyled + tightSep + shortMainStyled + tightSep + shareStyled + tightSep + autoStyled
	default:
		styledStatus = shortShareStyled + tightSep + shortAutoStyled + tightSep + nameStyled
		if noMain {
			styledStatus = shortShareStyled + tightSep + shortAutoStyled + tightSep + shortMainStyled + tightSep + nameStyled
		}
	}
	if lipgloss.Width(ansi.Strip(styledStatus)) > max(1, w-8) {
		styledStatus = ansi.Truncate(styledStatus, max(1, w-8), "…")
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
	targetColor := accent
	if strings.HasPrefix(typed, "!") {
		var highlightGold bool
		target, projHint, highlightGold = t.previewBangTarget(typed)
		if highlightGold {
			targetColor = gold
		}
	}
	timing := "시점 " + conditionLabel(t.timing)
	line2Plain := target + "  ·  " + timing + projHint
	line2 := lipgloss.NewStyle().Foreground(targetColor).Bold(true).Render(target) + sep +
		lipgloss.NewStyle().Foreground(keyText).Render(timing) + dim(projHint)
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
		line2 = lipgloss.NewStyle().Foreground(gold).Bold(true).Render(line2Plain)
	}
	if t.relay != nil {
		line2Plain = "중계 중: " + t.relay.from + "의 답변"
		if s, ok := t.session(t.relay.target); ok {
			line2Plain += " → " + s.Alias
		} else {
			line2Plain += " → (대상 고르는 중)"
		}
		line2 = lipgloss.NewStyle().Foreground(gold).Bold(true).Render(line2Plain)
	}
	if lipgloss.Width(line2Plain) > w {
		line2 = ansi.Truncate(line2, w, "…")
	}

	line3 := ""
	switch {
	case t.suggestFirst():
		line3 = t.suggestLine(w)
	case t.notice != "":
		c := green
		dot := "● "
		if t.noticeErr {
			c = red
			dot = "✕ "
		}
		line3 = lipgloss.NewStyle().Foreground(c).Render(ansi.Truncate(dot+t.notice, w, "…"))
	case t.width < 120:
		line3 = ansi.Truncate(t.tabStrip(), w, "…")
	case t.tower.AutomationPaused:
		line3 = lipgloss.NewStyle().Foreground(gold).Render(ansi.Truncate("▲ 일시정지 중 · /pause 또는 Ctrl+K로 재개 (직접 지시는 나감)", w, "…"))
	case len(t.sessions()) == 0:
		line3 = ansi.Truncate(keyHint("Ctrl+L", "실행 중인 에이전트", "Ctrl+N", "초대 / 새 세션(n)", "/launch", "새 세션 실행"), w, "…")
	}
	head := brand + "  " + styledStatus
	t.placeUsage(w, &head, &line2)
	if line3 != "" {
		return lipgloss.JoinVertical(lipgloss.Left, head, line2, line3, hairline(w))
	}
	return lipgloss.JoinVertical(lipgloss.Left, head, line2, hairline(w))
}

func (t *Tower) tabStrip() string {
	tab := func(label string, on bool) string {
		if on {
			return pill("["+label+"]", accent, surfaceActive, true)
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
	page := lipgloss.NewStyle().Padding(0, 1).MaxWidth(t.width).MaxHeight(t.height)
	heading := t.heading()
	inputHeight := t.input.Height() + 3
	body := max(4, t.height-page.GetVerticalFrameSize()-lipgloss.Height(heading)-inputHeight-1)
	return frameLayout{heading: heading, page: page, bodyHeight: body, inputHeight: inputHeight}
}

func (t *Tower) scrollHistory(direction int) {
	if t.width >= 36 && t.height >= 17 {
		t.history.reflow(t.historyContentWidth(), t.entries)
		t.history.scroll(max(1, t.layout().bodyHeight-2), direction)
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
	if t.launch != nil {
		return t.overlayPanel("새 세션 실행", t.launchText()), nil
	}
	if t.cont != nil {
		return t.overlayPanel(t.continueTitle(), t.continueText()), nil
	}
	if t.rename != nil {
		return t.overlayPanel("세션 이름 변경", t.renameText()), nil
	}
	if t.role != nil {
		return t.overlayPanel("세션 역할(Role) 설정", t.roleText()), nil
	}
	if t.mainForm != nil {
		return t.overlayPanel("메인 에이전트 고르기", t.mainFormText()), nil
	}
	if t.notify != nil {
		return t.overlayBox("알림 설정", t.notifyText()), nil
	}
	if t.tmpl != nil {
		title := "워크플로우 프리셋 · /run"
		if t.tmpl.confirmName != "" {
			title = "프리셋 세션 실행 확인"
		}
		return t.overlayBox(title, t.templateText()), nil
	}
	switch t.overlay {
	case overlayPalette:
		return t.overlayBox("명령 팔레트", t.paletteText()), nil
	case overlayHelp:
		return t.overlayBox("도움말", helpText), nil
	case overlayDiagnostics:
		return t.overlayBox("진단  ·  로그인과 서비스별 기능 수준", t.diagnosticsText()), nil
	case overlayUsage:
		return t.overlayBox("남은 한도  ·  ↑↓ PgUp/PgDn 이동 · r 새로 고침", t.scrollText()), nil
	case overlayAutoRelay:
		return t.overlayBox("토큰 자동 릴레이 · 자동 승격  ·  ↑↓ 이동", t.scrollText()), nil
	case overlayRelay:
		return t.overlayBox("중계 확인", t.relayText()), nil
	case overlayRebind:
		r := t.rule.Source
		return t.overlayBox("기준 작업 이동 · Enter 확인", fmt.Sprintf("%s · %s\n기존 %s (%s)\n최신 %s (%s)\n\n최신 작업이 이미 완료됐다면 그 답변으로 즉시 조건을 충족합니다.", r.Alias, clip(t.rule.Body, 32), t.rule.SourceTaskRunID, taskStateLabel(r.State), r.Latest, taskStateLabel(r.LatestState))), nil
	case overlaySource:
		r := t.ruleReply
		hint := "읽는 중…"
		if r.ReplyID != "" {
			hint = taskStateLabel(r.TaskState) + " · " + clock(r.CapturedAt)
		}
		if r.Truncated {
			hint += " · 일부만 저장됨"
		}
		if r.TaskState == controller.TaskCompletionPending {
			hint += " · y 이 작업 완료 확정 (연결된 모든 완료 지시에 적용)"
		}
		return t.overlayBox("기준 답변 · ↑↓ 이동", t.rule.SourceStatus()+"\n"+hint+"\n"+t.scrollText()), nil
	case overlayProposal:
		title := "메인 제안 · ↑↓ 이동 · Space 선택 · e 수정 · Enter 승인 · n 나중에 · Esc 거절"
		if t.proposalEditing() {
			title = "메인 제안 · 본문 수정 (Enter 저장 · Shift+Enter 줄바꿈 · Esc 편집 취소)"
		}
		return t.overlayPanel(title, t.scrollText()), nil
	case overlayPromote:
		return t.promoteView(), nil
	case overlayStatusLine:
		return t.statusLineView(), nil
	case overlayEnded:
		return t.endedView(), nil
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
			body := fmt.Sprintf("%s (%s) 세션을 이 관제탑에서 제외하고 목록에서 삭제할까요?\n\n"+
				"• 원래 실행 중인 CLI와 대화는 종료되지 않고 그대로 유지됩니다.\n"+
				"• 전송 대기 중인 사용자 지시 %d개는 보류(waiting_target)로 바뀝니다.\n"+
				"• 별칭 %s은(는) 바로 다시 사용할 수 있습니다.\n\n"+
				"%s", s.Alias, providerLabel(s.Provider), held, s.Alias, dim("Enter/y 제외 후 삭제  ·  e 목록에 남기고 제외만  ·  Esc/n 취소"))
			return t.overlayBox("세션 제외 확인", body), nil
		}
	case overlayDeleteTower:
		if tw := t.deleteTower; tw != nil {
			if store.IsEventTower(tw.ID) {
				return t.overlayBox("목록 등록 해제", unregisterMessage(tw.Name)+"\n\n"+dim("Enter/y 등록 해제  ·  Esc/n 취소")), nil
			}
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
		innerW := max(10, t.width-10)
		for i, row := range rows[start:min(len(rows), start+visible)] {
			line := ansi.Truncate(row.label, max(1, innerW-2), "…")
			if start+i == cursor {
				lines = append(lines, lipgloss.NewStyle().Foreground(accent).Background(surface).Bold(true).Width(innerW).Render("› "+line))
			} else {
				lines = append(lines, "  "+line)
			}
		}
		lines = append(lines, "",
			keyHint("Enter", "전환/선택", "n", "새 관제탑", "g", "pane 이동", "d", "탑/세션 삭제"))
		return t.overlayBox("관제탑 · 세션", strings.Join(lines, "\n")), nil
	}
	w := t.width - 2
	l := t.layout()
	showSessions, showHistory, showDetail := t.columns()
	sessW, detailW, histW := t.columnWidths()
	var parts []string
	if showSessions {
		sessContent, above, below := t.sessionListView(max(1, sessW-2), max(1, l.bodyHeight-2))
		sessTitle := fmt.Sprintf("세션  %d", len(t.sessions()))
		var extras []string
		if t.tower.SessionSort != "" && t.tower.SessionSort != controller.SessionSortCreated {
			extras = append(extras, lipgloss.NewStyle().Foreground(cyan).Render(sessionSortShortLabel(t.tower.SessionSort)))
		}
		if n := t.unreadCount(); n > 0 {
			extras = append(extras, lipgloss.NewStyle().Foreground(green).Bold(true).Render(fmt.Sprintf("★%d", n)))
		}
		if above > 0 || below > 0 {
			var arrows []string
			if above > 0 {
				arrows = append(arrows, fmt.Sprintf("↑%d", above))
			}
			if below > 0 {
				arrows = append(arrows, fmt.Sprintf("↓%d", below))
			}
			extras = append(extras, dim(strings.Join(arrows, " ")))
		}
		if len(extras) > 0 {
			sessTitle = lipgloss.NewStyle().Foreground(text).Bold(t.focus == focusSessions).Render(sessTitle) +
				"  " + strings.Join(extras, "  ")
		}
		parts = append(parts, columnView(sessW, l.bodyHeight, sessTitle, sessContent, t.focus == focusSessions))
	}
	// Conversation-first order: Sessions · Activity Log (the main agent conversation) · Detail (collapsible).
	if showHistory {
		histTitle := "활동 로그"
		if t.history.top != nil {
			histTitle += "  ↑"
		}
		if t.width >= 120 && !t.detailShown() {
			histTitle = lipgloss.NewStyle().Foreground(text).Bold(t.focus == focusInput).Render(histTitle) + "  " + dim("Ctrl+D 상세 펴기")
		}
		parts = append(parts, columnView(histW, l.bodyHeight, histTitle, t.historyText(max(1, l.bodyHeight-2)), t.focus == focusInput))
	}
	if showDetail {
		parts = append(parts, columnView(detailW, l.bodyHeight, t.detailTitle(), t.detailText(max(1, detailW-2), max(1, l.bodyHeight-2)), t.focus == focusDetail))
	}
	div := vDivider(l.bodyHeight)
	var body string
	for i, p := range parts {
		if i > 0 {
			body = lipgloss.JoinHorizontal(lipgloss.Top, body, div, p)
		} else {
			body = p
		}
	}
	before := lipgloss.JoinVertical(lipgloss.Left, l.heading, body)
	title := lipgloss.NewStyle().Foreground(keyText).Bold(true).Render("메시지") + "  " +
		dim("!별칭·!1,2·!*·!! 직접 지시 · /명령 (Tab 자동완성 · ↑↓ 히스토리 · Shift+Enter 줄바꿈)")
	if hint := t.inputHint(); hint != "" && t.editing == nil && t.relay == nil {
		title = lipgloss.NewStyle().Foreground(cyan).Render(hint)
	} else if t.restored {
		title = lipgloss.NewStyle().Foreground(gold).Render("메시지 (저장된 초안을 복원했습니다 · 자동 전송 안 함)")
	}
	input := panel(w, l.inputHeight, title, t.input.View(), t.focus == focusInput)
	var footStr string
	switch {
	case t.prefix:
		footStr = keyHint("Ctrl+G", "대기", "g", "pane이동", "i", "초대", "x", "제외", "w", "목록", "d", "상세", "t", "시점", "p", "정지", "a", "공유", "?", "도움말", "Esc", "취소")
	case t.focus == focusSessions:
		footStr = keyHint("↑↓/1-9", "선택", "A", "주의", "n", "새응답", "Enter/g", "이동", "s", "정렬", "K/J", "순서", "i", "초대", "l", "실행", "r", "이름", "e", "역할", "x", "제외", "Ctrl+K", "명령")
	case t.focus == focusDetail:
		footStr = keyHint("1", "답변", "2", "대기열", "3", "미리보기", "g", "pane이동", "Esc", "입력", "Tab", "포커스", "Ctrl+D", "상세 접기", "Ctrl+K", "명령", "Ctrl+C", "종료")
	default:
		detailHint := "상세 접기"
		if (t.width >= 120 && !t.detailShown()) || (t.width < 120 && t.focus != focusDetail) {
			detailHint = "상세 펴기"
		}
		footStr = keyHint("Ctrl+K", "명령", "Ctrl+D", detailHint, "Ctrl+O", "pane이동", "Ctrl+N", "초대", "Ctrl+L", "목록", "Esc", "세션", "Tab", "포커스", "Ctrl+C", "종료")
	}
	foot := ansi.Truncate(footStr, w, "…")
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
	w, h := max(24, t.width-4), max(8, t.height-2)
	header := lipgloss.NewStyle().Foreground(accent).Bold(true).Render("◆ ") +
		lipgloss.NewStyle().Foreground(text).Bold(true).Render(title)
	if strings.Contains(title, "\x1b[") {
		header = title
	}
	innerW := max(1, w-4)
	content := hairline(innerW) + "\n" + body
	return lipgloss.NewStyle().Padding(1, 2).Render(panel(w, h, header, content, true))
}

func (t *Tower) sessionList(width int) string {
	out, _, _ := t.sessionListView(width, 0)
	return out
}

func (t *Tower) sessionListView(width, height int) (content string, above, below int) {
	if !t.loaded {
		return dim("불러오는 중…"), 0, 0
	}
	sessions := t.sessions()
	if len(sessions) == 0 {
		return dim("참여한 세션이 없습니다.\n\n") +
			keyHint("Ctrl+L", "에이전트 목록") + "\n" +
			keyHint("Ctrl+N", "세션 초대 (n 새 세션)") + "\n" +
			keyHint("/launch", "새 세션 실행"), 0, 0
	}
	mode := t.tower.SessionSort
	if mode == "" {
		mode = controller.SessionSortCreated
	}
	// Detect distinct cleaned project roots sharing the same basename so project group headers disambiguate them.
	projectRootsByBase := map[string]map[string]bool{}
	if mode == controller.SessionSortProject {
		for _, s := range sessions {
			clean := strings.TrimSpace(s.ProjectRoot)
			if clean == "" {
				continue
			}
			clean = filepath.Clean(clean)
			base := shortProject(clean)
			if projectRootsByBase[base] == nil {
				projectRootsByBase[base] = map[string]bool{}
			}
			projectRootsByBase[base][clean] = true
		}
	}
	groupInfo := func(s controller.SessionSummary) (key, title string) {
		switch mode {
		case controller.SessionSortTmux:
			if s.TmuxSession == "" {
				return "\x00empty", "▸ (tmux 미지정)"
			}
			return s.TmuxSession, "▸ tmux: " + s.TmuxSession
		case controller.SessionSortProject:
			clean := strings.TrimSpace(s.ProjectRoot)
			if clean == "" {
				return "\x00empty", "▸ (경로 없음)"
			}
			clean = filepath.Clean(clean)
			proj := shortProject(clean)
			label := proj
			if len(projectRootsByBase[proj]) > 1 {
				parent := filepath.Base(filepath.Dir(clean))
				if parent != "" && parent != "." && parent != "/" {
					label = parent + "/" + proj
				}
			}
			return clean, "▸ " + label
		default:
			return "", ""
		}
	}
	cards := make([]string, len(sessions))
	heights := make([]int, len(sessions))
	groupKeys := make([]string, len(sessions))
	groupHeaders := make([]string, len(sessions))
	sel := 0
	for i, s := range sessions {
		selected := s.SessionID == t.selected
		if selected {
			sel = i
		}
		marker, fg := "  ", text
		if selected {
			marker, fg = "› ", accent
		}
		if s.Epoch == 0 {
			fg = muted
		}
		icon, stateColor := activityStyle(s)
		state := sessionActivityDisplay(s)
		num := itoa(sessionNumber(sessions, i)) + " "
		head, prov := marker+num+s.Alias+"  ", providerLabel(s.Provider)
		labelSt := lipgloss.NewStyle().Foreground(fg).Bold(selected)
		provSt := lipgloss.NewStyle().Foreground(providerColor(s.Provider)).Bold(true)
		if s.Epoch == 0 {
			provSt = lipgloss.NewStyle().Foreground(muted)
		}
		if selected {
			labelSt = labelSt.Background(surface)
			provSt = provSt.Background(surface)
		}
		var label string
		if used := lipgloss.Width(head + prov); used <= width {
			label = labelSt.Render(head) + provSt.Render(prov)
			if selected && used < width {
				label += lipgloss.NewStyle().Background(surface).Render(strings.Repeat(" ", width-used))
			}
		} else {
			if selected {
				labelSt = labelSt.Width(width)
			}
			label = labelSt.Render(ansi.Truncate(head+prov, width, "…"))
		}

		statusStyle := lipgloss.NewStyle().Foreground(stateColor)
		if needsAttention(s.Activity) || isUnreadReply(s) {
			statusStyle = statusStyle.Bold(true)
		}
		statusLine := statusStyle.Render("   " + icon + " " + state)
		if s.Attention > 0 {
			statusLine += lipgloss.NewStyle().Foreground(gold).Bold(true).Render(fmt.Sprintf("  주의 %d", s.Attention))
		}
		if left, ok := t.sessionLow(s.SessionID); ok {
			statusLine += usageStyle(left).Render("  한도 ⚠" + usagePercent(left))
		}
		statusLine = ansi.Truncate(statusLine, width, "…")
		if selected {
			statusLine = lipgloss.NewStyle().Background(surface).Width(width).Render(statusLine)
		}

		waiting := 0
		for _, in := range t.snap.Instructions {
			if in.Target.SessionID == s.SessionID && (in.State == "registered" || in.State == "waiting_condition" || in.State == "waiting_target") {
				waiting++
			}
		}
		card := label + "\n" + statusLine
		if line, c := handoffCardLine(s); line != "" {
			missSt := lipgloss.NewStyle().Foreground(c).Bold(c == gold)
			if selected {
				missSt = missSt.Background(surface).Width(width)
			}
			card += "\n" + missSt.Render(ansi.Truncate(line, width, "…"))
		}
		if s.PairingPending && s.PairingCode != "" {
			// The pairing command stays visible here even while the detail column is folded.
			joinSt := lipgloss.NewStyle().Foreground(gold)
			if selected {
				joinSt = joinSt.Background(surface).Width(width)
			}
			card += "\n" + joinSt.Render(ansi.Truncate("  !wmux join --code "+s.PairingCode, width, "…"))
		}
		var meta []string
		if s.Role != "" {
			meta = append(meta, "["+s.Role+"]")
		}
		if br := gitBranchLabel(s); br != "" {
			meta = append(meta, br)
		}
		if mode != controller.SessionSortTmux && s.TmuxSession != "" {
			meta = append(meta, "tmux:"+s.TmuxSession)
		}
		if waiting > 0 {
			meta = append(meta, fmt.Sprintf("예약 %d", waiting))
		}
		if mode != controller.SessionSortProject {
			if proj := shortProject(s.ProjectRoot); proj != "" {
				meta = append(meta, proj)
			}
		}
		if len(meta) > 0 {
			metaLine := ansi.Truncate("   "+strings.Join(meta, " · "), width, "…")
			metaSt := lipgloss.NewStyle().Foreground(muted)
			if selected {
				metaSt = metaSt.Background(surface).Width(width)
			}
			card += "\n" + metaSt.Render(metaLine)
		}
		gKey, gTitle := groupInfo(s)
		groupKeys[i] = gKey
		if gTitle != "" {
			groupHeaders[i] = lipgloss.NewStyle().Foreground(cyan).Bold(true).Render(ansi.Truncate(gTitle, width, "…"))
			if i == 0 || groupKeys[i] != groupKeys[i-1] {
				card = groupHeaders[i] + "\n" + card
			}
		}
		cards[i] = card
		heights[i] = strings.Count(card, "\n") + 1
	}
	if height <= 0 {
		return strings.Join(cards, "\n\n"), 0, 0
	}
	top, end, used := sessionWindow(heights, sel, t.sessionTop, height)
	t.sessionTop = top
	above, below = top, len(cards)-end
	visible := append([]string{}, cards[top:end]...)
	// If scrolling started mid-group, show the group header above the first visible card when height allows.
	if top > 0 && groupHeaders[top] != "" && groupKeys[top] == groupKeys[top-1] && used+1 <= height {
		visible[0] = groupHeaders[top] + "\n" + visible[0]
		used++
	}
	out := strings.Join(visible, "\n\n")
	if below > 0 && used+1 <= height {
		out += "\n" + dim(ansi.Truncate(fmt.Sprintf("  ↓ %d개 더", below), width, "…"))
	}
	return out, above, below
}

// sessionWindow computes the [top, end) slice of variable-height session cards (separated by 1 blank line) that fits
// within availH lines while keeping the selected card sel completely visible.
func sessionWindow(heights []int, sel, currentTop, availH int) (top, end, used int) {
	n := len(heights)
	if n == 0 {
		return 0, 0, 0
	}
	sel = max(0, min(sel, n-1))
	top = max(0, min(currentTop, n-1))
	availH = max(1, availH)
	span := func(a, b int) int {
		lines := b - a // blank separator lines between cards
		for i := a; i <= b; i++ {
			lines += heights[i]
		}
		return lines
	}
	if sel < top {
		top = sel
	}
	for top < sel && span(top, sel) > availH {
		top++
	}
	for top > 0 && span(top-1, n-1) <= availH {
		top--
	}
	end = top + 1
	used = heights[top]
	for end < n && used+1+heights[end] <= availH {
		used += 1 + heights[end]
		end++
	}
	return top, end, used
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
		styled := bodyStyle.Render(body)
		if !strings.HasPrefix(body, "→ ") && !strings.Contains(body, " · ") && !strings.Contains(body, "\"") {
			// Provider names are labels here ("A 참여 (Codex)"), not text the user or an agent wrote.
			styled = colorizeProviders(body, bodyStyle)
		}
		return lipgloss.NewStyle().Foreground(subtle).Render(stamp) + "  " + styled
	}
	return lipgloss.NewStyle().Foreground(text).Render(row)
}

func (t *Tower) historyText(height int) string {
	if len(t.entries) == 0 {
		return dim("아직 기록이 없습니다.")
	}
	t.history.reflow(t.historyContentWidth(), t.entries) // the log's width follows the detail column (no-op when unchanged)
	rows := t.history.visible(height)
	lines := make([]string, 0, len(rows))
	for _, r := range rows {
		lines = append(lines, styleTimelineRow(r.text))
	}
	return strings.Join(lines, "\n")
}

func gitBranchLabel(s controller.SessionSummary) string {
	if s.GitBranch == "" {
		return ""
	}
	if s.GitWorktree {
		return "⎇ " + s.GitBranch + "(wt)"
	}
	return "⎇ " + s.GitBranch
}

func (t *Tower) detailTitle() string {
	alias := t.names.alias(t.selected)
	tab := func(label string, on bool) string {
		if on {
			return pill("["+label+"]", accent, surfaceActive, true)
		}
		return dim(" " + label + " ")
	}
	qLabel := "대기열"
	if n := len(t.instructions()); n > 0 {
		qLabel += "(" + itoa(n) + ")"
	}
	statusBadge, provTag, roleTag, gitTag := "", "", "", ""
	if s, ok := t.session(t.selected); ok {
		provTag = " " + providerTag(s.Provider)
		if s.Role != "" {
			roleTag = " " + lipgloss.NewStyle().Foreground(cyan).Render("["+s.Role+"]")
		}
		if br := gitBranchLabel(s); br != "" {
			gitTag = "  " + dim(clip(br, 20))
		}
		icon, c := activityStyle(s)
		st := lipgloss.NewStyle().Foreground(c)
		if isUnreadReply(s) || needsAttention(s.Activity) {
			st = st.Bold(true)
		}
		statusBadge = "   " + st.Render(icon+" "+sessionActivityDisplay(s))
	}
	return lipgloss.NewStyle().Foreground(text).Bold(true).Render(alias) + provTag + roleTag + "  " +
		tab("답변", t.detail == detailReplies) + " " +
		tab(qLabel, t.detail == detailQueue) + " " +
		tab("미리보기", t.detail == detailPreview) + statusBadge + gitTag
}

func (t *Tower) detailFooter(width int) string {
	var foot string
	switch t.detail {
	case detailQueue:
		foot = keyHint("s", "지금", "e", "고침", "x", "취소", "t", "다시", "a/n", "정리", "K/J", "순서")
		if list := t.instructions(); t.queueCursor < len(list) && list[t.queueCursor].State == "waiting_condition" && list[t.queueCursor].Condition == controller.AfterTaskCompletion {
			foot = keyHint("o", "기준 답변", "b", "최신 작업으로 이동", "x", "취소")
		}
		if list := t.instructions(); t.queueCursor < len(list) && list[t.queueCursor].AwaitingHandoff() {
			foot = keyHint("h", "인계 재요청", "p", "마지막 답변 승격")
		}
	case detailPreview:
		foot = keyHint("r", "새로 고침", "g", "원래 pane 이동") + dim(" (읽기 전용)")
	default:
		if _, _, ok := t.selectedPairingCmd(); ok {
			foot = keyHint("c", "연결 명령 복사", "g", "복사 후 pane이동", "r", "갱신")
		} else {
			foot = keyHint("c", "복사", "m", "중계", "y", "완료 확인", "r", "갱신", "g", "pane이동")
		}
	}
	return ansi.Truncate(foot, width, "…")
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
	// Pad body to push the subtle hairline + action bar cleanly to the bottom of the detail workspace.
	bodyLines := strings.Split(body, "\n")
	if len(bodyLines) > bodyHeight {
		bodyLines = bodyLines[:bodyHeight]
	}
	for len(bodyLines) < bodyHeight {
		bodyLines = append(bodyLines, "")
	}
	return strings.Join(bodyLines, "\n") + "\n" + hairline(width) + "\n" + t.detailFooter(width)
}

func (t *Tower) detailBody(width, height int) string {
	switch t.detail {
	case detailQueue:
		list := t.instructions()
		if len(list) == 0 {
			return dim("등록한 지시가 없습니다.")
		}
		var lines []string
		lines = append(lines, dim(ansi.Truncate("정렬: 대상별 순번(#)순 · 동률은 등록 시각, ID순", width, "…")))
		cursorLine := 0
		for i, in := range list {
			if i == t.queueCursor {
				cursorLine = len(lines)
			}
			selected := i == t.queueCursor && t.focus == focusDetail
			marker := "  "
			if selected {
				marker = "› "
			}
			state := instructionStateLabel(in.State)
			held := in.State == "delivery_unknown" && in.WaitReason == providers.HeldReason
			if held {
				state = "작업 후 처리 대기"
			}
			if in.State == "registered" && in.ConfirmRequested && in.ConfirmedAt == "" {
				state = "확인 필요(s)"
			} else if in.State == "registered" && in.ConfirmedAt != "" {
				state = "보내기 확인됨"
			}
			clipW := max(24, width-32)
			posTag := fmt.Sprintf("#%d", in.Position)
			label := fmt.Sprintf("%s%s · %s · %s · %s · %s · %s", marker, posTag, clock(in.CreatedAt), originLabel(in.Origin), state, conditionLabel(in.Condition), clip(in.Body, clipW))
			if in.AttachmentCount > 0 {
				label = fmt.Sprintf("%s%s · 첨부 %d개 · %s · %s · %s · %s · %s", marker, posTag, in.AttachmentCount, clock(in.CreatedAt), originLabel(in.Origin), state, conditionLabel(in.Condition), clip(in.Body, clipW))
			}
			if in.Handoff != nil {
				label = marker + posTag + " · " + clock(in.CreatedAt) + " · " + clip(ansi.Strip(in.HandoffStatus()), clipW) + " · " + state + " · " + clip(ansi.Strip(in.Body), clipW)
			}
			c := text
			if (in.State == "delivery_unknown" && !held) || in.State == "not_sent" || in.State == "waiting_target" || (in.ConfirmRequested && in.ConfirmedAt == "") || in.MissedHandoff {
				c = gold
			} else if in.HandoffAsking {
				c = cyan
			}
			st := lipgloss.NewStyle().Foreground(c)
			if selected {
				st = st.Background(surface).Bold(true).Width(width)
			}
			lines = append(lines, st.Render(ansi.Truncate(label, width, "…")))
			if selected {
				reg := fullClock(in.CreatedAt)
				if age := relativeAge(in.CreatedAt, nowFunc()); age != "" {
					reg += " (" + age + ")"
				}
				lines = append(lines, dim(ansi.Truncate(fmt.Sprintf("    순번 #%d · 등록 %s · %s", in.Position, reg, conditionLabel(in.Condition)), width, "…")))
			}
			if in.Source != nil {
				lines = append(lines, dim(ansi.Truncate("    "+in.SourceStatus(), width, "…")))
			}
			if selected && in.Handoff != nil {
				lines = append(lines, dim(ansi.Truncate("    "+state+" · "+in.ID, width, "…")))
				lines = append(lines, dim(ansi.Truncate("    "+clip(ansi.Strip(in.Body), max(1, width)), width, "…")))
				if in.Handoff.Report != "" {
					lines = append(lines, strings.Split(ansi.Hardwrap(ansi.Strip(in.Handoff.Report), max(1, width-2), true), "\n")...)
				}
			}
			annotated := in
			if liveReason := t.waiting[in.ID]; liveReason != "" {
				annotated.WaitReason = liveReason
			}
			attr := controller.AttributeWait(annotated, t.names.alias(in.Target.SessionID))
			switch {
			case held && attr.Line != "":
				lines = append(lines, dim(ansi.Truncate("    "+attr.Line, width, "…")))
			case attr.Line != "":
				lineSt := lipgloss.NewStyle().Foreground(gold)
				if in.MissedHandoff {
					lineSt = lineSt.Bold(true)
				} else if in.HandoffAsking {
					lineSt = lipgloss.NewStyle().Foreground(cyan)
				}
				lines = append(lines, lineSt.Render(ansi.Truncate("    "+attr.Line, width, "…")))
			}
			if !held && annotated.WaitReason != "" && (attr.Line == "" || in.State == "delivery_unknown") {
				lines = append(lines, lipgloss.NewStyle().Foreground(gold).Render(ansi.Truncate("    보내지 않은 이유: "+annotated.WaitReason, width, "…")))
			}
		}
		if cursorLine >= height-4 && cursorLine > 1 {
			lines = append(lines[:1], lines[cursorLine:]...)
		}
		if t.queueCursor < len(list) && t.attemptsFor == list[t.queueCursor].ID {
			lines = append(lines, "", hairline(width), lipgloss.NewStyle().Foreground(keyText).Bold(true).Render("전달 내역"))
			if len(t.attempts) == 0 {
				lines = append(lines, dim("  아직 보낸 적이 없습니다."))
			}
			for _, a := range t.attempts {
				line := "  " + clock(a.StartedAt) + "  " + instructionStateLabel(a.State)
				if a.Receipt != "" {
					line += " · " + a.Receipt
				}
				if a.Reason != "" {
					line += " · " + clip(a.Reason, max(30, width-24))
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
	var banner []string
	if _, joinCmd, ok := t.selectedPairingCmd(); ok {
		banner = []string{
			lipgloss.NewStyle().Foreground(gold).Bold(true).Render(ansi.Truncate("● 대화 연결 대기 — 15분 안에 해당 Codex에서 실행하세요", width, "…")),
			lipgloss.NewStyle().Foreground(accent).Bold(true).Render(ansi.Truncate("  "+joinCmd, width, "…")),
			ansi.Truncate("  "+keyHint("c", "연결 명령 복사", "g", "복사 후 pane 바로 이동"), width, "…"),
			"",
		}
	}
	if t.repliesFor != t.selected {
		if len(banner) > 0 {
			return strings.Join(append(banner, dim("불러오는 중…")), "\n")
		}
		return dim("불러오는 중…")
	}
	if len(t.replies) == 0 {
		if len(banner) > 0 {
			return strings.Join(append(banner, dim("연결이 끝나면 세션의 답변이 여기에 표시됩니다.")), "\n")
		}
		return dim("저장된 답변이 없습니다.\n\n") +
			dim("세션이 응답을 마치면 답변이 여기에 표시됩니다.")
	}
	lines := append([]string{}, banner...)
	listCap := min(5, max(2, height/4))
	for i, r := range t.replies {
		if i >= listCap {
			break
		}
		selected := i == t.replyCursor
		marker := "  "
		if selected {
			marker = "› "
		}
		summary := ansi.Truncate(fmt.Sprintf("%s%s  %s  %s", marker, clock(r.CapturedAt), replyTaskStateLabel(r), clip(r.Content, max(30, width-22))), width, "…")
		st := lipgloss.NewStyle().Foreground(muted)
		if selected {
			st = lipgloss.NewStyle().Foreground(text).Background(surface).Bold(true).Width(width)
		}
		lines = append(lines, st.Render(summary))
	}
	if r, ok := t.currentReply(); ok {
		stateColor := green
		if r.TaskState == controller.TaskCompletionPending {
			stateColor = cyan
		}
		metaHeader := lipgloss.NewStyle().Foreground(keyText).Bold(true).Render("선택한 답변") +
			"  " + lipgloss.NewStyle().Foreground(stateColor).Render(replyTaskStateLabel(r)) +
			"  " + dim(clock(r.CapturedAt))
		lines = append(lines, hairline(width), metaHeader, "")
		wrapped := strings.Split(ansi.Hardwrap(r.Content, width, true), "\n")
		room := max(1, height-len(lines))
		if len(wrapped) > room {
			wrapped = append(wrapped[:room-1], dim("…"))
		}
		for _, wl := range wrapped {
			lines = append(lines, lipgloss.NewStyle().Foreground(text).Render(wl))
		}
	}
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
		fmt.Fprintf(&b, "%s  로그인 %s  %s\n", lipgloss.NewStyle().Foreground(text).Bold(true).Render(providerLabel(p.Provider)), p.Login, dim(p.LoginDetail))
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
대상         !별칭 / !번호 내용 (단일) · !1,2 / !A,B 내용 (다중) · !* 내용 (활성 전체 브로드캐스트) · !! 내용 (선택 세션)
             그 밖의 글은 메인 에이전트에게 (메인이 없으면 고른 세션) · ! / 뒤에서 Tab 자동완성 · ↑↓ / Ctrl+P 입력 히스토리
한 번에 실행 (입력창에서도 바로 동작 · 초안 유지)
  Ctrl+K     명령 팔레트 (모든 기능을 검색하고 Enter로 실행)
  Ctrl+O     선택한 세션의 원래 pane으로 바로 이동 (팝업 없이 1-step 이동)
  Ctrl+N     세션 초대 (Space/a 다중 선택 일괄 초대 · Enter 개별 별칭 초대 · n 새 세션 실행 · Codex c 복사 / g 이동)
  Ctrl+L     관제탑 · 소속 세션 목록 (Enter 전환 · g pane 이동 · d 삭제)
  Ctrl+D     상세 패널(답변·대기열·미리보기) 접기·펴기 (접으면 활동 로그가 넓어짐 · 입력창의 앞 글자 지우기는 Delete 키)
  Esc        입력창 ↔ 세션 목록 전환 (세션 목록에서는 아래 한 글자 키를 바로 누름)
슬래시 명령  입력창에 /명령 + Enter (세션에 /명령을 그대로 보내려면 !별칭 /명령)
  /go [별칭] 원래 pane 바로 이동 · /attention 주의 세션 우선 이동 · /export [reply|report|log] [파일] 마크다운 내보내기
  /run       [프리셋] [변수=값...] 워크플로우·세션 세트 프리셋 실행 (제안 확인 후 등록)
  /invite    초대 · /launch [서비스] 새 세션 실행 · /resume [별칭] 대화 재개 · /restart [별칭] CLI 재시작
  /rename    [기존] [새별칭] 이름 변경 · /role [세션] [역할] 역할 태그 설정 · /sort [created|tmux|project|recent|manual] 세션 정렬 · /refresh 상태 갱신·종료된 세션 정리 · /list 목록
  /pause     자동화 일시정지·재개 · /share 공유 · /main 메인 고르기(메인 없는 탑) · /timing 시점 · /exclude [별칭] 제외 · /main-read [on|off] 메인 답변 읽기 · /auto-complete [on [초]|off] 유휴 자동 완료 · /relay [on|off|order|promote|reset] 자동 릴레이·승격
  /detail    상세 탭 전환 · /panel 상세 접기·펴기 · /notify 알림 설정 · /usage 남은 한도(c·a 켜기/끄기) · /diag 진단 · /proposal 메인 제안(부분 승인·수정) · /delete-tower 탑 삭제 · /help 도움말
세션 목록    ↑↓ / j·k / 1-9 선택 · A 주의 세션 우선 이동 · n 다음 새 응답 · Enter / g pane 이동 · Space / Esc 입력창
             s 정렬 전환 · K/J 수동 순서 이동 · i 초대 · l 새 세션 실행 · u 재개 · U 재시작 · r 이름 변경 · e 역할 설정 · R 상태 갱신·종료된 세션 정리 · w 목록 · x 제외/삭제 · p 일시정지 · a 공유 · t 시점 · v 진단 · ? 도움말
상세 패널    Tab 전환 · 1 답변 · 2 대기열 · 3 미리보기 · [ / ] 탭 순환 · g pane 이동 · Esc 입력
  답변       ↑↓ 고르기, c 복사, m 중계, y 작업 완료 확인, r 새로 고침
  대기열     o 기준 답변, b 최신 작업으로 이동, h 인계·보고 재요청, p 마지막 답변 승격, s 지금 보내기(확인 필요), e 고치기, x 취소, t 다시 보내기, a 받음 / n 안 받음, K/J 순서
  미리보기   r 새로 고침 (읽기 전용, 키를 보내지 않음)
활동 로그    PgUp / PgDn (끝에 닿으면 최신을 따라감)
tmux 팝업    어디서나 prefix+v (목록에서 t: 소속 관제탑으로 바로 이동, n: 새 관제탑)
종료         Ctrl+C (초안은 저장되고 다음에 복원)
이전 키 호환 Ctrl+G 뒤 g/i/x/w/d/t/m/p/a/v/?/k/j, F1–F9, Ctrl+S, Ctrl+Enter 도 계속 동작합니다.`

// RenderOnce loads the tower from the daemon and draws one frame (for `wmux ui --snapshot` and checks).
func RenderOnce(t *Tower) string {
	for _, cmd := range []tea.Cmd{loadSnapshot(t.backend), loadHistory(t.backend, t.towerID), t.loadUsage(false)} {
		t.Update(cmd())
	}
	if t.selected != "" {
		if msg := loadReplies(t.backend, t.towerID, t.selected)(); msg != nil {
			t.Update(msg)
		}
	}
	return t.Render()
}

func (t *Tower) overlayLines() ([]string, int) {
	if t.overlay == overlayUsage {
		body := ansi.Hardwrap(t.usageText(), max(1, t.width-8), true)
		return strings.Split(body, "\n"), max(1, t.height-6)
	}
	if t.overlay == overlayAutoRelay {
		body := ansi.Hardwrap(t.autoRelayText(), max(1, t.width-8), true)
		return strings.Split(body, "\n"), max(1, t.height-6)
	}
	if t.overlay == overlayProposal {
		lines, _, _ := t.proposalRendered()
		return lines, max(1, t.height-8)
	}
	body := ansi.Strip(t.ruleReply.Content)
	lines := strings.Split(ansi.Hardwrap(body, max(1, t.width-12), true), "\n")
	return lines, max(1, t.height-10)
}

func (t *Tower) scrollText() string {
	lines, height := t.overlayLines()
	maxTop := max(0, len(lines)-height)
	top := min(t.scroll, maxTop)
	if t.proposalEditing() {
		top = maxTop
	}
	return strings.Join(lines[top:min(top+height, len(lines))], "\n")
}

// handoffCardLine is the session card's line for a handoff or report that is not moving (DC-61): which signal seems
// missing (a handoff to whom, or the final report), or that the agent stopped to ask the user, which is softer.
func handoffCardLine(s controller.SessionSummary) (string, color.Color) {
	switch {
	case s.MissedHandoff && s.MissedHandoffTo != "":
		return "   ⚠ 인계 누락? → " + s.MissedHandoffTo + " (대기열 h 재요청 · p 승격)", gold
	case s.MissedHandoff:
		return "   ⚠ 보고 누락? (대기열 h 재요청 · p 승격)", gold
	case s.HandoffAsking:
		return "   ? 응답 대기 — 사용자에게 묻고 멈춤 (pane에서 답하면 이어서 진행)", cyan
	}
	return "", nil
}
