package main

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/superlucky84/wmux/internal/controller"
)

// Recheck every participant before a mock request, response or application.
// The parent knows the actual pane identities even when the monitor restarts.
func (d *lab) readiness(ctx context.Context) string {
	roles := "bc"
	if !d.plan.External {
		roles = "dbc"
	} else {
		if d.detached {
			return "외부 A 연결 해제"
		}
		o, err := d.observe(ctx)
		if err != nil {
			return "외부 A 식별 실패"
		}
		if o.paused || !o.sharing {
			return "원 관제탑 일시정지 또는 공유 해제"
		}
		if o.automation != d.automation || o.policy != d.policy {
			d.automation, d.policy = o.automation, o.policy
			return "원 관제탑 정책 변경"
		}
	}
	for _, r := range strings.Split(roles, "") {
		if m, ok := d.team.members[r]; !ok || m.verify(ctx, d) != nil {
			return titles[r] + " 세션 변경"
		}
	}
	return ""
}

func (d *lab) progress(ctx context.Context, view, key string) (string, bool) {
	if view == "designer" && d.plan.External && !d.detached {
		switch key {
		case "1", "2", "a", "status", "", "idle":
			return "", false
		case "interrupt":
		default:
			if _, err := d.observe(ctx); err != nil {
				return err.Error(), true
			}
			if err := d.activity(ctx, controller.ActivityWorking); err != nil {
				return err.Error(), true
			}
			if d.cycling {
				s, err := d.monitor.call(action{Key: "ordinary"})
				if err != nil {
					return err.Error(), true
				}
				d.client.Run(ctx, "set-option", "-t", "lab", "status-right", " "+s.Bar+" ")
			}
			return "일반 대화 중 · 종료 후 idle", true
		}
	}
	op, arg, _ := strings.Cut(key, " ")
	arg = strings.TrimSpace(arg)
	if op != "note" && !(view == "event" && (op == "cycle" || op == "fail")) && arg != "" {
		if view == "event" {
			return "입력 형식 확인 · 의견은 note 뒤에 입력하세요", true
		}
		if op != "done" || view != "b" {
			op = "interrupt"
		}
	}
	switch view {
	case "event":
		switch op {
		case "report", "handoff", "deliver":
			return d.handoffCommand(ctx, key), true
		case "cycle", "scope", "approve", "accept", "pass", "fail", "run", "resume", "apply", "pause", "abort", "timeline", "restart", "note", "status", "":
		case "confirm", "unlink":
			if op == "unlink" && (!d.plan.External || d.detached) {
				return "", false
			}
			if op == "confirm" && len(d.team.pending) == 0 {
				return "", false
			}
			// Stop the run before destroying any of its participants. Closing owned
			// panes must remain possible even after the coordinator has died.
			if s, err := d.monitor.call(action{Key: "abort"}); err == nil {
				d.client.Run(ctx, "set-option", "-t", "lab", "status-right", " "+s.Bar+" ")
			}
			return "", false
		default:
			return "", false
		}
	case "b", "c", "d", "designer":
		if view == "designer" && (!d.plan.External || d.detached) {
			return "", false
		}
		switch op {
		case "1", "2", "a", "status", "":
			return "", false
		case "work", "done":
			if view != "b" {
				op = "interrupt"
			}
		case "note", "interrupt":
		default:
			op = "interrupt"
		}
	default:
		return "", false
	}
	if op == "restart" {
		d.report.reviewed = false
		if err := d.monitor.start(ctx, d.scratch, true); err != nil {
			return err.Error(), true
		}
		op = "status"
	}
	if (op == "note" || op == "fail") && (arg == "" || utf8.RuneCountInString(arg) > 240) {
		if view != "event" {
			d.monitor.call(action{Key: "interrupt"})
		}
		return op + " 뒤에 의견을 1~240자로 입력하세요", true
	}
	if op != "abort" && op != "pause" && op != "interrupt" && op != "note" {
		if reason := d.readiness(ctx); reason != "" {
			if _, err := d.monitor.call(action{Key: "lost", Detail: reason}); err != nil {
				return err.Error(), true
			}
			if op != "done" && op != "timeline" {
				op = "status"
			}
		}
	}
	a := action{Key: op, Detail: arg}
	var s status
	var err error
	if d.cycling || op == "cycle" {
		s, err = d.advance(ctx, a)
	} else {
		s, err = d.monitor.call(a)
	}
	if err != nil {
		return err.Error(), true
	}
	d.client.Run(ctx, "set-option", "-t", "lab", "status-right", " "+s.Bar+" ")
	if view == "event" && (key == "" || key == "status") {
		return s.Text, false
	}
	if s.Active {
		if view == "designer" {
			return s.Bar, true
		}
		return s.Text, true
	}
	if s.Ticket != "" {
		return "\x1e" + s.Ticket + "\n" + s.Text, true
	}
	return fmt.Sprintf("Phase %s · %s", d.plan.Phase, s.Text), true
}
