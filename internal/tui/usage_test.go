package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/providers"
)

func usageFixture(now time.Time) []UsageStatus {
	at := func(d time.Duration) *time.Time { v := now.Add(d); return &v }
	return []UsageStatus{
		{Provider: "claude", State: providers.UsageOff, Detail: "켜기: how"},
		{Provider: "codex", State: providers.UsageOK, Accounts: []UsageAccount{{SignedIn: true, ReadAt: *at(-2 * time.Minute), Windows: []providers.LimitWindow{
			{Window: providers.WindowFiveHours, Remaining: 43.9, ResetsAt: at(90 * time.Minute)},
			{Window: providers.WindowWeekly, Remaining: 55, ResetsAt: at(71 * time.Hour)}}}}},
		{Provider: "antigravity", State: providers.UsageOK, Accounts: []UsageAccount{{SignedIn: true, ReadAt: *at(0), Windows: []providers.LimitWindow{
			{Group: "Gemini Models", Window: providers.WindowFiveHours, Remaining: 100, ResetsAt: at(5 * time.Hour)},
			{Group: "Gemini Models", Window: providers.WindowWeekly, Remaining: 11.2, ResetsAt: at(98 * time.Hour)},
			{Group: "Claude and GPT models", Window: providers.WindowFiveHours, Remaining: 100},
			{Group: "Claude and GPT models", Window: providers.WindowWeekly, Remaining: 100}}}}},
	}
}

func firstForm(m *Tower) string {
	line := ""
	m.placeUsage(100, &line)
	return strings.TrimLeft(line, " ")
}

func fixUsageClock(t *testing.T) time.Time {
	t.Helper()
	now := time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)
	old := nowFunc
	nowFunc = func() time.Time { return now }
	t.Cleanup(func() { nowFunc = old })
	return now
}

func TestHeadingShowsWhatIsLeftWithoutPushingTheRestOut(t *testing.T) {
	now := fixUsageClock(t)
	m, f := newTestTower(t, 150, 30)
	run(m, loadSnapshot(f)())
	seen := map[string]bool{}
	for w := 24; w <= 200; w++ {
		m.width = w
		m.usage = nil
		before := strings.Split(ansi.Strip(m.heading()), "\n")
		m.usage = usageFixture(now)
		after := strings.Split(ansi.Strip(m.heading()), "\n")
		if len(before) != len(after) {
			t.Fatalf("width %d: the heading grew from %d to %d lines", w, len(before), len(after))
		}
		shown := 0
		for i := range after {
			if !strings.HasPrefix(after[i], strings.TrimRight(before[i], " ")) {
				t.Fatalf("width %d: the limits changed what was there\n%q\n%q", w, before[i], after[i])
			}
			if lipgloss.Width(after[i]) > max(lipgloss.Width(before[i]), w-2) {
				t.Fatalf("width %d: line %d is %d wide", w, i, lipgloss.Width(after[i]))
			}
			if at := strings.Index(after[i], "남은 한도"); at >= 0 {
				seen[strings.TrimRight(after[i][at:], " ")] = true
				shown++
			}
		}
		if shown > 1 {
			t.Fatalf("width %d: shown %d times", w, shown)
		}
	}
	for _, want := range []string{
		"남은 한도  Codex 5h 43% · 주 55%  Antigravity 5h 100% · 주 ⚠11%",
		"남은 한도  Codex 43%  Antigravity ⚠11%",
		"남은 한도  Antigravity ⚠11%",
	} {
		if !seen[want] {
			t.Errorf("no width shows %q, got %v", want, seen)
		}
	}
	if len(seen) != 3 {
		t.Errorf("unexpected forms: %v", seen)
	}
}

// A paused tower fills the first line with what waits, and it is paused after every restart.
func TestHeadingUsesTheSecondLineWhilePaused(t *testing.T) {
	now := fixUsageClock(t)
	m, f := newTestTower(t, 122, 30)
	f.snap.Towers[0].AutomationPaused, f.snap.Towers[0].PausedReason = true, "restart"
	run(m, loadSnapshot(f)())
	m.usage = usageFixture(now)
	lines := strings.Split(ansi.Strip(m.heading()), "\n")
	if strings.Contains(lines[0], "남은 한도") || !strings.Contains(lines[1], "남은 한도  Codex") {
		t.Fatalf("heading:\n%s", strings.Join(lines, "\n"))
	}
	// Room for a short form on the first line does not hide what fits on the second.
	m.width = 150
	if lines = strings.Split(ansi.Strip(m.heading()), "\n"); !strings.Contains(strings.Join(lines, ""), "Codex 5h 43% · 주 55%  Antigravity") {
		t.Fatalf("heading:\n%s", strings.Join(lines, "\n"))
	}
}

