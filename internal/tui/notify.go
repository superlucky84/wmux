package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/store"
)

type notifyRow struct {
	key    string
	group  string
	title  string
	detail string
}

var notifyRows = []notifyRow{
	{key: "enabled", title: "전체 알림", detail: "모든 알림 켜기·끄기"},
	{key: "tmux", group: "알림 채널", title: "tmux 메시지", detail: "관제탑 tmux client display-message"},
	{key: "macos", title: "macOS 알림", detail: "wmux 앱 알림 (없으면 osascript) · 원문은 포함하지 않음"},
	{key: "waiting", group: "알림 사건", title: "질문 · 권한 · 조건 확인 대기", detail: "waiting_input · waiting_permission · 조건부 확인 필요"},
	{key: "response", title: "응답 종료", detail: "작업 응답 종료 · 완료 확인 대기"},
	{key: "report", title: "최종 보고 도착", detail: "wmux report --for 최종 보고 등록 시"},
	{key: "error", title: "오류", detail: "세션 오류 발생 시"},
	{key: "unknown", title: "전달 결과 불명", detail: "delivery_unknown 발생 시"},
}

type notifyForm struct {
	loading  bool
	loaded   bool
	saving   bool
	cursor   int
	settings store.NotifySettings
	status   string
	err      string
}

type notifyLoadedMsg struct {
	form     *notifyForm
	settings store.NotifySettings
	err      error
}

type notifySavedMsg struct {
	form     *notifyForm
	settings store.NotifySettings
	label    string
	err      error
}

func (t *Tower) openNotify() tea.Cmd {
	form := &notifyForm{loading: true}
	t.notify = form
	return t.loadNotifyCmd(form)
}

func (t *Tower) loadNotifyCmd(form *notifyForm) tea.Cmd {
	return func() tea.Msg {
		var s store.NotifySettings
		err := call(t.backend, 5*time.Second, "notify.get", struct{}{}, &s)
		return notifyLoadedMsg{form: form, settings: s, err: err}
	}
}

func (t *Tower) saveNotifyCmd(form *notifyForm, next store.NotifySettings, label string) tea.Cmd {
	return func() tea.Msg {
		var saved store.NotifySettings
		err := call(t.backend, 5*time.Second, "notify.set", next, &saved)
		return notifySavedMsg{form: form, settings: saved, label: label, err: err}
	}
}

func (t *Tower) quickNotifyCmd(action string, targets []string) tea.Cmd {
	return func() tea.Msg {
		var next store.NotifySettings
		if action == "reset" {
			next = store.DefaultNotifySettings()
		} else {
			var cur store.NotifySettings
			if err := call(t.backend, 5*time.Second, "notify.get", struct{}{}, &cur); err != nil {
				return doneMsg{notice: "알림 설정 조회", err: err}
			}
			var err error
			next, err = store.ApplyNotifyToggle(cur, action == "on", targets)
			if err != nil {
				return doneMsg{notice: "알림 설정 변경", err: err}
			}
		}
		var saved store.NotifySettings
		if err := call(t.backend, 5*time.Second, "notify.set", next, &saved); err != nil {
			return doneMsg{notice: "알림 설정 저장", err: err}
		}
		return doneMsg{notice: notifySummaryNotice(saved), clear: true}
	}
}

func notifySummaryNotice(s store.NotifySettings) string {
	onOff := func(v bool) string {
		if v {
			return "켬"
		}
		return "끔"
	}
	return fmt.Sprintf("알림 설정 저장 · 전체 %s · tmux %s · macOS %s · 사건 %d/%d",
		onOff(s.Enabled), onOff(s.Tmux), onOff(s.MacOS), len(s.Events), len(store.NotifyEventKinds))
}

func notifyRowEnabled(s store.NotifySettings, key string) bool {
	switch key {
	case "enabled":
		return s.Enabled
	case "tmux":
		return s.Tmux
	case "macos":
		return s.MacOS
	default:
		return slices.Contains(s.Events, key)
	}
}

func toggleNotifyRow(s store.NotifySettings, key string) (store.NotifySettings, bool) {
	on := !notifyRowEnabled(s, key)
	switch key {
	case "enabled":
		s.Enabled = on
	case "tmux":
		s.Tmux = on
	case "macos":
		s.MacOS = on
	default:
		next, err := store.ApplyNotifyToggle(s, on, []string{key})
		if err == nil {
			s = next
		}
	}
	return s, on
}

