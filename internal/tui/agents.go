package tui

import (
	"encoding/json"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
)

type agentTarget struct {
	Provider string             `json:"provider"`
	Binding  controller.Binding `json:"binding"`
}

const agentRowPrefix = "agent:"

func (a agentTarget) rowID() string {
	data, _ := json.Marshal(a)
	return agentRowPrefix + string(data)
}

func agentRow(id string) pickerRow {
	var a agentTarget
	if err := json.Unmarshal([]byte(strings.TrimPrefix(id, agentRowPrefix)), &a); err != nil {
		return pickerRow{}
	}
	return pickerRow{id: id, agent: &a}
}

type agentList struct {
	items []inviteCandidate
	err   error
}

func (l *agentList) rows(query string) []pickerRow {
	if l == nil {
		return nil
	}
	var rows []pickerRow
	for _, c := range l.items {
		label := c.agentLabel()
		if strings.Contains(strings.ToLower(label), query) {
			a := agentTarget{Provider: c.Provider, Binding: *c.Binding}
			rows = append(rows, pickerRow{id: a.rowID(), label: label, agent: &a})
		}
	}
	return rows
}

type agentsLoadedMsg struct {
	request *agentList
	list    agentList
}

func loadAgents(b Backend, socket string, request *agentList) tea.Cmd {
	return func() tea.Msg {
		var candidates []inviteCandidate
		err := call(b, 3*time.Second, "sessions.discover", map[string]string{"tmux_socket": socket}, &candidates)
		var items []inviteCandidate
		for _, c := range candidates {
			if c.Binding != nil && c.JoinedSessionID == "" {
				items = append(items, c)
			}
		}
		return agentsLoadedMsg{request: request, list: agentList{items: items, err: err}}
	}
}

func (c inviteCandidate) agentLabel() string {
	label := providerLabel(c.Provider) + "  " + c.PaneID + "  " + discoveredStatusLabel(c.Status) + "  미참여"
	if loc := candidateLocation(c); loc != "" {
		label += "  " + loc
	}
	if project := shortProject(c.CWD); project != "" {
		label += "  " + project
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(label))
}

func discoveredStatusLabel(status string) string {
	switch status {
	case "busy":
		return activityLabel(controller.ActivityWorking)
	case "idle", "shell":
		return activityLabel(controller.ActivityIdle)
	case "waiting":
		return "입력·권한 대기"
	default:
		return "상태 미확인"
	}
}

func listStart(rows, cursor, visible int) int {
	return min(max(0, cursor-visible/2), max(0, rows-visible))
}
