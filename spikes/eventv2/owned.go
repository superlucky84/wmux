package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/superlucky84/wmux/internal/tmux"
)

// Only the preview's serial command loop mutates this inventory.
type crew struct {
	members map[string]member
	pending []string
}
type member struct {
	pane  tmux.Pane
	token string
}

var changed = errors.New("소유권 확인 실패 · 조작 보류")

func (c *crew) create(ctx context.Context, d *lab, roles string) error {
	if c.members != nil {
		return errors.New("이미 생성 시도함 · 중복 생성 차단")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	c.members = map[string]member{}
	for _, role := range strings.Split(roles, "") {
		if !strings.Contains("dbc", role) || c.members[role].token != "" {
			return errors.New("잘못된 역할")
		}
		server, e := d.client.Server(ctx)
		if e != nil || server.Key() != d.original.binding.TmuxServer {
			return changed
		}
		args := []string{"new-window", "-dP", "-F", "#{pane_id} #{window_id} #{pane_pid}", "-t", "lab:", "-c", d.scratch, "-n", role}
		if d.plan != nil {
			args = append(args, "-e", "WMUX_V2_CONFIGURED=1")
		}
		out, e := d.client.Run(ctx, append(args, exe, "view", role)...)
		if e != nil {
			return e
		}
		fields := strings.Fields(out)
		if len(fields) != 3 {
			return changed
		}
		p, e := d.client.Pane(ctx, fields[0])
		if e != nil || p.WindowID != fields[1] || strconv.Itoa(p.PID) != fields[2] || p.Started == "" || p.SessionName != "lab" || p.Dead {
			return changed
		}
		m := member{p, rand.Text()}
		c.members[role] = m
		if _, e = d.client.Run(ctx, "set-option", "-p", "-t", p.ID, "@fixture_owner", m.token); e != nil {
			return e
		}
	}
	return nil
}

func (m member) verify(ctx context.Context, d *lab) error {
	srv, err := d.client.Server(ctx)
	if err != nil || srv.Key() != d.original.binding.TmuxServer {
		return changed
	}
	p, err := d.client.Pane(ctx, m.pane.ID)
	if err != nil || p.Dead || p.PID != m.pane.PID || p.Started != m.pane.Started || p.WindowID != m.pane.WindowID || p.SessionID != m.pane.SessionID {
		return changed
	}
	out, err := d.client.Run(ctx, "show-options", "-pv", "-t", p.ID, "@fixture_owner")
	if err != nil || strings.TrimSpace(out) != m.token {
		return changed
	}
	return nil
}

func (m member) act(ctx context.Context, d *lab, stop bool) error {
	if err := m.verify(ctx, d); err != nil {
		return err
	}
	p := m.pane
	// Repeat the volatile checks in the server's command queue. Never kill
	// an entire window: it might now contain unrelated panes.
	guard := fmt.Sprintf("#{&&:#{==:#{@fixture_owner},%s},#{&&:#{==:#{pane_pid},%d},#{==:#{window_id},%s}}}", m.token, p.PID, p.WindowID)
	action := "select-window -t " + p.WindowID + " ; select-pane -t " + p.ID
	if stop {
		action = "kill-pane -t " + p.ID
	}
	out, err := d.client.Run(ctx, "if-shell", "-F", "-t", p.ID, guard, action, "display-message -p refused")
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) != "" {
		return changed
	}
	return nil
}

func (c *crew) control(ctx context.Context, d *lab, key string) (string, error) {
	pending := c.pending
	c.pending = nil
	if key == "confirm" {
		if len(pending) == 0 {
			return "", errors.New("종료 대상부터 확인하세요")
		}
		for _, r := range pending {
			if err := c.members[r].verify(ctx, d); err != nil {
				return "", err
			}
		}
		for _, r := range pending {
			if err := c.members[r].act(ctx, d, true); err != nil {
				return "", err
			}
			delete(c.members, r)
		}
		return "종료 완료 · " + strings.Join(pending, ", "), nil
	}
	if m, ok := c.members[key]; ok {
		return "", m.act(ctx, d, false)
	}
	var list []string
	var targets []string
	for _, r := range []string{"d", "b", "c"} {
		m, ok := c.members[r]
		if !ok || key != "stop" && key != "stop-"+r {
			continue
		}
		if err := m.verify(ctx, d); err != nil {
			return "", err
		}
		list = append(list, titles[r]+" "+m.pane.ID)
		targets = append(targets, r)
	}
	if len(targets) == 0 {
		return "", errors.New("대상 없음")
	}
	c.pending = targets
	return "종료 예정 · " + strings.Join(list, ", ") + " · 확정 시 모의 작업 중단 · confirm 확인 / cancel 취소", nil
}
