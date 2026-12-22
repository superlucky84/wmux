package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/store"
)

// privateHome is a state folder as the daemon makes it (0700): private files are refused elsewhere.
func privateHome(t *testing.T) string {
	dir := t.TempDir()
	os.Chmod(dir, 0o700)
	return dir
}

func pollNow(t *testing.T, m *Tower) {
	t.Helper()
	m.suggest.last = time.Time{}
	cmd := m.pollSuggest()
	if cmd == nil {
		t.Fatal("no poll")
	}
	run(m, cmd())
}

func agentCandidate(pane, session string, pid int) inviteCandidate {
	return inviteCandidate{PaneID: pane, SessionName: session, Provider: "claude", CWD: "/tmp/" + session,
		Binding: &controller.Binding{TmuxServer: "/tmp/s|1", PaneID: pane, AgentPID: pid, AgentStarted: "t" + pane}}
}

// New agents that no tower has are suggested, pre-selected in the invite screen and joined with one Enter; seen
// ones are not suggested again, a new CLI in the same pane is (RQ-53).
func TestNewAgentsAreSuggestedPreselectedAndNotAskedAgain(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	m.Home = privateHome(t)
	other := agentCandidate("%30", "elsewhere", 30)
	other.JoinedSessionID, other.JoinedControllerID, other.JoinedTowerName = "so", "c2", "다른 탑"
	here := agentCandidate("%5", "mine", 5)
	here.JoinedSessionID = "sa"
	f.candidates = []inviteCandidate{{PaneID: "%1"}, here, agentCandidate("%20", "api", 20), agentCandidate("%21", "web", 21), other}

	pollNow(t, m)
	if len(m.suggest.pending) != 2 {
		t.Fatalf("pending %+v", m.suggest.pending)
	}
	if m.pollSuggest() != nil {
		t.Fatal("polled again before suggestEvery")
	}
	screen := ansi.Strip(m.Render())
	if !strings.Contains(screen, "새 에이전트 2개: api(Claude), web(Claude) · Ctrl+N 추가") {
		t.Fatalf("suggestion line missing:\n%s", screen)
	}

	ctrl(m, 'n')
	if m.invite == nil || m.invite.selectedCount() != 2 || !m.invite.selected["%20"] || !m.invite.selected["%21"] {
		t.Fatalf("suggested agents not pre-selected: %+v", m.invite)
	}
	if m.invite.candidates[m.invite.index].PaneID != "%20" {
		t.Fatalf("cursor not on the first new agent: %d", m.invite.index)
	}
	screen = ansi.Strip(m.Render())
	if !strings.Contains(screen, "2개 선택됨") || strings.Count(screen, "[새로 감지]") != 2 {
		t.Fatalf("invite screen:\n%s", screen)
	}
	if len(m.suggest.pending) != 0 || strings.Contains(ansi.Strip(m.Render()), "새 에이전트") {
		t.Fatal("suggestion still shown after the invite screen opened")
	}
	var seen map[string]string
	if _, err := store.ReadPrivateJSON(filepath.Join(m.Home, "join-seen.json"), &seen); err != nil || len(seen) != 2 {
		t.Fatalf("seen record %v %v", seen, err)
	}

	key(m, tea.KeyEnter)
	calls := f.called("session.invite")
	if len(calls) != 2 || calls[0].params["pane_id"] != "%20" || calls[1].params["pane_id"] != "%21" ||
		calls[0].params["alias"] != "api" || calls[1].params["alias"] != "web" {
		t.Fatalf("invites %+v", calls)
	}
	m.invite = nil

	// Seen agents (also by another tower screen) are not suggested again.
	pollNow(t, m)
	if len(m.suggest.pending) != 0 {
		t.Fatalf("seen agents suggested again: %+v", m.suggest.pending)
	}
	fresh := NewTower(f, "c1", 130, 34)
	fresh.Home = m.Home
	run(fresh, loadSnapshot(f)())
	pollNow(t, fresh)
	if len(fresh.suggest.pending) != 0 {
		t.Fatalf("another screen suggested seen agents: %+v", fresh.suggest.pending)
	}

	// The same pane with a CLI started again is a new agent.
	f.mu.Lock()
	f.candidates[2] = agentCandidate("%20", "api", 2020)
	f.mu.Unlock()
	pollNow(t, m)
	if len(m.suggest.pending) != 1 || m.suggest.pending[0].Binding.AgentPID != 2020 {
		t.Fatalf("restarted CLI not suggested: %+v", m.suggest.pending)
	}
}

