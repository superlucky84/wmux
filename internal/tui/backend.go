package tui

import (
	"context"
	"encoding/json"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/transport"
)

// Backend is the daemon as the screen sees it: requests, and the event stream. The screen never writes the DB.
type Backend interface {
	Call(ctx context.Context, method string, params, out any) error
	Events() <-chan transport.EventData
	Resyncs() <-chan transport.HelloResult
}

// Daemon adapts a transport client.
type Daemon struct{ Client *transport.Client }

func (d Daemon) Call(ctx context.Context, method string, params, out any) error {
	return d.Client.Call(ctx, method, params, out)
}
func (d Daemon) Events() <-chan transport.EventData    { return d.Client.Events }
func (d Daemon) Resyncs() <-chan transport.HelloResult { return d.Client.Resyncs }

type (
	snapshotMsg struct {
		snap controller.Snapshot
		err  error
	}
	historyMsg struct {
		events []controller.Event
		err    error
	}
	eventMsg   struct{ event controller.Event }
	resyncMsg  struct{}
	closedMsg  struct{}
	repliesMsg struct {
		sessionID string
		list      []controller.ReplyRecord
		err       error
	}
	previewMsg struct {
		sessionID string
		lines     []string
		err       error
	}
	draftMsg struct {
		text   string
		cursor int
		found  bool
	}
	doneMsg struct {
		notice string
		err    error
		clear  bool // the input was submitted: clear it and its saved draft
	}
	diagMsg struct {
		list []providerStatus
		err  error
	}
	tickMsg     time.Time
	proposalMsg struct {
		proposal controller.Proposal
		err      error
	}
	attemptsMsg struct {
		instructionID string
		list          []controller.AttemptRecord
	}
	waitingMsg map[string]string
)

// loadWaiting asks why queued instructions of the tower are held back (refreshed on the tick; not stored).
func loadWaiting(b Backend, tower string) tea.Cmd {
	return func() tea.Msg {
		reasons := map[string]string{}
		if call(b, 5*time.Second, "queue.waiting", map[string]any{"controller_id": tower}, &reasons) != nil {
			return nil
		}
		return waitingMsg(reasons)
	}
}

func loadProposal(b Backend, tower, id string) tea.Cmd {
	return func() tea.Msg {
		var p controller.Proposal
		err := call(b, 10*time.Second, "main.proposal", map[string]any{"controller_id": tower, "proposal_id": id}, &p)
		return proposalMsg{p, err}
	}
}

func loadAttempts(b Backend, tower, id string) tea.Cmd {
	return func() tea.Msg {
		var list []controller.AttemptRecord
		call(b, 10*time.Second, "instruction.attempts", map[string]any{"controller_id": tower, "instruction_id": id}, &list)
		return attemptsMsg{id, list}
	}
}

// providerStatus mirrors daemon.ProviderStatus without importing the daemon.
type providerStatus struct {
	Provider     string `json:"provider"`
	Login        string `json:"login"`
	LoginDetail  string `json:"login_detail"`
	Capabilities map[string]struct {
		Level  string `json:"level"`
		Reason string `json:"reason"`
	} `json:"capabilities"`
}

func call(b Backend, timeout time.Duration, method string, params, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return b.Call(ctx, method, params, out)
}

func loadSnapshot(b Backend) tea.Cmd {
	return func() tea.Msg {
		var snap controller.Snapshot
		err := call(b, 10*time.Second, "snapshot", struct{}{}, &snap)
		return snapshotMsg{snap, err}
	}
}

func loadHistory(b Backend, tower string) tea.Cmd {
	return func() tea.Msg {
		var events []controller.Event
		err := call(b, 10*time.Second, "events.recent", map[string]any{"controller_id": tower, "limit": 300}, &events)
		return historyMsg{events, err}
	}
}

func waitEvent(b Backend) tea.Cmd {
	events, resyncs := b.Events(), b.Resyncs()
	if events == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case e, ok := <-events:
			if !ok {
				return closedMsg{}
			}
			var event controller.Event
			json.Unmarshal(e.Body, &event)
			return eventMsg{event}
		case _, ok := <-resyncs:
			if !ok {
				return closedMsg{}
			}
			return resyncMsg{}
		}
	}
}

func loadReplies(b Backend, tower, session string) tea.Cmd {
	return func() tea.Msg {
		var list []controller.ReplyRecord
		err := call(b, 10*time.Second, "replies.list", map[string]any{"controller_id": tower, "session_id": session, "limit": 30}, &list)
		return repliesMsg{session, list, err}
	}
}

func loadPreview(b Backend, tower string, ref controller.SessionRef) tea.Cmd {
	return func() tea.Msg {
		var p struct {
			Lines []string `json:"lines"`
		}
		err := call(b, 10*time.Second, "session.preview", map[string]any{"controller_id": tower, "session": ref, "lines": 60}, &p)
		return previewMsg{ref.SessionID, p.Lines, err}
	}
}

func loadDraft(b Backend, tower string) tea.Cmd {
	return func() tea.Msg {
		var r struct {
			Draft struct {
				Text   string `json:"text"`
				Cursor int    `json:"cursor"`
			} `json:"draft"`
			Found bool `json:"found"`
		}
		if err := call(b, 5*time.Second, "draft.load", map[string]any{"controller_id": tower}, &r); err != nil {
			return nil
		}
		return draftMsg{r.Draft.Text, r.Draft.Cursor, r.Found}
	}
}

func loadDiagnostics(b Backend) tea.Cmd {
	return func() tea.Msg {
		var list []providerStatus
		err := call(b, time.Minute, "providers.status", struct{}{}, &list)
		return diagMsg{list, err}
	}
}

// request runs a change and reports it in the notice line.
func request(b Backend, method string, params any, notice string, clear bool) tea.Cmd {
	return func() tea.Msg {
		var out map[string]any
		err := call(b, 15*time.Second, method, params, &out)
		if id, ok := out["instruction_id"].(string); ok && err == nil {
			notice += " · 등록 " + id
		}
		return doneMsg{notice, err, clear}
	}
}

func tick() tea.Cmd { return tea.Tick(2*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) }) }

type sourceMsg struct {
	selection controller.RuleSelection
	reply     controller.ReplyRecord
	err       error
}

func loadSource(b Backend, tower string, sel controller.RuleSelection) tea.Cmd {
	return func() tea.Msg {
		msg := sourceMsg{selection: sel}
		msg.err = call(b, 5*time.Second, "instruction.source", map[string]any{"controller_id": tower, "rule": sel}, &msg.reply)
		return msg
	}
}
