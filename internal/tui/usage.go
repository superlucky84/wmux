package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/superlucky84/wmux/internal/providers"
)

// Account usage limits (docs/usage-limits/DESIGN.md): at the right of the heading, and /usage for the detail.
// Every number is what is left, whichever way the provider counts.

const (
	usagePollEvery  = 30 * time.Second // the daemon answers from its cache; it decides when to read again
	usageHeaderAge  = 30 * time.Minute // an older reading is left out of the heading (still in /usage, with its age)
	usageLow        = 20.0
	usageAlmostGone = 5.0
)

// UsageStatus mirrors daemon.UsageStatus without importing the daemon.
type UsageStatus struct {
	Provider   string                  `json:"provider"`
	State      providers.UsageState    `json:"state"`
	Detail     string                  `json:"detail,omitempty"`
	Windows    []providers.LimitWindow `json:"windows,omitempty"`
	ReadAt     *time.Time              `json:"read_at,omitempty"`
	Refreshing bool                    `json:"refreshing,omitempty"`
}

type usageMsg struct {
	list []UsageStatus
	err  error
}

// loadUsage asks for the limits. fresh (the user looks at them) accepts only a recent reading.
func (t *Tower) loadUsage(fresh bool) tea.Cmd {
	t.usageAsked, t.usageWaiting = nowFunc(), true
	b := t.backend
	return func() tea.Msg {
		var list []UsageStatus
		err := call(b, 10*time.Second, "usage.get", map[string]any{"fresh": fresh}, &list)
		return usageMsg{list, err}
	}
}

// pollUsage asks again when it is time, and soon while a reading is on its way.
func (t *Tower) pollUsage() tea.Cmd {
	if t.usageWaiting {
		return nil
	}
	if !t.usageRefreshing() && nowFunc().Sub(t.usageAsked) < usagePollEvery {
		return nil
	}
	return t.loadUsage(false)
}

func (t *Tower) usageRefreshing() bool {
	for _, u := range t.usage {
		if u.Refreshing {
			return true
		}
	}
	return false
}

func (t *Tower) onUsage(msg usageMsg) {
	t.usageWaiting, t.usageErr = false, ""
	if msg.err != nil {
		t.usageErr = msg.err.Error()
		return
	}
	t.usage = msg.list
}

// currentWindows leaves out windows that started again after the reading: their number is about the old window.
func currentWindows(u UsageStatus, now time.Time) []providers.LimitWindow {
	var out []providers.LimitWindow
	for _, w := range u.Windows {
		if w.ResetsAt == nil || w.ResetsAt.After(now) {
			out = append(out, w)
		}
	}
	return out
}

// tightest returns the windows of the model group with the least left, and that least percentage.
func tightest(windows []providers.LimitWindow) (group []providers.LimitWindow, least float64) {
	least = math.Inf(1)
	name := ""
	for _, w := range windows {
		if w.Remaining < least {
			least, name = w.Remaining, w.Group
		}
	}
	for _, w := range windows {
		if w.Group == name {
			group = append(group, w)
		}
	}
	return group, least
}

func usagePercent(remaining float64) string {
	if remaining > 0 && remaining < 1 {
		return "1% 미만"
	}
	return fmt.Sprintf("%d%%", int(math.Floor(remaining)))
}

func usageWindowLabel(window string) string {
	switch window {
	case providers.WindowFiveHours:
		return "5시간"
	case providers.WindowWeekly:
		return "주간"
	}
	return window
}

func usageMark(remaining float64) string {
	if remaining < usageLow {
		return "⚠"
	}
	return ""
}

func usageStyle(remaining float64) lipgloss.Style {
	st := lipgloss.NewStyle().Foreground(keyText)
	switch {
	case remaining < usageAlmostGone:
		return st.Foreground(red).Bold(true)
	case remaining < usageLow:
		return st.Foreground(gold).Bold(true)
	}
	return st
}

// usageForms are the limits for the heading, the fullest first: every window, the tightest per provider, only the low
// ones.
func (t *Tower) usageForms() []string {
	now := nowFunc()
	var full, short, low []string
	for _, u := range t.usage {
		if u.ReadAt == nil || now.Sub(*u.ReadAt) > usageHeaderAge {
			continue
		}
		group, least := tightest(currentWindows(u, now))
		if len(group) == 0 {
			continue
		}
		label := lipgloss.NewStyle().Foreground(providerColor(u.Provider)).Render(providerLabel(u.Provider))
		var parts []string
		for _, w := range group {
			name := map[string]string{providers.WindowFiveHours: "5h", providers.WindowWeekly: "주"}[w.Window]
			if name == "" {
				name = w.Window
			}
			parts = append(parts, dim(name+" ")+usageStyle(w.Remaining).Render(usageMark(w.Remaining)+usagePercent(w.Remaining)))
		}
		full = append(full, label+" "+strings.Join(parts, dim(" · ")))
		one := label + " " + usageStyle(least).Render(usageMark(least)+usagePercent(least))
		short = append(short, one)
		if least < usageLow {
			low = append(low, one)
		}
	}
	var forms []string
	for _, list := range [][]string{full, short, low} {
		if len(list) > 0 {
			forms = append(forms, dim("남은 한도  ")+strings.Join(list, "  "))
		}
	}
	return forms
}

