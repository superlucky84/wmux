package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/store"
)

func TestPhaseCycle(t *testing.T) {
	for _, mode := range []string{"normal", "explain", "design", "requirements", "limit"} {
		t.Run(mode, func(t *testing.T) {
			l := ledger{State: waiting}
			docs := &basis{Phases: []phaseChoice{{"2", "Phase 2 build"}, {"4", "Phase 4 check"}}}
			step := func(op string) status { return l.step(action{Key: op, Basis: docs}) }
			l.step(action{Key: "cycle", Detail: mode, Basis: docs, Phase: "2"})
			if step("fetch").Task != nil || l.Cycle.Version != 0 {
				t.Fatal("pre-approval dispatch")
			}
			step("approve")
			for range 16 {
				c := l.Cycle
				if c.Stage == testGate || c.Stage == exhausted {
					break
				}
				if c.Stage == approval {
					if c.Fixes != 1 {
						t.Fatal("lost revision", c)
					}
					if mode == "requirements" {
						step("approve")
						if c.Stage != approval {
							t.Fatal("requirements auto-approved")
						}
						step("accept")
					}
					step("approve")
					continue
				}
				job := l.step(action{Key: "fetch", Role: c.Stage, Basis: docs}).Task
				if job == nil {
					t.Fatalf("no task %+v", c)
				}
				reply := job.perform()
				bad := reply
				bad.ID = "expired"
				l.step(action{Key: "result", Role: job.Role, Reply: &bad, Basis: docs})
				if c.Stage != job.Role {
					t.Fatal("stale reply accepted")
				}
				l.step(action{Key: "result", Role: job.Role, Reply: &reply, Basis: docs})
			}
			c := l.Cycle
			if mode == "limit" {
				if c.Fixes != 3 || c.Stage != exhausted || c.Feedback == "" || step("approve").Target != "" {
					t.Fatal(c)
				}
				return
			}
			if c.Stage != testGate || c.Fixes != 1 || c.Version < 2 {
				t.Fatal(c)
			}
			if (mode == "normal" && c.DesignCalls != 0) || (mode != "normal" && c.DesignCalls != 1) {
				t.Fatal(c)
			}
			step("approve")
			if c.Phase != "2" {
				t.Fatal("advanced before test")
			}
			step("pass")
			if c.Phase != "4" || c.Stage != approval || c.Fixes != 0 {
				t.Fatal(c)
			}
		})
	}
}

func TestDocumentRevocation(t *testing.T) {
	l := ledger{State: waiting}
	docs := &basis{Phases: []phaseChoice{{"2", "Phase 2"}}}
	call := func(key string) status { return l.step(action{Key: key, Role: "b", Basis: docs, Phase: "2"}) }
	call("cycle")
	call("approve")
	job := call("fetch").Task
	if job == nil {
		t.Fatal("no job")
	}
	reply := job.perform()
	docs.Hashes[0][0]++
	out := l.step(action{Key: "result", Role: "b", Reply: &reply, Basis: docs})
	if !strings.Contains(out.Text, "REQUIREMENTS.md") || l.Cycle.Version != 0 || out.Target != "" {
		t.Fatal(out)
	}
	docs.Phases[0].Number = "3"
	call("approve")
	if l.Cycle.Stage != approval {
		t.Fatal("renumbered")
	}
}

