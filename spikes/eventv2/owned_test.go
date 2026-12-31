package main

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestOwned(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	err := withLab(ctx, func(d *lab) error {
		run := func(args ...string) string {
			out, e := d.client.Run(ctx, args...)
			if e != nil {
				t.Fatal(e)
			}
			return strings.TrimSpace(out)
		}
		for _, roles := range []string{"bc", "dbc"} {
			var team crew
			if err := team.create(ctx, d, roles); err != nil {
				return err
			}
			if len(team.members) != len(roles) || team.create(ctx, d, roles) == nil {
				t.Fatal("wrong size or duplicate creation")
			}
			for _, r := range strings.Split(roles, "") {
				if _, err := team.control(ctx, d, r); err != nil {
					return err
				}
				if run("display-message", "-p", "-t", "lab:", "#{pane_id}") != team.members[r].pane.ID {
					t.Fatal("wrong target")
				}
			}
			id := team.members["b"].pane.ID
			run("send-keys", "-t", id, "work", "Enter")
			deadline := time.Now().Add(4 * time.Second)
			for !strings.Contains(run("capture-pane", "-p", "-t", id), "2 + 3 = 5") {
				if time.Now().After(deadline) {
					t.Fatal("no worker response on owned terminal")
				}
				time.Sleep(30 * time.Millisecond)
			}
			if _, err := team.control(ctx, d, "stop-b"); err != nil {
				return err
			}
			if _, err := team.control(ctx, d, "confirm"); err != nil {
				return err
			}
			if _, err := d.client.Pane(ctx, id); err == nil {
				t.Fatal("stopped pane still present")
			}
			if _, ok := team.members["b"]; ok {
				t.Fatal("individual stop failed")
			}
			extra := run("split-window", "-dP", "-F", "#{pane_id}", "-t", team.members["c"].pane.ID, "sleep", "90")
			if _, err := team.control(ctx, d, "stop"); err != nil {
				return err
			}
			if _, err := team.control(ctx, d, "confirm"); err != nil {
				return err
			}
			if len(team.members) != 0 {
				t.Fatal("team stop failed")
			}
			if _, err := d.client.Pane(ctx, extra); err != nil {
				return err
			}
			if _, err := d.observe(ctx); err != nil {
				return err
			}
		}
		var team crew
		if team.create(ctx, d, "bx") == nil || len(team.members) != 1 {
			t.Fatal("partial launch untracked")
		}
		if _, err := team.control(ctx, d, "stop"); err != nil {
			return err
		}
		id := team.members["b"].pane.ID
		run("respawn-pane", "-k", "-t", id, "sleep", "90")
		if _, err := team.control(ctx, d, "confirm"); err == nil {
			t.Fatal("accepted replacement")
		}
		if _, err := team.control(ctx, d, "b"); err == nil {
			t.Fatal("jumped to replacement")
		}
		_, err := d.client.Pane(ctx, id)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCrewPreview(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	err := withLab(ctx, func(d *lab) error {
		for _, step := range [][2]string{{"new", "생성 · dbc"}, {"team", "중복 생성 차단"}, {"send", "전달 보류"}, {"b", ""}, {"stop", "C 리뷰어"}, {"cancel", "종료 취소"}, {"confirm", "대상부터"}, {"stop-b", "B 구현자"}, {"confirm", "종료 완료 · b"}, {"stop", "D 새 설계자"}, {"confirm", "종료 완료 · d, c"}} {
			if err := d.ask(t, "event", step[0], step[1]); err != nil {
				return err
			}
		}
		_, err := d.observe(ctx)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