// placeUsage puts the limits at the free right end of one of the heading lines: the fullest form that fits, on the
// first line that has room for it. It never takes room from what the heading already shows.
func (t *Tower) placeUsage(width int, lines ...*string) {
	for _, form := range t.usageForms() {
		for _, line := range lines {
			if gap := width - lipgloss.Width(*line) - lipgloss.Width(form); gap >= 3 {
				*line += strings.Repeat(" ", gap) + form
				return
			}
		}
	}
}

func usageBar(remaining float64) string {
	const cells = 20
	filled := int(math.Round(remaining / 100 * cells))
	if remaining > 0 && filled == 0 {
		filled = 1
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", cells-filled)
}

func usageReset(at *time.Time, now time.Time) string {
	if at == nil {
		return ""
	}
	if !at.After(now) {
		return "초기화 시각 지남"
	}
	local := at.Local()
	stamp := local.Format("15:04")
	if local.Format("2006-01-02") != now.Local().Format("2006-01-02") {
		stamp = local.Format("01-02 15:04")
	}
	left := at.Sub(now)
	in := fmt.Sprintf("%d분 뒤", int(left/time.Minute))
	switch {
	case left < time.Minute:
		in = "곧"
	case left >= 24*time.Hour:
		in = fmt.Sprintf("%d일 %d시간 뒤", int(left/(24*time.Hour)), int(left%(24*time.Hour)/time.Hour))
	case left >= time.Hour:
		in = fmt.Sprintf("%d시간 %d분 뒤", int(left/time.Hour), int(left%time.Hour/time.Minute))
	}
	return stamp + " 초기화 (" + in + ")"
}

func usageStateLabel(state providers.UsageState) string {
	switch state {
	case providers.UsagePending:
		return "읽는 중…"
	case providers.UsageNotInstalled:
		return "설치되지 않음"
	case providers.UsageLoggedOut:
		return "로그인 필요"
	case providers.UsageUnsupported:
		return "지원하지 않음"
	case providers.UsageFailed:
		return "읽지 못함"
	case providers.UsageOff:
		return "꺼져 있음"
	case providers.UsageWaiting:
		return "아직 받은 값 없음"
	}
	return ""
}

// UsageText is the detail shown by /usage and `wmux usage`; plain leaves out colors.
func UsageText(list []UsageStatus, now time.Time, plain bool) string {
	paint := func(st lipgloss.Style, s string) string {
		if plain {
			return s
		}
		return st.Render(s)
	}
	faint := lipgloss.NewStyle().Foreground(muted)
	pad := func(s string, width int) string { return s + strings.Repeat(" ", max(0, width-lipgloss.Width(s))) }
	var b strings.Builder
	for i, u := range list {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(paint(lipgloss.NewStyle().Foreground(providerColor(u.Provider)).Bold(true), pad(providerLabel(u.Provider), 13)))
		var notes []string
		if label := usageStateLabel(u.State); label != "" {
			if u.State == providers.UsageFailed && len(u.Windows) > 0 {
				label += "(아래는 이전 값)"
			}
			notes = append(notes, label)
		}
		if u.Detail != "" {
			notes = append(notes, u.Detail)
		}
		if u.State == providers.UsageOK && u.Provider != "claude" {
			// Asked by the daemon, not by a session: a session that signed in earlier may be on another account.
			notes = append(notes, "지금 로그인된 계정")
		}
		if u.ReadAt != nil {
			notes = append(notes, relativeAge(u.ReadAt.Format(time.RFC3339Nano), now)+" 읽음")
		}
		if u.Refreshing && u.State != providers.UsagePending {
			notes = append(notes, "다시 읽는 중…")
		}
		b.WriteString(paint(faint, strings.Join(notes, " · ")) + "\n")
		group := ""
		for _, w := range u.Windows {
			if w.Group != group {
				group = w.Group
				b.WriteString("  " + group + "\n")
			}
			reset := usageReset(w.ResetsAt, now)
			if w.ResetsAt != nil && !w.ResetsAt.After(now) {
				next := "다시 읽으면 새 값이 보입니다"
				if u.Provider == "claude" {
					next = "다음 답을 받으면 새 값이 보입니다"
				}
				b.WriteString("  " + pad(usageWindowLabel(w.Window), 6) + paint(faint, "  "+reset+" · "+next) + "\n")
				continue
			}
			value := usageMark(w.Remaining) + usagePercent(w.Remaining)
			if reset != "" {
				value = pad(value, 8)
			}
			b.WriteString("  " + pad(usageWindowLabel(w.Window), 6) + "  " + paint(usageStyle(w.Remaining), usageBar(w.Remaining)+"  "+value) +
				paint(faint, reset) + "\n")
		}
	}
	return b.String()
}

func (t *Tower) usageText() string {
	if t.usageErr != "" && t.usage == nil {
		return lipgloss.NewStyle().Foreground(red).Render("읽지 못했습니다: " + t.usageErr)
	}
	if t.usage == nil {
		return dim("읽는 중…")
	}
	return UsageText(t.usage, nowFunc(), false) + "\n" + dim("남은 비율입니다 · r 다시 읽기 · 모델을 호출하지 않고 각 CLI가 알려 주는 값을 읽습니다")
}
