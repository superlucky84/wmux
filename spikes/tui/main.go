package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type tickMsg time.Time

type agent struct {
	id, tower                            string
	alias, provider, state, task, detail string
}

type model struct {
	input                   textarea.Model
	width, height, selected int
	ticks, mainIndex        int
	listFocus, help, paused bool
	sharing                 bool
	agents                  []agent
	entries                 []string
	history                 historyViewport
	picker                  sessionPicker
	pickerOnce              bool
	pickerIntent            *pickerIntent
}

var (
	accent = lipgloss.Color("#A6A0FF")
	muted  = lipgloss.Color("#8994A7")
	text   = lipgloss.Color("#E4E9F2")
	green  = lipgloss.Color("#8BD5B0")
	gold   = lipgloss.Color("#EBCB8B")
	border = lipgloss.Color("#384355")
)

func main() {
	snapshot := flag.Bool("snapshot", false, "화면을 출력하고 종료합니다")
	width := flag.Int("width", 110, "스냅샷 너비")
	height := flag.Int("height", 34, "스냅샷 높이")
	picker := flag.Bool("picker", false, "관제탑별 목록 레이어에서 시작합니다 (데모)")
	pickerResult := flag.String("picker-result", "", "팝업 실증: 선택/취소 결과를 새 전용 파일에 기록하고 종료합니다")
	flag.Parse()
	if *pickerResult != "" && *snapshot {
		fmt.Fprintln(os.Stderr, "picker-result는 snapshot과 함께 사용할 수 없습니다")
		os.Exit(2)
	}
	m := newModel(*width, *height)
	m.pickerOnce = *pickerResult != ""
	if *picker || m.pickerOnce {
		m.openPicker()
	}
	if *snapshot {
		fmt.Println(m.render())
		return
	}
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if m.pickerOnce {
		if err := writePickerIntent(*pickerResult, m.pickerIntent); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}

func newModel(width, height int) *model {
	input := textarea.New()
	input.Placeholder = "!A 작업이 끝나면 테스트를 작성해줘"
	input.Prompt = "› "
	input.ShowLineNumbers = false
	input.CharLimit = 0
	// Keep the viewport small without the legacy 99-line editing limit.
	input.MaxHeight = 0
	input.SetVirtualCursor(false)
	input.Focus()
	m := &model{
		input: input,
		agents: []agent{
			{id: "auth-claude", tower: "auth", alias: "A", provider: "Claude", state: "진행 중", task: "로그인 기능 구현", detail: "api · feature/auth"},
			{id: "auth-codex", tower: "auth", alias: "B", provider: "Codex", state: "확인 대기", task: "테스트 실행 권한 요청", detail: "api · test/auth"},
			{id: "research-agy", tower: "research", alias: "C", provider: "Antigravity", state: "완료", task: "의존성 조사", detail: "web · main"},
		},
		picker: newSessionPicker(),
		entries: []string{
			"관제  ·  화면 실증 모드입니다. 실제 에이전트에 연결하지 않습니다.",
			"A  ·  로그인 기능을 구현하고 있습니다. 다음 작업은 아직 등록하지 않았습니다.",
			"B  ·  테스트 실행 권한 확인을 기다리고 있습니다.",
			"C  ·  의존성 조사 결과를 정리했습니다.",
			"관제  ·  한글·여러 줄·붙여넣기를 입력해 보세요. F5 또는 Ctrl+S로 전달 내용을 미리 봅니다.",
		},
	}
	m.resize(width, height)
	return m
}

func nextTick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *model) Init() tea.Cmd { return tea.Batch(textarea.Blink, nextTick()) }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.resize(msg.Width, msg.Height)
		return m, nil
	case tickMsg:
		m.ticks++
		if m.ticks%8 == 0 {
			m.appendEntry(fmt.Sprintf("관제  ·  데모 상태 갱신 #%d. 입력 내용과 읽던 위치를 유지합니다.", m.ticks/8))
		}
		return m, nextTick()
	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			if m.pickerOnce {
				m.pickerIntent = &pickerIntent{Version: 1, Kind: "cancel"}
			}
			return m, tea.Quit
		}
		if m.picker.open {
			return m, m.updatePicker(msg)
		}
		if isSubmitKey(msg) {
			if value := strings.TrimSpace(m.input.Value()); value != "" {
				m.appendEntry("사용자  ·  " + value)
				m.appendEntry("관제  ·  입력 미리보기입니다. 실제 세션으로 전송하지 않았습니다.")
				m.input.Reset()
			}
			return m, nil
		}
		switch msg.String() {
		case "tab", "shift+tab":
			m.listFocus = !m.listFocus
			if m.listFocus {
				m.input.Blur()
				return m, nil
			}
			return m, m.input.Focus()
		case "f1":
			m.help = !m.help
			return m, nil
		case "f2":
			m.mainIndex = (m.mainIndex + 1) % 3
			return m, nil
		case "f3":
			m.openPicker()
			return m, nil
		case "f4":
			m.paused = !m.paused
			return m, nil
		case "f6":
			m.sharing = !m.sharing
			return m, nil
		case "pgup":
			m.scrollHistory(-1)
			return m, nil
		case "pgdown":
			m.scrollHistory(1)
			return m, nil
		}
		if m.listFocus {
			switch msg.String() {
			case "up", "k":
				m.selected = (m.selected + len(m.agents) - 1) % len(m.agents)
			case "down", "j":
				m.selected = (m.selected + 1) % len(m.agents)
			}
			return m, nil
		}
	case tea.PasteMsg:
		if m.picker.open {
			if m.picker.searching {
				m.picker.query += strings.Join(strings.Fields(msg.Content), " ")
				m.pickerFirst()
			}
			return m, nil
		}
	}
	if m.listFocus || m.picker.open {
		return m, nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func isSubmitKey(key tea.KeyPressMsg) bool {
	if key.Mod == 0 && key.Code == tea.KeyF5 {
		return true
	}
	if key.Mod != tea.ModCtrl {
		return false
	}
	if key.Code == tea.KeyEnter || key.Code == 's' || key.Code == 'S' {
		return true
	}
	if key.BaseCode != 0 {
		return key.BaseCode == 's' || key.BaseCode == 'S'
	}
	// Korean two-set input can report the S key as a Korean consonant.
	return key.Code == 'ㄴ' || key.Code == 'ᄂ'
}

func (m *model) appendEntry(entry string) {
	m.entries = append(m.entries, entry)
	m.history.appendEntry(len(m.entries)-1, entry)
}

func (m *model) resize(width, height int) {
	m.width, m.height = max(1, width), max(1, height)
	if m.width >= 36 {
		m.history.reflow(m.conversationPanelWidth()-4, m.entries)
	}
	focused := m.input.Focused()
	m.input.Focus()
	m.input.SetWidth(max(8, width-10))
	m.input.SetHeight(max(2, min(4, height-16)))
	// Refresh wrapped viewport content before positioning its scroll offset.
	// Textarea skips Update while blurred, so restore the original focus after it.
	m.input, _ = m.input.Update(nil)
	if !focused {
		m.input.Blur()
	}
}

func (m *model) View() tea.View {
	content, cursor := m.renderFrame()
	v := tea.NewView(content)
	v.Cursor = cursor
	v.AltScreen = true
	v.KeyboardEnhancements.ReportAlternateKeys = true
	return v
}

func (m *model) render() string {
	content, _ := m.renderFrame()
	return content
}

func (m *model) conversationPanelWidth() int {
	if m.width >= 96 {
		return m.width - 4 - 29
	}
	return m.width - 4
}

type frameLayout struct {
	heading                 string
	pageStyle               lipgloss.Style
	bodyHeight, inputHeight int
}

func (m *model) layout() frameLayout {
	w := m.width - 4
	title := lipgloss.NewStyle().Foreground(accent).Bold(true).Render("wmux")
	tag := dim("  YOUR AGENT CONTROL ROOM")
	mainName := []string{"Codex", "Claude", "Antigravity"}[m.mainIndex]
	share, automation := "공유 OFF", "자동화 실행"
	if m.sharing {
		share = "공유 ON · A ↔ B"
	}
	if m.paused {
		automation = "자동화 일시정지"
	}
	header := title + tag + "\n" + dim("화면 실증 · 실제 에이전트 미연결")
	statusText := "메인 " + mainName + "   ·   " + share + "   ·   " + automation
	if w < 64 {
		compactShare, compactAutomation := "공유끔", "실행"
		if m.sharing {
			compactShare = "공유켬"
		}
		if m.paused {
			compactAutomation = "정지"
		}
		statusText = fmt.Sprintf("메인 %s · %s · %s", mainName, compactShare, compactAutomation)
	}
	status := lipgloss.NewStyle().Foreground(text).Render(statusText)
	if m.width < 96 {
		a := m.agents[m.selected]
		status += "\n" + dim(fmt.Sprintf("선택 %s · %s · %s", a.alias, a.provider, a.state))
	}
	status = lipgloss.NewStyle().MaxWidth(w).Render(status)
	heading := lipgloss.JoinVertical(lipgloss.Left, header, "", status, "")
	pageStyle := lipgloss.NewStyle().Padding(1, 2).MaxWidth(m.width).MaxHeight(m.height)
	inputHeight := m.input.Height() + 3 // title, textarea, and two borders
	bodyHeight := max(3, m.height-pageStyle.GetVerticalFrameSize()-lipgloss.Height(heading)-inputHeight-1)
	return frameLayout{heading: heading, pageStyle: pageStyle, bodyHeight: bodyHeight, inputHeight: inputHeight}
}

func (m *model) scrollHistory(direction int) {
	if m.width >= 36 && m.height >= 17 {
		m.history.scroll(max(1, m.layout().bodyHeight-3), direction)
	}
}

func (m *model) renderFrame() (string, *tea.Cursor) {
	if m.width < 36 || m.height < 17 {
		return lipgloss.NewStyle().MaxWidth(m.width).MaxHeight(m.height).Render("wmux · 창을 조금 넓혀 주세요.\n작성 중인 입력은 보존됩니다.\nCtrl+C 종료"), nil
	}
	if m.picker.open {
		return m.renderPicker(), nil
	}
	w := m.width - 4
	layout := m.layout()
	pageStyle := layout.pageStyle
	body := panel(m.conversationPanelWidth(), layout.bodyHeight, "관제 대화", m.conversation(max(1, layout.bodyHeight-3)), false)
	if m.width >= 96 {
		body = lipgloss.JoinHorizontal(lipgloss.Top, panel(27, layout.bodyHeight, "세션  3", m.sessionList(23), m.listFocus), "  ", body)
	}
	beforeInput := lipgloss.JoinVertical(lipgloss.Left, layout.heading, body)
	inputTitle := "메시지 작성  ·  F5 미리보기 / Enter 줄바꿈"
	input := panel(w, layout.inputHeight, inputTitle, m.input.View(), !m.listFocus)
	foot := dim(fmt.Sprintf("Tab 포커스  F1 도움말  F2 메인  F3 목록  F4 자동화  F6 공유  PgUp/PgDn 기록  ·  %ds", m.ticks))
	if m.help {
		foot = dim("F5 또는 Ctrl+S 미리보기 · Enter 줄바꿈 · Tab 포커스 · 목록 ↑↓ · PgUp/PgDn 기록 · Ctrl+C 종료")
	}
	foot = lipgloss.NewStyle().MaxWidth(w).Render(foot)
	page := lipgloss.JoinVertical(lipgloss.Left, beforeInput, input, foot)
	var cursor *tea.Cursor
	if !m.listFocus {
		cursor = m.input.Cursor()
		if cursor != nil {
			style := panelStyle(w, layout.inputHeight, true)
			cursor.X += pageStyle.GetPaddingLeft() + style.GetBorderLeftSize() + style.GetPaddingLeft()
			cursor.Y += pageStyle.GetPaddingTop() + lipgloss.Height(beforeInput) + style.GetBorderTopSize() + style.GetPaddingTop() + 1
			if cursor.X < 0 || cursor.X >= m.width || cursor.Y < 0 || cursor.Y >= m.height {
				cursor = nil
			}
		}
	}
	return pageStyle.Render(page), cursor
}

func (m *model) sessionList(width int) string {
	var rows []string
	for i, a := range m.agents {
		marker := "  "
		color := muted
		if i == m.selected {
			marker, color = "› ", accent
		}
		stateColor := green
		if a.state == "확인 대기" {
			stateColor = gold
		}
		label := lipgloss.NewStyle().Foreground(color).Bold(i == m.selected).Render(marker + a.alias + "  " + a.provider)
		state := lipgloss.NewStyle().Foreground(stateColor).Render("   ● " + a.state)
		rows = append(rows, label+"\n"+state+"\n"+dim("   "+a.task)+"\n"+dim("   "+a.detail))
	}
	return lipgloss.NewStyle().Width(width).Render(strings.Join(rows, "\n\n"))
}

func (m *model) conversation(height int) string {
	rows := m.history.visible(height)
	lines := make([]string, 0, len(rows))
	style := lipgloss.NewStyle().Foreground(text)
	for _, row := range rows {
		lines = append(lines, style.Render(row.text))
	}
	return lipgloss.NewStyle().Width(m.history.width).Render(strings.Join(lines, "\n"))
}

func panelStyle(width, height int, focused bool) lipgloss.Style {
	color := border
	if focused {
		color = accent
	}
	return lipgloss.NewStyle().Width(width).Height(height).
		Border(lipgloss.RoundedBorder()).BorderForeground(color).
		Padding(0, 1)
}

func panel(width, height int, title, content string, focused bool) string {
	label := lipgloss.NewStyle().Foreground(muted).Render(ansi.Truncate(title, max(1, width-4), "…"))
	if height > 3 {
		content = lipgloss.NewStyle().MaxHeight(height - 3).Render(content)
		label += "\n" + content
	}
	return panelStyle(width, height, focused).Render(label)
}

func dim(s string) string { return lipgloss.NewStyle().Foreground(muted).Render(s) }
