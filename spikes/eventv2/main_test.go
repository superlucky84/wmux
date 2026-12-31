package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 3 && (os.Args[1] == "view" || os.Args[1] == "monitor") {
		main()
		return
	}
	os.Exit(m.Run())
}

func TestTwoViews(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	err := withLab(ctx, func(d *lab) error {
		before, err := d.svc.Snapshot(ctx)
		if err != nil {
			return err
		}
		ask := func(name, key, want string) error { return d.ask(t, name, key, want) }
		pane := d.original.binding.PaneID
		for _, from := range []string{"ordinary", "event"} {
			if err = ask(from, "a", "일반 대화 중"); err != nil {
				return err
			}
			out, e := d.client.Run(ctx, "display-message", "-p", "-t", "lab:", "#{pane_id}")
			if e != nil || strings.TrimSpace(out) != pane {
				return fmt.Errorf("jump from %s: %q %v", from, out, e)
			}
			if err = ask("designer", "2", "일반 대화 중"); err != nil {
				return err
			}
		}
		if err = ask("event", "send", "전달 보류"); err != nil {
			return err
		}
		after, err := d.svc.Snapshot(ctx)
		if err != nil {
			return err
		}
		if before.Seq != after.Seq || len(after.Towers) != 1 || len(after.Towers[0].Sessions) != 1 {
			return fmt.Errorf("membership mutated")
		}
		if err = d.svc.SetAutomationPaused(ctx, d.original.owner, true, "test"); err != nil {
			return err
		}
		if err = ask("event", "send", "일시정지"); err != nil {
			return err
		}
		if err = d.svc.SetAutomationPaused(ctx, d.original.owner, false, ""); err != nil {
			return err
		}
		if _, err = d.svc.SetSharing(ctx, d.original.owner, false); err != nil {
			return err
		}
		if err = ask("event", "send", "공유 꺼짐"); err != nil {
			return err
		}
		if _, err = d.svc.SetSharing(ctx, d.original.owner, true); err != nil {
			return err
		}
		for _, step := range [][3]string{
			{"designer", "idle", "모의 전달 가능"},
			{"event", "send", "명시적 응답 대기"},
			{"ordinary", "status", "설계 요청 처리 중"},
			{"designer", "reply", "응답 미반영"},
			{"designer", "report", "명시적 응답 수락"},
			{"designer", "report", "응답 미반영"},
			{"event", "status", "응답 1회 확인"},
		} {
			if err = ask(step[0], step[1], step[2]); err != nil {
				return err
			}
		}
		bar, e := d.client.Run(ctx, "show-options", "-t", "lab", "-v", "status-right")
		if e != nil || !strings.Contains(bar, "응답 1회 확인") {
			return fmt.Errorf("shared status %q: %v", bar, e)
		}
		if err = d.svc.Verify(ctx, d.original.owner, d.original.ref, &d.original.binding); err != nil {
			return err
		}
		swap := func(id string) error {
			_, e := d.client.Run(ctx, "set-option", "-p", "-t", pane, "@fixture_thread", id)
			return e
		}
		if err = swap("different"); err != nil {
			return err
		}
		if err = ask("event", "a", "연결 중단"); err != nil {
			return err
		}
		if err = swap(d.original.binding.NativeConversationID); err != nil {
			return err
		}
		if _, err = d.svc.Exclude(ctx, d.original.owner, d.original.ref, "test"); err != nil {
			return err
		}
		if err = ask("event", "a", "연결 중단"); err != nil {
			return err
		}
		_, err = d.svc.Rejoin(ctx, d.original.owner, d.original.ref.SessionID, d.original.binding)
		if err != nil {
			return err
		}
		if err = ask("event", "a", "연결 중단"); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (d *lab) ask(t *testing.T, name, key, want string) error {
	c, e := net.DialTimeout("unix", filepath.Join(d.scratch, "control.sock"), time.Second)
	if e != nil {
		return e
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	fmt.Fprintln(c, name, key)
	data, e := io.ReadAll(c)
	if e != nil {
		return e
	}
	t.Logf("%s %s → %s", name, key, strings.TrimSpace(string(data)))
	if !strings.Contains(string(data), want) {
		return fmt.Errorf("want %q in %s", want, data)
	}
	return nil
}

func TestSplitDesignerAndPauseCycle(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip(err)
	}
	ctx := t.Context()
	err := withLab(ctx, func(d *lab) error {
		id := d.original.binding.PaneID
		if _, err := d.client.Run(ctx, "split-window", "-t", id, "sleep", "60"); err != nil {
			return err
		}
		if err := d.ask(t, "event", "a", "일반 대화 중"); err != nil {
			return err
		}
		out, err := d.client.Run(ctx, "display-message", "-p", "-t", "lab:", "#{pane_id}")
		if err != nil || strings.TrimSpace(out) != id {
			t.Errorf("wrong pane %s: %v", out, err)
		}
		if err := d.ask(t, "designer", "idle", "전달 가능"); err != nil {
			return err
		}
		if err := d.ask(t, "event", "send", "응답 대기"); err != nil {
			return err
		}
		for _, pause := range []bool{true, false} {
			if err := d.svc.SetAutomationPaused(ctx, d.original.owner, pause, "test"); err != nil {
				return err
			}
		}
		return d.ask(t, "designer", "report", "응답 미반영")
	})
	if err != nil {
		t.Fatal(err)
	}
}
