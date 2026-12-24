package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/providers"
)

type fakeStatusLine struct {
	line    StatusLine
	fail    error
	on, off int
}

func (f *fakeStatusLine) Look() StatusLine { return f.line }
func (f *fakeStatusLine) TurnOn() error {
	f.on++
	if f.fail == nil {
		f.line.State = StatusLineOn
	}
	return f.fail
}
func (f *fakeStatusLine) TurnOff() error {
	f.off++
	if f.fail == nil {
		f.line.State = StatusLineOff
	}
	return f.fail
}

func openUsageWithKeys(t *testing.T, w, h int) (*Tower, *fakeBackend, *fakeStatusLine, *fakeStatusLine) {
	t.Helper()
	now := fixUsageClock(t)
	m, f := newTestTower(t, w, h)
	claude := &fakeStatusLine{line: StatusLine{State: StatusLineOff, Path: "/home/me/.claude/settings.json"}}
	agy := &fakeStatusLine{line: StatusLine{State: StatusLineOn, Path: "/home/me/.gemini/settings.json"}}
	m.StatusLines = map[string]StatusLineSetting{"claude": claude, "antigravity": agy}
	typeText(m, "/usage")
	key(m, tea.KeyEnter)
	m.usage = usageFixture(now)
	return m, f, claude, agy
}

func TestUsageTurnsSessionLimitsOnAndOff(t *testing.T) {
	m, f, claude, agy := openUsageWithKeys(t, 120, 34)
	screen := ansi.Strip(m.Render())
	for _, want := range []string{"꺼져 있음 · c를 눌러 켜기", "c Claude 켜기 · a Antigravity 끄기"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("missing %q in\n%s", want, screen)
		}
	}
	// It shows the file and asks; leaving changes nothing, and Enter is not a yes.
	letter(m, 'ㅊ') // c on the Korean layout
	screen = ansi.Strip(m.Render())
	if m.overlay != overlayStatusLine || !strings.Contains(screen, "/home/me/.claude/settings.json") || !strings.Contains(screen, "y 켜기") {
		t.Fatalf("no question:\n%s", screen)
	}
	key(m, tea.KeyEnter)
	if claude.on != 0 || m.overlay != overlayStatusLine {
		t.Fatal("Enter answered the question")
	}
	key(m, tea.KeyEscape)
	letter(m, 'y')
	if claude.on+claude.off+agy.on+agy.off != 0 || m.overlay != overlayUsage {
		t.Fatalf("changed without an answer, overlay %v", m.overlay)
	}
	asked := len(f.called("usage.get"))
	letter(m, 'c')
	letter(m, 'y')
	if claude.on != 1 || claude.off != 0 || m.overlay != overlayUsage || len(f.called("usage.get")) != asked+1 {
		t.Fatalf("%+v, overlay %v, %d reads", claude, m.overlay, len(f.called("usage.get"))-asked)
	}
	if text := ansi.Strip(m.usageText()); !strings.Contains(text, "Claude의 세션별 한도를 켰습니다") || !strings.Contains(text, "c Claude 끄기") {
		t.Fatalf("after turning on:\n%s", text)
	}
	letter(m, 'a')
	if screen = ansi.Strip(m.Render()); !strings.Contains(screen, "/home/me/.gemini/settings.json") || !strings.Contains(screen, "y 끄기") {
		t.Fatalf("no question:\n%s", screen)
	}
	letter(m, 'y')
	if agy.off != 1 || agy.on != 0 || !strings.Contains(ansi.Strip(m.usageText()), "a Antigravity 켜기") {
		t.Fatalf("%+v\n%s", agy, ansi.Strip(m.usageText()))
	}
	// What was said last time is gone when the screen opens again.
	key(m, tea.KeyEscape)
	typeText(m, "/usage")
	key(m, tea.KeyEnter)
	if strings.Contains(ansi.Strip(m.Render()), "껐습니다") {
		t.Fatal("an old result stayed")
	}
}

func TestUsageKeysNeverChangeAUsersOwnStatusLine(t *testing.T) {
	for state, want := range map[StatusLineState]string{StatusLineTaken: "이미 쓰고 계신 상태줄", StatusLineLinked: "이미 한도를 받고", StatusLineBlocked: "지금은 바꿀 수 없습니다"} {
		m, _, claude, _ := openUsageWithKeys(t, 80, 24)
		claude.line.State, claude.line.Detail = state, "이렇게 하세요" // changed since /usage was opened
		letter(m, 'c')
		screen := ansi.Strip(m.Render())
		if !strings.Contains(screen, want) || !strings.Contains(screen, "이렇게 하세요") || strings.Contains(screen, "y 켜기") {
			t.Errorf("%s:\n%s", state, screen)
		}
		letter(m, 'y')
		if claude.on+claude.off != 0 || m.overlay != overlayStatusLine {
			t.Errorf("%s: y did something", state)
		}
		key(m, tea.KeyEscape)
		if m.overlay != overlayUsage || !strings.Contains(ansi.Strip(m.usageText()), "c Claude 설정 보기") {
			t.Errorf("%s: %v\n%s", state, m.overlay, ansi.Strip(m.usageText()))
		}
	}
}

func TestUsageKeysReportAFailureAndStayQuietWhenClosed(t *testing.T) {
	m, _, claude, _ := openUsageWithKeys(t, 100, 30)
	claude.fail = errors.New("그사이 바뀌었습니다")
	letter(m, 'c')
	letter(m, 'y')
	if text := ansi.Strip(m.usageText()); !strings.Contains(text, "설정을 바꾸지 못했습니다: 그사이 바뀌었습니다") || !strings.Contains(text, "c Claude 켜기") {
		t.Fatalf("after a failure:\n%s", text)
	}
	// The settings answer after the user left: no question over something else.
	ask := m.askStatusLine("c")
	key(m, tea.KeyEscape)
	run(m, ask())
	if m.overlay != overlayNone {
		t.Fatalf("overlay %v", m.overlay)
	}
	// Without the settings (a check, or an older caller) the screen is as before.
	m.StatusLines, m.statusLines = nil, nil
	m.usage = []UsageStatus{{Provider: "claude", State: providers.UsageOff, Detail: "켜기: how"}}
	typeText(m, "/usage")
	key(m, tea.KeyEnter)
	letter(m, 'c')
	m.usage = []UsageStatus{{Provider: "claude", State: providers.UsageOff, Detail: "켜기: how"}}
	if text := ansi.Strip(m.usageText()); m.overlay != overlayUsage || !strings.Contains(text, "켜기: how") || strings.Contains(text, "세션별 한도  ") {
		t.Fatalf("overlay %v\n%s", m.overlay, text)
	}
}

func TestStatusLineQuestionFitsSmallScreens(t *testing.T) {
	for _, size := range [][2]int{{44, 24}, {80, 24}, {160, 40}} {
		m, _, claude, _ := openUsageWithKeys(t, size[0], size[1])
		for _, state := range []StatusLineState{StatusLineOff, StatusLineOn} {
			claude.line.State = state
			letter(m, 'c')
			screen := ansi.Strip(m.Render())
			if !strings.Contains(screen, "Esc/n 취소") || !strings.Contains(screen, "/home/me/.claude/settings.json") {
				t.Errorf("%v %s:\n%s", size, state, screen)
			}
			for _, line := range strings.Split(screen, "\n") {
				if ansi.StringWidth(line) > size[0] {
					t.Errorf("%v %s: a line is %d wide", size, state, ansi.StringWidth(line))
				}
			}
			key(m, tea.KeyEscape)
		}
	}
}
