package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/tmux"
)

// Only this standalone process creates the test tower. The V2 side never
// invites, transfers or writes to the controller or an agent's terminal.
type lab struct {
	report     handoff
	cycling    bool
	lastDocs   preview
	pendingID  string
	automation int64
	policy     int
	monitor    monitor
	detached   bool
	plan       *plan
	scratch    string
	db         *sql.DB
	team       crew
	client     tmux.Client
	svc        *controller.Service
	original   identity
	windows    map[string]string
	bridge     link
	delivered  receipt
}

func (d *lab) observe(ctx context.Context) (observation, error) {
	a := d.original
	server, err := d.client.Server(ctx)
	if err != nil || server.Key() != a.binding.TmuxServer {
		return observation{}, tmux.ErrServerChanged
	}
	pane, err := d.client.Pane(ctx, a.binding.PaneID)
	if err != nil {
		return observation{}, err
	}
	if pane.Dead || pane.PID != a.binding.PanePID || pane.Started != a.binding.PaneStarted || pane.CWD != d.scratch || pane.WindowID != d.windows["designer"] {
		return observation{}, controller.ErrBindingChanged
	}
	// A fixture-only signal for changing conversations inside the same process.
	thread, err := d.client.Run(ctx, "show-options", "-p", "-v", "-t", pane.ID, "@fixture_thread")
	if err != nil || strings.TrimSpace(thread) != a.binding.NativeConversationID {
		return observation{}, controller.ErrBindingChanged
	}
	c, err := d.svc.SessionContinuation(ctx, a.owner, a.ref.SessionID)
	if err != nil {
		return observation{}, err
	}
	if c.Active != a.ref || c.Last != a.binding || c.ProjectRoot != a.project {
		return observation{}, controller.ErrBindingChanged
	}
	// Pausing and resuming does not change the ordinary sharing generation.
	var automation int64
	if err := d.db.QueryRowContext(ctx, "SELECT coalesce(max(seq),0) FROM events WHERE controller_id=? AND kind='controller.automation'", a.owner).Scan(&automation); err != nil {
		return observation{}, err
	}
	towers, err := d.svc.Towers(ctx)
	if err != nil {
		return observation{}, err
	}
	for _, t := range towers {
		if t.ID == a.owner {
			return observation{who: a, automation: automation, sharing: t.SharingEnabled, policy: t.PolicyGeneration, paused: t.AutomationPaused, activity: c.Activity}, nil
		}
	}
	return observation{}, controller.ErrStaleMembership
}

func (d *lab) activity(ctx context.Context, state controller.Activity) error {
	_, err := d.svc.RecordObservation(ctx, d.original.owner, controller.Observation{Ref: d.original.ref, SourceEventID: rand.Text(), Activity: state})
	return err
}

func (d *lab) setup(ctx context.Context, root, exe string) error {
	d.scratch = root
	project := root
	if d.plan != nil {
		project = d.plan.Project
	}
	d.windows = map[string]string{}
	for _, name := range []string{"ordinary", "event", "designer"} {
		args := []string{"new-window", "-d", "-t", "lab:"}
		if name == "ordinary" {
			args = []string{"-f", "/dev/null", "new-session", "-d", "-s", "lab"}
		}
		if d.plan != nil {
			args = append(args, "-e", "WMUX_V2_CONFIGURED=1")
		}
		args = append(args, "-P", "-F", "#{window_id} #{pane_id}", "-c", root, "-n", name, exe, "view", name)
		out, err := d.client.Run(ctx, args...)
		if err != nil {
			return err
		}
		win, pane, ok := strings.Cut(strings.TrimSpace(out), " ")
		if !ok {
			return fmt.Errorf("unexpected window %q", out)
		}
		d.windows[name] = win
		if name == "designer" {
			d.original.binding.PaneID = pane
		}
	}
	srv, err := d.client.Server(ctx)
	if err != nil {
		return err
	}
	p, err := d.client.Pane(ctx, d.original.binding.PaneID)
	if err != nil {
		return err
	}
	tower, err := d.svc.CreateController(ctx, controller.Controller{Name: "일반 관제탑", TmuxServer: srv.Key()})
	if err != nil {
		return err
	}
	b := controller.Binding{TmuxServer: srv.Key(), PaneID: p.ID, PanePID: p.PID, PaneStarted: p.Started, NativeConversationID: rand.Text()}
	if _, err = d.client.Run(ctx, "set-option", "-p", "-t", p.ID, "@fixture_thread", b.NativeConversationID); err != nil {
		return err
	}
	if _, err = d.client.Run(ctx, "set-option", "-t", "lab", "status-right-length", "48"); err != nil {
		return err
	}
	ref, err := d.svc.Invite(ctx, tower.ID, "A", "fake", b)
	if err != nil {
		return err
	}
	d.original = identity{tower.ID, project, ref, b}
	if err = d.svc.SetProjectRoot(ctx, ref.SessionID, project); err != nil {
		return err
	}
	if _, err = d.svc.SetSharing(ctx, tower.ID, true); err != nil {
		return err
	}
	if err = d.activity(ctx, controller.ActivityWorking); err != nil {
		return err
	}
	o, err := d.observe(ctx)
	if err != nil {
		return err
	}
	if d.plan != nil {
		roles := "dbc"
		if d.plan.External {
			if !d.bridge.connect("event", project, o.who) {
				return errors.New("설계자 연결 예약 실패")
			}
			roles = "bc"
			d.automation, d.policy = o.automation, o.policy
		}
		if err := d.team.create(ctx, d, roles); err != nil {
			d.bridge.disconnect("event")
			return err
		}
		_, err = d.client.Run(ctx, "select-window", "-t", d.windows["event"])
		return err
	}
	if !d.bridge.connect("event", project, o.who) || !d.bridge.queue("event") {
		return errors.New("link unavailable")
	}
	return nil
}