func TestCyclePanes(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip(err)
	}
	for _, mode := range []string{"normal", "explain", "design", "requirements", "limit"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 55*time.Second)
			defer cancel()
			p := samplePlan(t)
			if mode == "design" {
				p.External = false
				p.Designer = store.EventModel{Provider: "codex", Effort: "high"}
			}
			err := withPlan(ctx, &p, func(d *lab) error {
				event := func(key, want string) {
					t.Helper()
					if err := d.ask(t, "event", key, want); err != nil {
						t.Fatal(err)
					}
				}
				wait := func(want string) {
					t.Helper()
					deadline := time.Now().Add(12 * time.Second)
					for {
						err := d.ask(t, "event", "status", want)
						if err == nil {
							return
						}
						if time.Now().After(deadline) {
							t.Fatal(err)
						}
						time.Sleep(150 * time.Millisecond)
					}
				}
				event("cycle "+mode, approval)
				event("approve", "구현 B")
				if mode == "limit" {
					wait(exhausted)
					event("timeline", "수정 3/3")
					event("resume", exhausted)
					return nil
				}
				if mode == "explain" || mode == "requirements" {
					wait("일반 대화 중")
					event("status", "설계 호출 0")
					if err := d.ask(t, "designer", "idle", "일반 대화 종료"); err != nil {
						return err
					}
				}
				if mode == "design" || mode == "requirements" {
					wait("모의 변경 제안")
					event("restart", "재시작")
					event("resume", "수정 1/3")
					if mode == "requirements" {
						event("approve", "accept 동의")
						event("accept", "재승인")
					}
					event("approve", "수정 1/3")
				}
				wait(testGate)
				if mode == "normal" {
					event("status", "설계 호출 0")
					// A changed design invalidates the old pass even after review.
					if err := os.WriteFile(filepath.Join(p.Folder, "DESIGN.md"), []byte("revised"), 0600); err != nil {
						return err
					}
					event("pass", "승인 만료")
					event("approve", approval)
					event("scope", "재확인")
					event("approve", "수정 1/3")
					wait(testGate)
					event("fail 빈 목록 보완", "수정 2/3")
					wait(testGate)
					event("pass", "Phase 4")
					event("status", approval)
					event("approve", "구현 B")
					wait(testGate)
					event("pass", complete)
					event("status", "설계 호출 0")
				} else {
					event("status", "설계 호출 1")
				}
				for _, r := range []string{"b", "c"} {
					out, err := d.client.Run(ctx, "capture-pane", "-p", "-S", "-", "-t", d.team.members[r].pane.ID)
					if err != nil || !strings.Contains(out, "빈 목록") {
						t.Fatal(out, err)
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDesignQuestionPrivacy(t *testing.T) {
	c := phaseRun{Phase: "2", Stage: "d", Docs: basis{Phases: []phaseChoice{{"2", "Phase 2"}}}, Code: "private draft", Feedback: "private feedback", Question: "빈 목록은?"}
	l := ledger{State: "cycle", Note: "private note", Cycle: &c}
	job := l.dispatch("d")
	if job == nil || job.Note != "" || job.Code != "" || job.Feedback != "" || job.Question != c.Question {
		t.Fatal(job)
	}
}

func TestPhasePauseAndScope(t *testing.T) {
	l := ledger{State: waiting}
	docs := &basis{Phases: []phaseChoice{{"2", "Phase 2"}}}
	step := func(key string) status { return l.step(action{Key: key, Basis: docs, Phase: "2", Role: "b"}) }
	step("cycle")
	step("approve")
	job := step("fetch").Task
	step("pause")
	reply := job.perform()
	submit := func(role string) { l.step(action{Key: "result", Role: role, Reply: &reply, Basis: docs}) }
	submit("b")
	if l.State != paused || l.Cycle.Version != 0 {
		t.Fatal(l.Cycle)
	}
	step("resume")
	fresh := step("fetch").Task
	submit("b")
	reply = fresh.perform()
	submit("c")
	reply.Version++
	submit("b")
	if l.Cycle.Version != 0 || l.Held != 4 {
		t.Fatal(l.Cycle, l.Held)
	}
	docs.Hashes[0][0]++
	step("status")
	step("scope")
	if step("approve").Target != "" {
		t.Fatal("missing explicit requirement approval")
	}
	step("accept")
	if step("approve").Target != "b" {
		t.Fatal("cannot renew scope")
	}
	step("abort")
	if step("resume").Target != "" {
		t.Fatal("restarted aborted cycle")
	}
}