func TestSeenRecordKeepsOtherScreensEntriesAndDropsOldOnes(t *testing.T) {
	m, _ := newTestTower(t, 130, 34)
	m.Home = privateHome(t)
	old := time.Now().Add(-31 * 24 * time.Hour).UTC().Format(time.RFC3339)
	recent := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	store.WritePrivateJSON(seenPath(m.Home), map[string]string{"old": old, "other-screen": recent})
	run(m, m.markSeen([]inviteCandidate{agentCandidate("%7", "x", 7)})())
	var seen map[string]string
	store.ReadPrivateJSON(seenPath(m.Home), &seen)
	if _, ok := seen["old"]; ok || seen["other-screen"] != recent || len(seen) != 2 {
		t.Fatalf("seen record %v", seen)
	}
	if info, err := os.Stat(seenPath(m.Home)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("seen record mode %v %v", info, err)
	}
}

// Notices stay until replaced: a newer suggestion, or one waiting behind a notice for noticeHold, takes the line.
func TestSuggestionTakesTheNoticeLineWhenNewer(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	m.Home = privateHome(t)
	m.setNotice("2개 세션을 초대했습니다.", false)
	f.candidates = []inviteCandidate{agentCandidate("%20", "api", 20)}
	pollNow(t, m)
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "새 에이전트 1개") || strings.Contains(screen, "초대했습니다") {
		t.Fatalf("newer suggestion hidden by an old notice:\n%s", screen)
	}
	m.setNotice("방금 일어난 일", false) // newer than the suggestion: shown first
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "방금 일어난 일") {
		t.Fatalf("newer notice hidden:\n%s", screen)
	}
	m.noticeAt = time.Now().Add(-noticeHold - time.Second)
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "새 에이전트 1개") {
		t.Fatalf("suggestion not back after noticeHold:\n%s", screen)
	}
}

// A suggestion that arrives while the invite screen is open must not change the user's selection when the list
// reloads (r, or Esc after an error): it is only labeled new. Otherwise Enter would switch from the single invite
// with an alias to a batch invite under the user's hands (seen in CI on 2026-12-22).
func TestReloadedInviteListKeepsTheUsersSelection(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	m.Home = privateHome(t)
	f.candidates = []inviteCandidate{agentCandidate("%20", "api", 20)}

	ctrl(m, 'n') // opened before any poll: nothing suggested yet, and %20 now counts as seen
	if m.invite == nil || m.invite.selectedCount() != 0 {
		t.Fatalf("nothing should be pre-selected: %+v", m.invite)
	}
	f.mu.Lock()
	f.candidates[0] = agentCandidate("%20", "api", 2020) // the CLI in that pane was started again: a new agent
	f.mu.Unlock()
	pollNow(t, m)
	if len(m.suggest.pending) != 1 {
		t.Fatalf("restarted CLI not suggested: %+v", m.suggest.pending)
	}
	letter(m, 'r')
	if m.invite.selectedCount() != 0 {
		t.Fatalf("a reload pre-selected a new agent: %+v", m.invite.selected)
	}
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "[새로 감지]") || strings.Contains(screen, "선택됨") {
		t.Fatalf("reloaded list should only label the new agent:\n%s", screen)
	}
}