var titles = map[string]string{"b": "B 구현자", "c": "C 리뷰어", "d": "D 새 설계자", "ordinary": "일반 관제탑 · 설계자 A 소유", "event": "이벤트 V2", "designer": "설계자 A · 모의 CLI"}

// The isolated demo has one client and a single command loop. The strings
// below are fixture controls only, never parsed from conversation content.
func (d *lab) command(ctx context.Context, view, key string) (string, error) {
	if view == "event" && d.plan != nil {
		switch key {
		case "3":
			key = "a"
		case "4":
			key = "b"
		case "5":
			key = "c"
		case "6":
			key = "d"
		case "7":
			key = "unlink"
		case "8":
			key = "stop"
		case "9":
			key = "confirm"
		case "0":
			key = "cancel"
		}
	}
	if d.cycling && view == "designer" && key == "idle" && d.plan.External && !d.detached {
		if _, err := d.observe(ctx); err != nil {
			return "", err
		}
		if err := d.activity(ctx, controller.ActivityIdle); err != nil {
			return "", err
		}
		// The ordinary session should see only the design question. Send
		// the full progress report, including private notes, to V2 alone.
		report, _ := d.progress(ctx, "event", "status")
		_ = d.push("event", delivery{Update: report})
		return "일반 대화 종료 · V2 상태 확인", nil
	}
	if view == "event" && key != "confirm" {
		d.team.pending = nil
	}
	var ongoing string
	if d.plan != nil {
		var handled bool
		ongoing, handled = d.progress(ctx, view, key)
		if handled {
			return ongoing, nil
		}
	}
	if view == "event" {
		switch key {
		case "unlink":
			if d.bridge.disconnect("event") {
				d.detached = true
				_, err := d.client.Run(ctx, "set-option", "-t", "lab", "status-right", " A · 연결 해제 ")
				return "설계자 연결 해제 · 일반 A 유지", err
			}
			return "연결된 설계자 없음", nil
		case "new", "team":
			if d.plan != nil {
				return "생성된 팀 · 구성 고정", nil
			}
			if key == "team" {
				if _, err := d.observe(ctx); err != nil {
					return "", err
				}
			}
			roles := "bc"
			if key == "new" {
				roles = "dbc"
			}
			if d.team.members == nil && key == "new" {
				d.bridge.disconnect("event")
				if _, err := d.client.Run(ctx, "set-option", "-t", "lab", "status-right", " A · 연결 해제 "); err != nil {
					return "", err
				}
			}
			if err := d.team.create(ctx, d, roles); err != nil {
				return fmt.Sprintf("생성 중단 · %v · 확인된 소유 창 %d개", err, len(d.team.members)), nil
			}
			return "소유 창 생성 · " + roles, nil
		case "stop", "stop-b", "stop-c", "stop-d", "confirm", "b", "c", "d", "cancel":
			if key == "cancel" {
				return "종료 취소", nil
			}
			note, err := d.team.control(ctx, d, key)
			if err != nil {
				return err.Error(), nil
			}
			if key == "confirm" && len(d.team.members) == 0 {
				d.detached = true
				d.bridge.disconnect("event")
				_, err = d.client.Run(ctx, "set-option", "-t", "lab", "status-right", " A · 연결 해제 ")
			}
			return note, err
		}
	}
	if key == "1" || key == "2" {
		dest := map[string]string{"1": "ordinary", "2": "event"}[key]
		if _, err := d.client.Run(ctx, "select-window", "-t", d.windows[dest]); err != nil {
			return "", err
		}
	}
	if view == "b" || view == "c" || view == "d" {
		if d.plan != nil {
			selected := map[string]store.EventModel{"b": d.plan.Builder, "c": d.plan.Reviewer, "d": d.plan.Designer}[view]
			return titles[view] + " · " + selected.String() + " · 모의 CLI · 구현 잠금", nil
		}
		return titles[view] + " · 모의 CLI · 대기 중", nil
	}
	if d.plan != nil && view == "event" && (key == "" || key == "status") {
		if d.cycling {
			return ongoing, nil
		}
		note := fmt.Sprintf("Phase %s · 구현 잠금 · %s\nB %s · C %s", d.plan.Phase, printable(d.plan.Folder), d.plan.Builder.String(), d.plan.Reviewer.String())
		if !d.plan.External {
			note += " · D " + d.plan.Designer.String()
		}
		return note + "\n" + ongoing, nil
	}
	o, err := d.observe(ctx)
	if err != nil {
		d.bridge.intervene()
		return "", err
	}
	note := ""
	switch key {
	case "1", "2":
	case "a":
		_, err = d.client.Run(ctx, "select-window", "-t", d.windows["designer"], ";", "select-pane", "-t", o.who.binding.PaneID)
	case "idle":
		if view == "designer" {
			err = d.activity(ctx, controller.ActivityIdle)
		}
	case "interrupt":
		if view == "designer" {
			d.bridge.intervene()
		}
	case "send":
		if d.plan != nil {
			return "문서 미리보기 · 자동 지시 잠금", nil
		}
		if view == "event" {
			if r, ok := d.bridge.start(o); ok {
				d.delivered = r
			} else {
				note = "전달 보류"
			}
		}
	case "reply", "report":
		if view == "designer" {
			if d.bridge.accept(o, d.delivered, key == "report") {
				note = "명시적 응답 수락"
			} else {
				note = "응답 미반영"
			}
		}
	case "", "status":
	default:
		note = "모의 명령만 사용하세요."
	}
	if err != nil {
		return "", err
	}
	if key == "idle" {
		o, err = d.observe(ctx)
		if err != nil {
			return "", err
		}
	}
	status := d.bridge.status(o)
	if d.plan == nil {
		if _, err = d.client.Run(ctx, "set-option", "-t", "lab", "status-right", " A · "+status+" "); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%s | A %s · 대화 %.8s | %s %s", titles[view], o.who.binding.PaneID, o.who.binding.NativeConversationID, status, note), nil
}

// Use the private working directory as the rendezvous point. There is no
// option to connect this preview to a user's wmux daemon or tmux server.
func view(name string) error {
	fmt.Printf("\n  wmux  ·  Phase 14–18   /   %s\n  격리 실험 · 실제 모델 호출 없음\n\n", titles[name])
	fmt.Println("  1 일반 관제탑   2 이벤트 V2   a 설계자   Enter 상태 갱신")
	if name == "b" || name == "c" || name == "d" {
		if os.Getenv("WMUX_V2_CONFIGURED") == "1" {
			fmt.Println("  2 관제탑 복귀 · interrupt 직접 개입 · note 의견")
			if name == "b" {
				fmt.Println("  work 모의 요청 받기 · done 결과 제출")
			}
		} else {
			fmt.Println("  work 모의 과제 실행 · 2 관제탑 복귀")
		}
	} else {
		if os.Getenv("WMUX_V2_CONFIGURED") != "1" {
			fmt.Println("  설계자에서 idle → V2에서 send → 설계자에서 reply(일반) → report(제출)")
			fmt.Println("  설계자에서 interrupt 개입 · 현재 상태는 하단 표시줄에서 확인")
		}
		if name == "event" {
			if os.Getenv("WMUX_V2_CONFIGURED") != "1" {
				fmt.Println("  team 외부 A + B,C 생성 / new 새 D,B,C 생성 · 한 번만 선택")
			} else {
				fmt.Println("  cycle 자동 모의 · approve 범위 승인 · pass 테스트 통과 · fail 사유")
				fmt.Println("  cycle explain / design / requirements / limit · 설계 분기 또는 한도")
				fmt.Println("  report 기록 저장 · handoff 대상과 내용 확인 · deliver 한 번 전달")
				fmt.Println("  run 수동 모의 시작 · timeline 진행 기록 · pause 일시정지 · resume 재개")
				fmt.Println("  note 의견 · apply 모의 반영 · abort 중단 · restart 관제 재시작")
				fmt.Println("  3 일반 A   4 구현자 B   5 리뷰어 C   6 새 설계자 D")
				fmt.Println("  7 연결 해제   8 팀 종료 미리보기   9 종료 확인   0 취소")
			}
			fmt.Println("  unlink 외부 A 연결 해제 · 실제 모델 호출과 구현은 잠김")
			fmt.Println("  b 구현자   c 리뷰어   d 새 설계자   stop 전체 종료   stop-b 등 개별 종료")
		}
	}
	fmt.Println("  명령 입력 후 Enter · Ctrl+B 다음 d 로 실험 종료")
	input := bufio.NewScanner(os.Stdin)
	key, ticket := "", ""
	configured := os.Getenv("WMUX_V2_CONFIGURED") == "1"
	if configured && name != "ordinary" {
		ln, err := serveRole(name)
		if err != nil {
			return err
		}
		defer ln.Close()
	}
	for {
		conn, err := net.DialTimeout("unix", "control.sock", 3*time.Second)
		if err != nil {
			return err
		}
		if configured && name == "b" && key == "done" {
			key += " " + ticket
		}
		fmt.Fprintln(conn, name, key)
		reader := bufio.NewReader(conn)
		if configured && name == "b" {
			if b, _ := reader.Peek(1); len(b) == 1 && b[0] == 0x1e {
				line, _ := reader.ReadString('\n')
				ticket = strings.TrimSpace(line[1:])
				fmt.Println("모의 구현 · 합계 함수 작성 · 2 + 3 = 5")
			}
		}
		_, err = io.Copy(os.Stdout, reader)
		conn.Close()
		if err != nil {
			return err
		}
		fmt.Print("› ")
		if !input.Scan() {
			return input.Err()
		}
		key = strings.TrimSpace(input.Text())
		if key == "work" && !configured {
			switch name {
			case "b":
				fmt.Println("모의 구현 · 합계 함수 작성 · 2 + 3 = 5")
			case "c":
				fmt.Println("모의 리뷰 · 빈 목록의 합계 테스트 추가 요청")
			case "d":
				fmt.Println("모의 설계 · 빈 목록의 합계는 0으로 정의")
			}
		}
	}
}

func (d *lab) serve(ctx context.Context, ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		c.SetDeadline(time.Now().Add(5 * time.Second))
		line, scanErr := bufio.NewReader(c).ReadSlice('\n')
		name, key, _ := strings.Cut(strings.TrimSpace(string(line)), " ")
		if scanErr == nil && name == "result" {
			if d.callback(ctx, key) {
				fmt.Fprintln(c, "received")
			}
			c.Close()
			continue
		}
		if scanErr == nil && titles[name] != "" {
			out, e := d.command(ctx, name, key)
			if e != nil {
				d.client.Run(ctx, "set-option", "-t", "lab", "status-right", " A · 연결 중단 ")
				fmt.Fprintln(c, "연결 중단 ·", e)
			} else {
				fmt.Fprintln(c, out)
			}
		}
		c.Close()
	}
}

