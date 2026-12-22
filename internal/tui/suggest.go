package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/store"
)

// Join suggestions (docs/join-suggestions/DESIGN.md, RQ-53): the tower screen looks for agents on its tmux server
// that no tower has, and suggests the ones not seen yet. Nothing joins until the user confirms in the invite screen.

const (
	suggestEvery = 5 * time.Second
	seenKeep     = 30 * 24 * time.Hour
)

type suggestState struct {
	pending  []inviteCandidate
	since    time.Time         // when an agent not pending before was added
	seen     map[string]string // candidateKey -> when it was seen (RFC 3339)
	inflight bool
	last     time.Time
}

type suggestLoadedMsg struct {
	list []inviteCandidate
	seen map[string]string
	err  error
}

func seenPath(home string) string { return filepath.Join(home, "join-seen.json") }

// candidateKey names one agent process in one pane: a CLI started again in the same pane is a new agent.
func candidateKey(c inviteCandidate) string {
	if c.Binding == nil {
		return ""
	}
	return fmt.Sprintf("%s|%s|%d|%s", c.Binding.TmuxServer, c.PaneID, c.Binding.AgentPID, c.Binding.AgentStarted)
}

// suggestable: a supported agent that no tower has (other towers' sessions are never suggested).
func suggestable(c inviteCandidate) bool {
	return c.Provider != "" && c.Binding != nil && c.JoinedSessionID == "" && c.JoinedControllerID == ""
}

func readSeen(home string) map[string]string {
	seen := map[string]string{}
	store.ReadPrivateJSON(seenPath(home), &seen)
	return seen
}

// pollSuggest asks for the tower's candidates at most every suggestEvery, never two at a time.
func (t *Tower) pollSuggest() tea.Cmd {
	s := &t.suggest
	if t.Home == "" || !t.loaded || t.fatal != "" || s.inflight || time.Since(s.last) < suggestEvery {
		return nil
	}
	s.inflight, s.last = true, time.Now()
	socket := ""
	if t.tower.TmuxServer == "" {
		socket, _ = CurrentPane()
	}
	params := map[string]any{"controller_id": t.towerID, "tmux_socket": socket}
	backend, home := t.backend, t.Home
	return func() tea.Msg {
		var list []inviteCandidate
		err := call(backend, 5*time.Second, "session.candidates", params, &list)
		return suggestLoadedMsg{list: list, seen: readSeen(home), err: err}
	}
}

func (t *Tower) applySuggest(msg suggestLoadedMsg) {
	s := &t.suggest
	s.inflight = false
	if s.seen == nil {
		s.seen = map[string]string{}
	}
	for k, v := range msg.seen { // another tower screen may have seen some
		s.seen[k] = v
	}
	if msg.err != nil {
		return
	}
	before := map[string]bool{}
	for _, c := range s.pending {
		before[candidateKey(c)] = true
	}
	var pending []inviteCandidate
	for _, c := range msg.list {
		if suggestable(c) && s.seen[candidateKey(c)] == "" {
			pending = append(pending, c)
			if !before[candidateKey(c)] {
				s.since = time.Now()
			}
		}
	}
	s.pending = pending
}

// markSeen records candidates as seen now and saves the record merged with what other screens wrote, dropping
// entries older than seenKeep.
func (t *Tower) markSeen(list []inviteCandidate) tea.Cmd {
	s := &t.suggest
	if s.seen == nil {
		s.seen = map[string]string{}
	}
	now := time.Now().UTC()
	stamp := now.Format(time.RFC3339)
	var keys []string
	for _, c := range list {
		if k := candidateKey(c); k != "" {
			s.seen[k] = stamp
			keys = append(keys, k)
		}
	}
	s.pending = nil
	if t.Home == "" || len(keys) == 0 {
		return nil
	}
	home := t.Home
	return func() tea.Msg {
		seen := readSeen(home)
		for _, k := range keys {
			seen[k] = stamp
		}
		for k, v := range seen {
			if at, err := time.Parse(time.RFC3339, v); err != nil || now.Sub(at) > seenKeep {
				delete(seen, k)
			}
		}
		store.WritePrivateJSON(seenPath(home), seen)
		return nil
	}
}

// preselectSuggested runs when the invite screen gets its candidates: on the screen's first load the suggested agents
// start selected and marked new and the cursor goes to the first one; later reloads only mark them new. Every listed
// unjoined agent counts as seen.
func (t *Tower) preselectSuggested(f *inviteForm) tea.Cmd {
	fresh := map[string]bool{}
	for _, c := range t.suggest.pending {
		fresh[candidateKey(c)] = true
	}
	f.fresh = map[string]bool{}
	first := -1
	var unjoined []inviteCandidate
	for i, c := range f.candidates {
		if c.isOtherTower() {
			continue
		}
		unjoined = append(unjoined, c)
		if fresh[candidateKey(c)] {
			f.fresh[c.PaneID] = true
			if !f.preselected {
				f.selected[c.PaneID] = true
				if first < 0 {
					first = i
				}
			}
		}
	}
	if first >= 0 {
		f.index = first
	}
	f.preselected = true
	return t.markSeen(unjoined)
}

// suggestLine is the notice line for new agents, or "" when there are none.
func (t *Tower) suggestLine(width int) string {
	pending := t.suggest.pending
	if len(pending) == 0 {
		return ""
	}
	names := make([]string, 0, len(pending))
	for _, c := range pending {
		where := candidateLocation(c)
		if where == "" {
			where = shortProject(c.CWD)
		}
		if where == "" {
			where = c.PaneID
		}
		names = append(names, where+"("+providerLabel(c.Provider)+")")
	}
	text := fmt.Sprintf("◆ 새 에이전트 %d개: %s · Ctrl+N 추가", len(pending), strings.Join(names, ", "))
	if lipgloss.Width(text) > width {
		text = fmt.Sprintf("◆ 새 에이전트 %d개 · Ctrl+N 추가 · %s", len(pending), strings.Join(names, ", "))
	}
	return lipgloss.NewStyle().Foreground(cyan).Render(ansi.Truncate(text, width, "…"))
}

// noticeHold is how long a notice newer than the suggestion keeps the line before the suggestion comes back.
const noticeHold = 10 * time.Second

// suggestFirst: notices stay until replaced, so a suggestion takes the line when it is newer than the notice or
// the notice has been shown for noticeHold.
func (t *Tower) suggestFirst() bool {
	return len(t.suggest.pending) > 0 &&
		(t.notice == "" || !t.suggest.since.Before(t.noticeAt) || time.Since(t.noticeAt) > noticeHold)
}
