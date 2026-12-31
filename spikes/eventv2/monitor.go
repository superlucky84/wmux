package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/superlucky84/wmux/internal/store"
)

// This process owns the mock dispatch ledger only. Each role runs its own fixture.
// A lease lives only in memory and can never survive a coordinator restart.
const (
	waiting    = "시작 대기"
	dispatched = "B 요청"
	running    = "B 처리 중"
	review     = "결과 확인 대기"
	paused     = "일시정지"
	stopped    = "중단됨"
	applied    = "모의 반영 완료"
)

type ledger struct {
	Completed                   []string
	Cycle                       *phaseRun
	State, Reason, Note         string
	Attempt, Held, Applied, Seq int
	History                     []string
	ticket                      string
}
type action struct {
	Key, Detail, Role, Phase string
	Basis                    *basis
	Reply                    *answer
}
type status struct {
	Basis                     *basis
	Active                    bool
	Text, Bar, Ticket, Target string
	Task                      *task
}

func (l *ledger) log(line string) {
	l.Seq++
	l.History = append(l.History, fmt.Sprintf("%02d  %s", l.Seq, line))
	if len(l.History) > 12 {
		l.History = l.History[1:]
	}
}
func (l *ledger) valid() bool {
	if l.Seq < 1 || len(l.History) != min(12, l.Seq) || l.Held < 0 || l.Attempt < 0 {
		return false
	}
	if l.Cycle != nil {
		return l.Cycle.Phase != "" && l.Cycle.Fixes >= 0 && l.Cycle.Fixes <= 3 && (l.State == "cycle" || l.State == paused || l.State == stopped)
	}
	switch l.State {
	case waiting:
		return l.Attempt == 0 && l.Applied == 0
	case stopped, paused:
		return l.Applied == 0
	case running, dispatched, review:
		return l.Attempt > 0 && l.Applied == 0
	case applied:
		return l.Attempt > 0 && l.Applied == 1
	}
	return false
}
func (l *ledger) terminal() bool {
	return l.State == applied || l.State == stopped || l.Cycle != nil && (l.Cycle.Stage == exhausted || l.Cycle.Stage == complete)
}
func (l *ledger) hold(why string) {
	if l.terminal() || l.State == paused && why == l.Reason {
		return
	}
	if l.Cycle != nil {
		l.Cycle.ticket = ""
	}
	if l.State == review {
		l.Held++
	}
	l.State, l.Reason, l.ticket = paused, why, ""
	l.log("일시정지 · " + why)
}
func (l *ledger) step(a action) status {
	if a.Key == "record" {
		return l.record()
	}
	if a.Key == "cycle" || l.Cycle != nil {
		return l.cycleStep(a)
	}
	var result status
	switch a.Key {
	case "run", "resume":
		if a.Key == "run" && l.State == waiting || a.Key == "resume" && l.State == paused {
			l.Attempt++
			l.State, l.Reason, l.ticket = dispatched, "B 창에서 work", ""
			l.log(fmt.Sprintf("B 요청 #%d · 합계 함수", l.Attempt))
		}
	case "work":
		if l.State == dispatched {
			l.State, l.Reason = running, "B 창에서 done"
			l.ticket = rand.Text()
			result.Ticket = l.ticket
			l.log("B 처리 중")
		}
	case "done":
		if l.State != running || l.ticket == "" || a.Detail != l.ticket {
			l.Held++
			l.log("이전·중복 응답 보류 · 미반영")
		} else {
			l.ticket = ""
			l.State, l.Reason = review, "2 + 3 = 5 · apply 확인"
			l.log("B 결과 도착 · 미반영")
		}
	case "apply":
		if l.State == review {
			l.State, l.Reason, l.Applied = applied, "파일 변경 없음", 1
			l.log("사용자 확인 · 모의 반영 완료")
		}
	case "pause":
		l.hold("사용자 요청 · resume 재개")
	case "lost":
		l.hold("연결 확인 필요 · " + a.Detail)
	case "interrupt":
		l.hold("직접 개입 · resume 재개")
	case "note":
		if !l.terminal() && a.Detail != "" {
			l.Note = printable(a.Detail)
			l.hold("의견 개입 · resume 재개")
			l.log("의견 갱신")
		}
	case "abort":
		if !l.terminal() {
			if l.State == review {
				l.Held++
			}
			l.State, l.Reason, l.ticket = stopped, "사용자 중단 · 재개 불가", ""
			l.log("중단됨")
		}
	}
	result.Bar = fmt.Sprintf("%s · 보류 %d · 반영 %d", l.State, l.Held, l.Applied)
	result.Text = fmt.Sprintf("%s · %s · 시도 %d · 수정 0", result.Bar, l.Reason, l.Attempt)
	if l.Note != "" {
		result.Text += "\n의견 · " + l.Note
	}
	if a.Key == "timeline" {
		result.Text += "\n" + strings.Join(l.History, "\n")
	}
	return result
}

