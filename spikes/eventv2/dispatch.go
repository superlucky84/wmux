package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
)

// Disposable lab sockets are relative to the 0700 scratch directory. The
// normal controller never receives an instruction or a terminal keystroke.
type delivery struct {
	Task   *task
	Update string
}

func serveRole(name string) (net.Listener, error) {
	ln, err := net.Listen("unix", name+".sock")
	if err != nil {
		return nil, err
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.SetDeadline(time.Now().Add(3 * time.Second))
			var msg delivery
			err = json.NewDecoder(conn).Decode(&msg)
			conn.Close()
			if err != nil {
				continue
			}
			if name == "event" {
				fmt.Printf("\n%s\n› ", msg.Update)
				continue
			}
			j := msg.Task
			if j == nil || !(j.Role == name || name == "designer" && j.Role == "d") {
				continue
			}
			fmt.Printf("\n%s · 모의 sum.go · v%d · 수정 %d/3\n", j.Title, j.Version, j.Fixes)
			for _, line := range []string{j.Feedback, j.Question, j.Answer, j.Note, j.Code} {
				if line != "" {
					fmt.Println(printable(line))
				}
			}
			r := j.perform()
			fmt.Printf("→ %s · %s\n› ", r.Kind, r.Text)
			data, err := json.Marshal(r)
			if err != nil {
				continue
			}
			out, err := net.DialTimeout("unix", "control.sock", time.Second)
			if err != nil {
				continue
			}
			out.SetWriteDeadline(time.Now().Add(time.Second))
			fmt.Fprintf(out, "result %s %s\n", name, data)
			out.Close()
		}
	}()
	return ln, nil
}

func (d *lab) push(name string, msg delivery) error {
	conn, err := net.DialTimeout("unix", d.scratch+"/"+name+".sock", time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetWriteDeadline(time.Now().Add(time.Second))
	return json.NewEncoder(conn).Encode(msg)
}

func (d *lab) baseline() *basis {
	v, err := inspectPlan(*d.plan)
	if err != nil {
		return nil
	}
	return &basis{Hashes: v.hashes, Phases: v.Phases}
}

// All callbacks re-enter the single control loop. Before dispatch and on
// return, check the document snapshot as well as the identities of the panes.
func (d *lab) advance(ctx context.Context, a action) (status, error) {
	a.Phase = d.plan.Phase
	a.Basis = d.baseline()
	s, err := d.monitor.call(a)
	if err != nil {
		return s, err
	}
	if s.Active {
		d.cycling = true
	}
	if s.Target == "" {
		return s, nil
	}
	name := s.Target
	if name == "d" && d.plan.External {
		o, e := d.observe(ctx)
		if e != nil {
			return d.monitor.call(action{Key: "lost", Detail: "외부 설계자 식별 실패"})
		}
		if o.activity != controller.ActivityIdle {
			s.Text += "\n일반 대화 중 · A 창에서 idle 입력 후 전달"
			s.Bar = "설계 대기 · 일반 대화 중"
			return s, nil
		}
		name = "designer"
	}
	if reason := d.readiness(ctx); reason != "" {
		return d.monitor.call(action{Key: "lost", Detail: reason})
	}
	sent, e := d.monitor.call(action{Key: "fetch", Role: s.Target, Basis: d.baseline()})
	if e != nil || sent.Task == nil {
		return sent, e
	}
	if e = d.push(name, delivery{Task: sent.Task}); e != nil {
		return d.monitor.call(action{Key: "lost", Detail: "전달 불명 · 자동 재시도 차단"})
	}
	return sent, nil
}

func (d *lab) callback(ctx context.Context, line string) {
	if !d.cycling {
		return
	}
	role, raw, _ := strings.Cut(line, " ")
	if role == "designer" && d.plan.External {
		role = "d"
	} else if role != "b" && role != "c" && (role != "d" || d.plan.External) {
		return
	}
	var reply answer
	if json.Unmarshal([]byte(raw), &reply) != nil {
		return
	}
	a := action{Key: "result", Role: role, Reply: &reply}
	if reason := d.readiness(ctx); reason != "" {
		a = action{Key: "lost", Detail: reason}
	}
	s, err := d.advance(ctx, a)
	if err != nil {
		s = status{Text: err.Error(), Bar: "관제 연결 확인 필요"}
	}
	d.client.Run(ctx, "set-option", "-t", "lab", "status-right", " "+s.Bar+" ")
	_ = d.push("event", delivery{Update: s.Text})
}
