package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/desknotify"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/tmux"
)

// NotifySettings is the notification part of settings.json (DESIGN 11.2, DC-37 recommendation).
type NotifySettings = store.NotifySettings

// DefaultNotify is on, through the tower's tmux clients, for every kind.
var DefaultNotify = store.DefaultNotifySettings()

// Notice is one notification. It names the session and what happened, never reply content.
type Notice struct {
	ControllerID string `json:"controller_id"`
	Kind         string `json:"kind"`
	Text         string `json:"text"`
	session      string // whose tmux server shows it when the tower has none of its own
}

// Notifier delivers a notice; the default shows it on the tower's tmux clients and, if enabled, as a desktop notice
// (wmux-notifier.app or osascript on macOS, notify-send on Linux).
type Notifier func(ctx context.Context, n Notice, s NotifySettings, socket string)

func defaultNotifier(ctx context.Context, n Notice, s NotifySettings, socket string) {
	if s.Tmux && socket != "" {
		client := tmux.Client{Socket: socket}
		if clients, err := client.Clients(ctx); err == nil {
			for _, c := range clients {
				client.Run(ctx, "display-message", "-c", c.Name, "-d", "5000", "wmux · "+n.Text)
			}
		}
	}
	if s.MacOS {
		// wmux-notifier.app when installed (posts as wmux), else osascript; notify-send on Linux.
		desknotify.Send(ctx, "wmux", n.Text, n.ControllerID)
	}
}

func (d *Daemon) notifySettings() NotifySettings {
	s, _, err := store.LoadNotifySettings(d.Home)
	if err != nil {
		return DefaultNotify
	}
	return s
}

func (d *Daemon) getNotifySettings() (NotifySettings, error) {
	d.notifyMu.Lock()
	defer d.notifyMu.Unlock()
	s, _, err := store.LoadNotifySettings(d.Home)
	return s, err
}

func (d *Daemon) setNotifySettings(s NotifySettings) (NotifySettings, error) {
	if _, err := store.NormalizeNotifySettings(s); err != nil {
		return NotifySettings{}, fmt.Errorf("%w: %v", controller.ErrInvalid, err)
	}
	d.notifyMu.Lock()
	defer d.notifyMu.Unlock()
	return store.SaveNotifySettings(d.Home, s)
}

// notice turns an event into a notice, or reports that it is not one.
func (d *Daemon) notice(ctx context.Context, e controller.Event) (Notice, bool) {
	var b struct {
		Session  controller.SessionRef `json:"session"`
		Target   controller.SessionRef `json:"target"`
		Activity controller.Activity   `json:"activity"`
		State    string                `json:"state"`
		Reason   string                `json:"reason"`
	}
	json.Unmarshal(e.Body, &b)
	n := Notice{ControllerID: e.ControllerID}
	alias := func(sessionID string) string {
		n.session = sessionID
		if a, err := d.svc.Alias(ctx, sessionID); err == nil && a != "" {
			return a
		}
		return "세션"
	}
	switch {
	case e.Kind == "session.observed" && b.Activity == "waiting_input":
		n.Kind, n.Text = "waiting", alias(b.Session.SessionID)+" 질문 대기 · 원래 CLI에서 답해 주세요"
	case e.Kind == "session.observed" && b.Activity == "waiting_permission":
		n.Kind, n.Text = "waiting", alias(b.Session.SessionID)+" 권한 대기 · 원래 CLI에서 확인해 주세요"
	case e.Kind == "session.observed" && b.Activity == controller.ActivityError:
		n.Kind, n.Text = "error", alias(b.Session.SessionID)+" 오류"
	case e.Kind == "task.response_ready":
		session, _ := d.svc.TaskSession(ctx, e.Subject)
		n.Kind, n.Text = "response", alias(session)+" 응답 종료 · 완료 확인 대기"
	case e.Kind == "handoff.reported":
		session, _ := d.svc.InstructionSession(ctx, e.Subject)
		n.Kind, n.Text = "report", alias(session)+" 최종 보고 도착 · 관제탑 대기열에서 확인해 주세요"
	case e.Kind == "instruction.confirm_needed":
		n.Kind, n.Text = "waiting", alias(b.Target.SessionID)+"에 보낼 조건부 지시의 조건이 맞았습니다 · 관제탑 대기열에서 s(지금 보내기)"
	case e.Kind == "dispatch.settled" && b.State == "delivery_unknown" && b.Reason == providers.HeldReason:
		return n, false // held by the CLI for its next turn; dispatch.held_expired notifies if it never starts
	case (e.Kind == "dispatch.settled" || e.Kind == "dispatch.recovered" || e.Kind == "dispatch.held_expired") && b.State == "delivery_unknown":
		session, _ := d.svc.InstructionSession(ctx, e.Subject)
		n.Kind, n.Text = "unknown", alias(session)+"에 보낸 지시의 결과 불명 · 관제에서 받음/안 받음을 정해 주세요"
	default:
		return n, false
	}
	return n, true
}

// notifyNew sends a notice for each new event once. Events before the daemon started are not notified.
func (d *Daemon) notifyNew(ctx context.Context) {
	events, err := d.svc.EventsAfter(ctx, d.notified, 256)
	if err != nil || len(events) == 0 {
		return
	}
	settings := d.notifySettings()
	send := d.Notices
	if send == nil {
		send = defaultNotifier
	}
	sockets := map[string]string{}
	if towers, err := d.svc.Towers(ctx); err == nil {
		for _, t := range towers {
			sockets[t.ID] = t.TmuxServer
		}
	}
	for _, e := range events {
		d.notified = e.Seq
		n, ok := d.notice(ctx, e)
		if !ok || !settings.Enabled || !slices.Contains(settings.Events, n.Kind) {
			continue
		}
		nctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		socket := sockets[n.ControllerID]
		if socket == "" {
			socket = d.sessionSocket(ctx, n.session)
		}
		send(nctx, n, settings, socket)
		cancel()
	}
}

// sessionSocket is the tmux server an active session runs in ("" when it is not a member now).
func (d *Daemon) sessionSocket(ctx context.Context, sessionID string) string {
	members, err := d.svc.ActiveMembers(ctx)
	if err != nil {
		return ""
	}
	for _, m := range members {
		if m.Ref.SessionID == sessionID {
			return socketPathOf(m.Binding.TmuxServer)
		}
	}
	return ""
}
