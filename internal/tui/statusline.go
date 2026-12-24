package tui

import (
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/providers"
)

// Turning the limits of each session on and off in /usage (DC-67, docs/usage-limits/DESIGN.md 3). They come from a
// status line in the user's settings of the CLI, so the tower always shows what it changes and asks first.

type StatusLineState string

const (
	StatusLineOff     StatusLineState = "off"     // no status line: wmux can be registered
	StatusLineOn      StatusLineState = "on"      // registered by wmux: it can be taken out
	StatusLineTaken   StatusLineState = "taken"   // the user's own, which wmux leaves alone
	StatusLineLinked  StatusLineState = "linked"  // the user's own, and it passes its input to wmux
	StatusLineBlocked StatusLineState = "blocked" // nothing can be done now; Detail says why
)

// StatusLine is how the settings of a CLI stand.
type StatusLine struct {
	State  StatusLineState
	Path   string // the settings file
	Detail string // why nothing can be changed here, or what the user can do instead
}

// StatusLineSetting changes the status line of one CLI. Turning on and off check the file again, so a change made
// after Look is not overwritten.
type StatusLineSetting interface {
	Look() StatusLine
	TurnOn() error
	TurnOff() error
}

// statusLineKeys are the keys of /usage.
var statusLineKeys = []struct{ key, provider, shown string }{
	{"c", "claude", "Claude 화면 아래에 `남은 한도  5h 39% · 주 92%` 같은 줄이 보입니다."},
	{"a", "antigravity", "Antigravity의 기본 상태줄은 그대로 보입니다."},
}

type statusLinesMsg map[string]StatusLine

// statusLineAsk is the change waiting for `y`.
type statusLineAsk struct {
	provider string
	line     StatusLine
}

type statusLineDoneMsg struct {
	statusLineAsk // how it stands now
	notice        string
	err           error
}

func (t *Tower) lookStatusLines() tea.Cmd {
	if len(t.StatusLines) == 0 {
		return nil
	}
	settings := t.StatusLines
	return func() tea.Msg {
		out := statusLinesMsg{}
		for provider, s := range settings {
			out[provider] = s.Look()
		}
		return out
	}
}

func (t *Tower) setStatusLine(provider string, line StatusLine) {
	next := maps.Clone(t.statusLines)
	if next == nil {
		next = map[string]StatusLine{}
	}
	next[provider] = line
	t.statusLines = next
}

// askStatusLine reads the settings again before it asks: they may have changed since /usage was opened.
func (t *Tower) askStatusLine(key string) tea.Cmd {
	for _, k := range statusLineKeys {
		if setting := t.StatusLines[k.provider]; k.key == key && setting != nil {
			t.statusLineNote, t.statusLineErr = "", false
			return func() tea.Msg { return statusLineAsk{k.provider, setting.Look()} }
		}
	}
	return nil
}

func (t *Tower) onStatusLineAsk(msg statusLineAsk) {
	t.setStatusLine(msg.provider, msg.line)
	if t.overlay == overlayUsage { // the user may have closed it meanwhile
		t.lineAsk, t.overlay = &msg, overlayStatusLine
	}
}

func (t *Tower) statusLineKey(s string) tea.Cmd {
	ask := t.lineAsk
	if ask == nil {
		t.overlay = overlayUsage
		return nil
	}
	switch s {
	case "esc", "q", "n":
		t.lineAsk, t.overlay = nil, overlayUsage
	case "y":
		setting, name := t.StatusLines[ask.provider], providerLabel(ask.provider)
		change, notice := setting.TurnOn, name+"의 세션별 한도를 켰습니다. 세션이 다음 답을 받으면 보입니다."
		switch ask.line.State {
		case StatusLineOff:
		case StatusLineOn:
			change, notice = setting.TurnOff, name+"의 세션별 한도를 껐습니다."
		default:
			return nil
		}
		t.lineAsk, t.overlay = nil, overlayUsage
		return func() tea.Msg {
			err := change()
			return statusLineDoneMsg{statusLineAsk{ask.provider, setting.Look()}, notice, err}
		}
	}
	return nil
}

