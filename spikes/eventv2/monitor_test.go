package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMonitorRecovery(t *testing.T) {
	dir := t.TempDir()
	var m monitor
	if err := m.start(t.Context(), dir, false); err != nil {
		t.Fatal(err)
	}
	defer m.close()
	call := func(key, detail, want string) status {
		t.Helper()
		s, err := m.call(action{Key: key, Detail: detail})
		if err != nil || !strings.Contains(s.Text, want) {
			t.Fatalf("%s: %v %#v", key, err, s)
		}
		return s
	}
	call("run", "", "B 요청")
	old := call("work", "", "B 처리 중").Ticket
	if old == "" {
		t.Fatal("no receipt")
	}
	call("status", "", "B 처리 중")
	call("note", "빈 목록도 검사", "개입")
	call("done", old, "보류 1")
	call("resume", "", "빈 목록도 검사")
	current := call("work", "", "B 처리 중").Ticket
	if current == old {
		t.Fatal("receipt reused")
	}
	call("done", old, "보류 2")
	call("done", current, "결과 확인 대기")
	call("pause", "", "일시정지")
	call("apply", "", "반영 0")
	call("resume", "", "B 요청")
	current = call("work", "", "B 처리 중").Ticket
	pid := m.cmd.Process.Pid
	if err := m.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.call(action{Key: "done", Detail: current}); err == nil {
		t.Fatal("dead monitor replayed")
	}
	if err := m.start(t.Context(), dir, true); err != nil {
		t.Fatal(err)
	}
	if m.cmd.Process.Pid == pid {
		t.Fatal("monitor did not restart")
	}
	call("status", "", "재시작")
	call("done", current, "반영 0")
	call("run", "", "재시작")
	call("resume", "", "B 요청")
	next := call("work", "", "B 처리 중").Ticket
	call("done", next, "결과 확인 대기")
	call("apply", "", "반영 1")
	call("done", next, "반영 1")
	call("abort", "", "반영 1")
	if err := m.start(t.Context(), dir, true); err != nil {
		t.Fatal(err)
	}
	call("resume", "", "반영 1")
	if err := os.WriteFile(filepath.Join(dir, "progress", "monitor.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.start(t.Context(), dir, true); err == nil {
		t.Fatal("corrupt state accepted")
	}
}

func TestMonitorStop(t *testing.T) {
	var m monitor
	if err := m.start(t.Context(), t.TempDir(), false); err != nil {
		t.Fatal(err)
	}
	defer m.close()
	if _, err := m.call(action{Key: "run"}); err != nil {
		t.Fatal(err)
	}
	s, err := m.call(action{Key: "work"})
	if err != nil || s.Ticket == "" {
		t.Fatal(s, err)
	}
	for _, a := range []action{{Key: "abort"}, {Key: "done", Detail: s.Ticket}, {Key: "resume"}, {Key: "apply"}} {
		out, err := m.call(a)
		if err != nil || !strings.Contains(out.Text, "중단됨") || !strings.Contains(out.Text, "반영 0") {
			t.Fatal(out, err)
		}
	}
}

func TestMonitorPanes(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	p := samplePlan(t)
	err := withPlan(ctx, &p, func(d *lab) error {
		id := d.team.members["b"].pane.ID
		event := func(key, want string) {
			t.Helper()
			if err := d.ask(t, "event", key, want); err != nil {
				t.Fatal(err)
			}
		}
		worker := func(key, want string) {
			t.Helper()
			if _, err := d.client.Run(ctx, "send-keys", "-t", id, key, "Enter"); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(4 * time.Second)
			for {
				out, err := d.client.Run(ctx, "capture-pane", "-p", "-t", id)
				if err != nil || time.Now().After(deadline) {
					t.Fatal(out, err)
				}
				if strings.Contains(out, want) {
					return
				}
				time.Sleep(40 * time.Millisecond)
			}
		}
		event("run", "B 요청")
		event("4", "")
		worker("work", "B 처리 중")
		event("status", "B 처리 중")
		worker("잠시 멈춰 줘", "직접 개입")
		event("resume", "B 요청")
		worker("done", "보류 1")
		event("restart", "재시작")
		if err := d.team.members["b"].verify(ctx, d); err != nil {
			return err
		}
		event("resume", "B 요청")
		for _, pause := range []bool{true, false} {
			if err := d.svc.SetAutomationPaused(ctx, d.original.owner, pause, "test"); err != nil {
				return err
			}
		}
		event("apply", "원 관제탑 정책 변경")
		event("timeline", "B 요청 #3")
		event("note 빈 목록도 검사", "의견 개입")
		event("resume", "B 요청")
		worker("work", "빈 목록도 검사")
		worker("done", "결과 확인 대기")
		event("apply", "반영 1")
		event("restart", "반영 1")
		event("timeline", "모의 반영 완료")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = withPlan(ctx, &p, func(d *lab) error {
		event := func(key, want string) {
			t.Helper()
			if err := d.ask(t, "event", key, want); err != nil {
				t.Fatal(err)
			}
		}
		event("run", "B 요청")
		_, err := d.client.Run(ctx, "set-option", "-p", "-t", d.original.binding.PaneID, "@fixture_thread", "different")
		if err != nil {
			return err
		}
		event("status", "연결 확인 필요")
		event("resume", "연결 확인 필요")
		event("stop", "종료 예정")
		event("confirm", "종료 완료")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