// Save before acknowledging. Losing a reply never causes an automatic retry.
func coordinate(recovering bool) error {
	const file = "progress/monitor.json"
	var l ledger
	if recovering {
		ok, err := store.ReadPrivateJSON(file, &l)
		if err != nil || !ok || !l.valid() {
			return errors.New("복구 기록 없음 또는 손상")
		}
		if !l.terminal() {
			l.hold("재시작 · 확인 후 resume")
		}
		l.log("관제 프로세스 재시작")
	} else {
		l.State, l.Reason = waiting, "run 모의 시작"
		l.log("구성 확인 · 자동 진행 잠금")
	}
	if err := store.WritePrivateJSON(file, l); err != nil {
		return err
	}
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	if err := out.Encode(status{Text: "ready"}); err != nil {
		return err
	}
	for {
		var a action
		if err := in.Decode(&a); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		seq := l.Seq
		s := l.step(a)
		if l.Seq != seq {
			if err := store.WritePrivateJSON(file, l); err != nil {
				return err
			}
		}
		if err := out.Encode(s); err != nil {
			return err
		}
	}
}

// The lab's serial command loop is the sole caller. The parent retains pane
// ownership across restarts; the monitor has no access to the tmux API.
type monitor struct {
	cmd *exec.Cmd
	in  *json.Encoder
	out *json.Decoder
}

func (m *monitor) close() {
	if m.cmd != nil {
		_ = m.cmd.Process.Kill()
		_ = m.cmd.Wait()
		*m = monitor{}
	}
}
func (m *monitor) start(ctx context.Context, dir string, recovering bool) error {
	m.close()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	mode := "init"
	if recovering {
		mode = "recover"
	}
	cmd := exec.CommandContext(ctx, exe, "monitor", mode)
	cmd.Dir = dir
	cmd.Env = []string{"LANG=C", "WMUX_LAB_MONITOR=1"}
	w, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	r, err := cmd.StdoutPipe()
	if err != nil {
		w.Close()
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	m.cmd, m.in, m.out = cmd, json.NewEncoder(w), json.NewDecoder(r)
	timer := m.watchdog()
	defer timer.Stop()
	var ready status
	if err = m.out.Decode(&ready); err != nil || ready.Text != "ready" {
		m.close()
		return errors.New("진행 기록 확인 실패 · 자동 복구 차단")
	}
	return nil
}

// Bound only the local IPC exchange, never the user's phase or waiting time.
func (m *monitor) watchdog() *time.Timer {
	process := m.cmd.Process
	return time.AfterFunc(3*time.Second, func() { _ = process.Kill() })
}

func (m *monitor) call(a action) (status, error) {
	if m.cmd != nil {
		timer := m.watchdog()
		defer timer.Stop()
	}
	var s status
	if m.cmd == nil || m.in.Encode(a) != nil || m.out.Decode(&s) != nil {
		m.close()
		return status{}, errors.New("관제 프로세스 연결 중단 · restart로 확인")
	}
	return s, nil
}