func TestHeadingLeavesOutNumbersThatAreNoLongerTrue(t *testing.T) {
	now := fixUsageClock(t)
	m, _ := newTestTower(t, 150, 30)
	past := now.Add(-time.Minute)
	m.usage = []UsageStatus{{Provider: "codex", State: providers.UsageOK, Accounts: []UsageAccount{{ReadAt: now, Windows: []providers.LimitWindow{
		{Window: providers.WindowFiveHours, Remaining: 2, ResetsAt: &past}, {Window: providers.WindowWeekly, Remaining: 55}}}}}}
	if line := ansi.Strip(firstForm(m)); line != "남은 한도  Codex 주 55%" {
		t.Fatalf("a window that started again: %q", line)
	}
	m.usage[0].Accounts[0].ReadAt = now.Add(-usageHeaderAge - time.Minute)
	if line := firstForm(m); line != "" {
		t.Fatalf("an old reading: %q", ansi.Strip(line))
	}
	m.usage = []UsageStatus{{Provider: "codex", State: providers.UsageFailed, Detail: "x"}, {Provider: "claude", State: providers.UsagePending}}
	if line := firstForm(m); line != "" {
		t.Fatalf("nothing was read, got %q", ansi.Strip(line))
	}
}

func TestUsageTextSaysWhyAndWhen(t *testing.T) {
	now := fixUsageClock(t)
	list := usageFixture(now)
	list[1].State, list[1].Detail = providers.UsageFailed, "exit status 1"
	text := UsageText(list, now, "", true)
	if text != ansi.Strip(text) {
		t.Fatalf("plain text has colors: %q", text)
	}
	for _, want := range []string{"꺼져 있음 · 켜기: how", "읽지 못함(아래는 이전 값) · exit status 1 · 지금 로그인된 계정 · 2분 전 읽음",
		"지금 로그인된 계정 · 방금 읽음", "43%", "1시간 30분 뒤", "2일 23시간 뒤", "Gemini Models", "⚠11%", "Claude and GPT models"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	for remaining, want := range map[float64]string{0: "0%", 0.4: "1% 미만", 19.99: "19%", 100: "100%"} {
		if got := usagePercent(remaining); got != want {
			t.Errorf("%v: %q, want %q", remaining, got, want)
		}
	}
}

func TestSlashUsageOpensTheDetailAndReadsAgain(t *testing.T) {
	m, f := newTestTower(t, 120, 34)
	before := len(f.called("usage.get"))
	typeText(m, "/usage")
	key(m, tea.KeyEnter)
	if m.overlay != overlayUsage || m.input.Value() != "" {
		t.Fatalf("overlay %v, input %q", m.overlay, m.input.Value())
	}
	calls := f.called("usage.get")
	if len(calls) != before+1 || calls[len(calls)-1].params["fresh"] != true {
		t.Fatalf("calls %+v", calls)
	}
	typeText(m, "r")
	if n := len(f.called("usage.get")); n != before+2 {
		t.Fatalf("r made %d calls", n-before)
	}
	key(m, tea.KeyEscape)
	if m.overlay != overlayNone {
		t.Fatal("Esc left the overlay open")
	}
}

func TestUsagePollIsQuietAndQuickWhileReading(t *testing.T) {
	now := fixUsageClock(t)
	m, f := newTestTower(t, 120, 34)
	m.usageWaiting = false
	m.usageAsked = now
	if m.pollUsage() != nil {
		t.Fatal("asked again at once")
	}
	m.usage = []UsageStatus{{Provider: "codex", State: providers.UsagePending, Refreshing: true}}
	if m.pollUsage() == nil {
		t.Fatal("did not ask while a reading is on its way")
	}
	if m.pollUsage() != nil {
		t.Fatal("two requests at once")
	}
	// A daemon from before this feature answers with an error: the last numbers stay, and the error shows only when
	// there is nothing else.
	f.fail = map[string]error{"usage.get": errors.New("unknown method")}
	m.usage = nil
	run(m, m.loadUsage(false)())
	if m.usageWaiting || !strings.Contains(ansi.Strip(m.usageText()), "unknown method") || firstForm(m) != "" {
		t.Fatalf("after an error: waiting %v\n%s", m.usageWaiting, m.usageText())
	}
	now = now.Add(usagePollEvery)
	nowFunc = func() time.Time { return now }
	if m.pollUsage() == nil {
		t.Fatal("stopped asking after an error")
	}
}

func TestUsageShowsEachAccountWithItsSessions(t *testing.T) {
	now := fixUsageClock(t)
	m, f := newTestTower(t, 170, 34)
	run(m, loadSnapshot(f)())
	soon := now.Add(50 * time.Hour)
	weekly := func(left float64) []providers.LimitWindow {
		return []providers.LimitWindow{{Window: providers.WindowWeekly, Remaining: left, ResetsAt: &soon}}
	}
	a := UsageSession{ControllerID: "c1", Tower: "로그인 기능", SessionID: "sa", Alias: "A"}
	b := UsageSession{ControllerID: "c1", Tower: "로그인 기능", SessionID: "sb", Alias: "B"}
	x := UsageSession{ControllerID: "c2", Tower: "결제", SessionID: "sx", Alias: "A"}
	m.usage = []UsageStatus{{Provider: "codex", State: providers.UsageOK, Accounts: []UsageAccount{
		{SignedIn: true, Sessions: []UsageSession{a, x}, Windows: weekly(55), ReadAt: now},
		{Sessions: []UsageSession{b}, Windows: weekly(12), ReadAt: now.Add(-3 * time.Hour)}},
		Unclear: []UsageSession{{ControllerID: "c1", Alias: "C"}}}}
	text := ansi.Strip(m.usageText())
	for _, want := range []string{"계정 2개", "계정 1 · 지금 로그인된 계정 · 세션 A, 결제/A · 방금 읽음", "계정 2 · 세션 B · 3시간 전 읽음",
		"계정 확인 전 · 세션 C · 다음 답을 받으면 보입니다"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	// The card of B warns, and the heading leaves the old reading out.
	screen := ansi.Strip(m.Render())
	if strings.Count(screen, "한도 ⚠12%") != 1 {
		t.Fatalf("cards:\n%s", screen)
	}
	if line := ansi.Strip(firstForm(m)); line != "남은 한도  Codex 주 55%" {
		t.Fatalf("heading: %q", line)
	}
	m.usage[0].Accounts[1].ReadAt = now
	if line := ansi.Strip(firstForm(m)); line != "남은 한도  Codex 주 ⚠12%" {
		t.Fatalf("heading: %q", line)
	}
	// A session that uses the other model group is not low.
	m.usage[0].Accounts[1].Windows[0].Group, m.usage[0].Accounts[1].Sessions[0].Group = "Gemini Models", "Claude and GPT models"
	if _, low := m.sessionLow("sb"); low {
		t.Fatal("warned about a limit the session does not use")
	}
	if text := UsageText(m.usage, now, "", true); !strings.Contains(text, "세션 로그인 기능/A, 결제/A") {
		t.Fatalf("without a tower on screen both names are needed:\n%s", text)
	}
	m.usage[0].Accounts, m.usage[0].SessionHint = m.usage[0].Accounts[:1], "켜기: here"
	if text := ansi.Strip(m.usageText()); strings.Contains(text, "계정 1") || !strings.Contains(text, "계정 확인 전 · 세션 C · 켜기: here") {
		t.Fatalf("one account:\n%s", text)
	}
}

func TestUsageHeaderAndDetailUseWindowAge(t *testing.T) {
	now := fixUsageClock(t)
	m, _ := newTestTower(t, 100, 24)
	m.usage = []UsageStatus{{Provider: "codex", State: providers.UsageOK, Accounts: []UsageAccount{{
		ReadAt: now, Sessions: []UsageSession{{SessionID: "s"}}, Windows: []providers.LimitWindow{
			{Window: providers.WindowFiveHours, Remaining: 5, ReadAt: now.Add(-time.Hour)},
			{Window: providers.WindowWeekly, Remaining: 80, ReadAt: now},
		}}}}}
	if got := ansi.Strip(firstForm(m)); got != "남은 한도  Codex 주 80%" {
		t.Fatal(got)
	}
	if got := ansi.Strip(m.usageText()); !strings.Contains(got, "1시간 전 읽음") || !strings.Contains(got, "⚠5%") {
		t.Fatal(got)
	}
	if left, low := m.sessionLow("s"); !low || left != 5 {
		t.Fatal("unexpired session warning lost")
	}
}

func TestUsageScrollReachesLastAccount(t *testing.T) {
	now := fixUsageClock(t)
	m, f := newTestTower(t, 100, 24)
	run(m, loadSnapshot(f)())
	m.overlay = overlayUsage
	u := UsageStatus{Provider: "codex", State: providers.UsageOK}
	for i := 0; i < 7; i++ {
		u.Accounts = append(u.Accounts, UsageAccount{ReadAt: now, Windows: []providers.LimitWindow{
			{Window: providers.WindowFiveHours, Remaining: 42}, {Window: providers.WindowWeekly, Remaining: 51}}})
	}
	m.usage = []UsageStatus{u}
	if strings.Contains(m.Render(), "계정 7 ·") {
		t.Fatal("fixture fits without scrolling")
	}
	key(m, tea.KeyDown)
	typeText(m, "j")
	if m.scroll != 2 {
		t.Fatalf("down: %d", m.scroll)
	}
	typeText(m, "k")
	key(m, tea.KeyUp)
	if m.scroll != 0 {
		t.Fatalf("up: %d", m.scroll)
	}
	key(m, tea.KeyPgDown)
	if got := m.Render(); !strings.Contains(ansi.Strip(got), "계정 7 ·") || !strings.Contains(ansi.Strip(got), "r 다시 읽기") {
		t.Fatal(got)
	}
	key(m, tea.KeyPgUp)
	if m.scroll != 0 {
		t.Fatalf("page up: %d", m.scroll)
	}
}