func withLab(ctx context.Context, run func(*lab) error) error {
	return withPlan(ctx, nil, run)
}

func withPlan(ctx context.Context, p *plan, run func(*lab) error) error {
	if p != nil {
		v, err := inspectPlan(*p)
		if err != nil {
			return err
		}
		if err = p.validateSelection(v); err != nil {
			return err
		}
	}
	dir, err := os.MkdirTemp("/tmp", "wmux-v2-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	db, err := store.Open(ctx, filepath.Join(root, "state"))
	if err != nil {
		return err
	}
	defer db.Close()
	ln, err := net.Listen("unix", filepath.Join(root, "control.sock"))
	if err != nil {
		return err
	}
	defer ln.Close()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	d := &lab{plan: p, db: db.DB(), svc: controller.New(db.DB()), client: tmux.Client{Socket: filepath.Join(root, "tmux.sock")}}
	defer func() { d.client.Run(context.Background(), "kill-server") }()
	if err = d.setup(ctx, root, exe); err != nil {
		return err
	}
	if p != nil {
		if err = d.monitor.start(ctx, root, false); err != nil {
			return err
		}
		defer d.monitor.close()
	}
	done := make(chan struct{})
	go func() { defer close(done); d.serve(ctx, ln) }()
	defer func() { ln.Close(); <-done }()
	return run(d)
}

func main() {
	var err error
	if len(os.Args) == 3 && os.Args[1] == "monitor" {
		if os.Getenv("WMUX_LAB_MONITOR") != "1" {
			os.Exit(1)
		}
		err = coordinate(os.Args[2] == "recover")
	} else if len(os.Args) == 3 && os.Args[1] == "view" {
		err = view(os.Args[2])
	} else {
		var selected *plan
		if len(os.Args) == 2 && os.Args[1] == "setup" {
			selected, err = choosePlan()
			if errors.Is(err, errCancelled) {
				return
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		}
		err = withPlan(context.Background(), selected, func(d *lab) error {
			cmd := exec.Command("tmux", "-u", "-S", d.client.Socket, "attach-session", "-t", "lab")
			cmd.Env = append(os.Environ(), "TMUX=", "TMUX_PANE=")
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			return cmd.Run()
		})
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