func (t *Tower) notifyKey(k tea.KeyPressMsg) tea.Cmd {
	f := t.notify
	if f == nil {
		return nil
	}
	s := commandKey(k)
	if s == "esc" || s == "q" {
		t.notify = nil
		return nil
	}
	if f.loading || f.saving {
		return nil
	}
	if !f.loaded {
		if s == "r" {
			f.loading, f.err, f.status = true, "", ""
			return t.loadNotifyCmd(f)
		}
		return nil
	}
	switch s {
	case "up", "k", "shift+tab":
		f.cursor = (f.cursor + len(notifyRows) - 1) % len(notifyRows)
		return nil
	case "down", "j", "tab":
		f.cursor = (f.cursor + 1) % len(notifyRows)
		return nil
	case " ", "space", "enter":
		row := notifyRows[f.cursor]
		next, on := toggleNotifyRow(f.settings, row.key)
		state := "끔"
		if on {
			state = "켬"
		}
		f.saving, f.err, f.status = true, "", ""
		return t.saveNotifyCmd(f, next, row.title+" → "+state)
	case "r":
		f.saving, f.err, f.status = true, "", ""
		return t.saveNotifyCmd(f, store.DefaultNotifySettings(), "기본값으로 복원했습니다")
	}
	return nil
}

func (t *Tower) notifyText() string {
	f := t.notify
	if f == nil {
		return ""
	}
	if f.loading {
		return dim("알림 설정을 불러오는 중…")
	}
	width := max(24, t.width-10)
	if !f.loaded {
		msg := f.err
		if msg == "" {
			msg = "알림 설정을 불러오지 못했습니다."
		}
		lines := []string{
			ansi.Truncate(lipgloss.NewStyle().Foreground(red).Render("✕ "+msg), width, "…"),
			"",
			ansi.Truncate(keyHint("r", "다시 불러오기", "Esc", "닫기"), width, "…"),
		}
		return strings.Join(lines, "\n")
	}
	compact := t.height < 26
	tight := t.height < 22
	appendSection := func(lines []string, line string) []string {
		if !tight {
			lines = append(lines, "")
		}
		return append(lines, ansi.Truncate(line, width, "…"))
	}
	var lines []string
	for i, row := range notifyRows {
		if row.group != "" {
			if !compact {
				lines = append(lines, "")
			}
			lines = append(lines, ansi.Truncate(lipgloss.NewStyle().Foreground(keyText).Bold(true).Render(row.group), width, "…"))
		}
		on := notifyRowEnabled(f.settings, row.key)
		badge := lipgloss.NewStyle().Foreground(muted).Render("[○ 끔]")
		if on {
			c := green
			if row.key != "enabled" && !f.settings.Enabled {
				c = muted
			}
			badge = lipgloss.NewStyle().Foreground(c).Bold(row.key == "enabled" || f.settings.Enabled).Render("[● 켬]")
		}
		prefix := "  "
		titleSt := lipgloss.NewStyle().Foreground(text)
		if row.key != "enabled" && !f.settings.Enabled {
			titleSt = lipgloss.NewStyle().Foreground(muted)
		}
		if i == f.cursor {
			prefix = lipgloss.NewStyle().Foreground(accent).Bold(true).Render("› ")
			titleSt = lipgloss.NewStyle().Foreground(accent).Bold(true)
		}
		line := prefix + badge + "  " + titleSt.Render(row.title) + "  " + dim(row.detail)
		lines = append(lines, ansi.Truncate(line, width, "…"))
	}
	if !f.settings.Enabled {
		lines = appendSection(lines, lipgloss.NewStyle().Foreground(gold).Render("▲ 전체 알림이 꺼져 있어 개별 알림이 울리지 않습니다."))
	} else if !f.settings.Tmux && !f.settings.MacOS {
		lines = appendSection(lines, lipgloss.NewStyle().Foreground(gold).Render("▲ 켜진 알림 채널이 없습니다. tmux 또는 macOS를 켜세요."))
	}
	if f.saving {
		lines = appendSection(lines, dim("설정을 저장하는 중…"))
	} else if f.err != "" {
		lines = appendSection(lines, lipgloss.NewStyle().Foreground(red).Render("✕ "+f.err))
	} else if f.status != "" {
		lines = appendSection(lines, lipgloss.NewStyle().Foreground(green).Render("● "+f.status))
	}
	lines = appendSection(lines, keyHint("↑↓", "이동", "Space/Enter", "켜기·끄기", "r", "기본값 복원", "Esc", "닫기"))
	return strings.Join(lines, "\n")
}