func (t *Tower) onStatusLineDone(msg statusLineDoneMsg) tea.Cmd {
	t.setStatusLine(msg.provider, msg.line)
	t.statusLineNote, t.statusLineErr = msg.notice, false
	if msg.err != nil {
		t.statusLineNote, t.statusLineErr = providerLabel(msg.provider)+" 설정을 바꾸지 못했습니다: "+msg.err.Error(), true
	}
	if t.overlay != overlayUsage && t.overlay != overlayStatusLine {
		t.setNotice(t.statusLineNote, t.statusLineErr) // /usage was closed meanwhile
	}
	return t.loadUsage(true)
}

func (t *Tower) statusLineView() string {
	ask := t.lineAsk
	if ask == nil {
		return ""
	}
	name, shown := providerLabel(ask.provider), ""
	for _, k := range statusLineKeys {
		if k.provider == ask.provider {
			shown = k.shown
		}
	}
	var lines []string
	keys := "y 켜기  ·  Esc/n 취소"
	switch ask.line.State {
	case StatusLineOff:
		lines = []string{name + "의 세션별 남은 한도를 켤까요?", "",
			"• " + ask.line.Path + "에 상태줄(statusLine) 항목을 추가합니다. 다른 설정은 그대로 둡니다.",
			"• " + shown,
			"• 세션이 다음 답을 받으면 값이 보입니다. 열려 있던 세션은 다시 열어야 할 수 있습니다."}
	case StatusLineOn:
		keys = "y 끄기  ·  Esc/n 취소"
		lines = []string{name + "의 세션별 남은 한도를 끌까요?", "",
			"• " + ask.line.Path + "에서 wmux가 등록한 상태줄만 뺍니다. 다른 설정은 그대로 둡니다.",
			"• 받아 둔 " + name + " 세션의 한도 값도 지웁니다."}
	default:
		keys = "Esc 돌아가기"
		lines = []string{map[StatusLineState]string{
			StatusLineTaken:  "이미 쓰고 계신 상태줄이 있어 바꾸지 않습니다.",
			StatusLineLinked: "쓰고 계신 상태줄에서 이미 한도를 받고 있습니다. wmux가 등록한 것이 아니어서 여기서 끄지 않습니다.",
		}[ask.line.State]}
		if lines[0] == "" {
			lines[0] = name + "의 세션별 남은 한도를 지금은 바꿀 수 없습니다."
		}
		lines = append(lines, "", ask.line.Path, "", ask.line.Detail)
	}
	body := ansi.Wrap(strings.Join(lines, "\n"), max(10, t.width-8), "")
	return t.overlayPanel("세션별 남은 한도  ·  "+name, body+"\n\n"+dim(keys))
}

// usageWithKeys says how to turn the limits on here instead of the command the daemon names.
func (t *Tower) usageWithKeys() []UsageStatus {
	list := slices.Clone(t.usage)
	for i := range list {
		u := &list[i]
		for _, k := range statusLineKeys {
			if k.provider != u.Provider || t.StatusLines[k.provider] == nil {
				continue
			}
			hint := ""
			switch t.statusLines[k.provider].State {
			case StatusLineOff:
				hint = k.key + "를 눌러 켜기"
			case StatusLineTaken:
				hint = "쓰고 계신 상태줄이 있습니다 · " + k.key + "를 눌러 연결 방법 보기"
			}
			if hint == "" {
				continue
			}
			if u.State == providers.UsageOff {
				u.Detail = hint
			}
			if u.SessionHint != "" {
				u.SessionHint = hint
			}
		}
	}
	return list
}

// statusLineFooter is what the keys do now, and how the last change went.
func (t *Tower) statusLineFooter() string {
	var keys []string
	for _, k := range statusLineKeys {
		if t.StatusLines[k.provider] == nil {
			continue
		}
		do := "켜기·끄기"
		switch t.statusLines[k.provider].State {
		case StatusLineOff:
			do = "켜기"
		case StatusLineOn:
			do = "끄기"
		case StatusLineTaken, StatusLineLinked, StatusLineBlocked:
			do = "설정 보기"
		}
		keys = append(keys, k.key+" "+providerLabel(k.provider)+" "+do)
	}
	if len(keys) == 0 {
		return ""
	}
	out := "\n" + dim("세션별 한도  "+strings.Join(keys, " · "))
	if t.statusLineNote != "" {
		color := green
		if t.statusLineErr {
			color = red
		}
		out = "\n" + lipgloss.NewStyle().Foreground(color).Render(t.statusLineNote) + out
	}
	return out
}
