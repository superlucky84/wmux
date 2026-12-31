//go:build duo

// Command wmux-duo runs the isolated collaboration screen and its developer console.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	if len(args) == 1 && args[0] == "check-team" {
		var team store.EventTeam
		if err := json.NewDecoder(io.LimitReader(in, 65536)).Decode(&team); err != nil {
			return err
		}
		return preflightTeam(ctx, team)
	}
	if len(args) == 3 && args[0] == "ui" {
		return runEventUI(ctx, args[1], args[2])
	}
	if len(args) == 3 && args[0] == "join" && args[1] == "--code" {
		c, _, err := transport.Dial(ctx, os.Getenv("WMUX_HOME"), 0, "wmux-duo")
		if err != nil {
			return err
		}
		defer c.Close()
		return c.Call(ctx, "duo.join", map[string]string{"code": args[2], "thread": os.Getenv("CODEX_THREAD_ID")}, nil)
	}
	if len(args) == 1 && args[0] == "demo" {
		dir, err := os.MkdirTemp("/tmp", "duo-demo-")
		if err != nil {
			return err
		}
		fmt.Fprintln(out, "모델 호출 없는 데모 ·", dir)
		return console(ctx, nil, "", dir, bufio.NewScanner(in), out)
	}
	if len(args) != 2 || (args[0] != "create" && args[0] != "open") {
		return errors.New("wmux-duo create PROJECT | open EXPERIMENT_DIR | demo")
	}
	path, err := filepath.Abs(args[1])
	if err != nil {
		return err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	if st, e := os.Stat(path); e != nil || !st.IsDir() {
		return errors.New("디렉터리를 지정하세요")
	}
	sc := bufio.NewScanner(in)
	home, root := path, ""
	if args[0] == "create" {
		fmt.Fprintf(out, "프로젝트 %q\n설계·구현 Codex / 리뷰 Claude · 각 CLI 기본 권한 · 작업 잠금\n연결용 두 창과 실제 작업용 비대화형 CLI는 별개입니다. 대화 이력은 전달하지 않습니다.\n두 CLI를 실행하려면 create 입력 > ", path)
		if !sc.Scan() || sc.Text() != "create" {
			return sc.Err()
		}
		root = path
		home, err = os.MkdirTemp("/tmp", "wmux-duo-")
		if err != nil {
			return err
		}
		home, err = filepath.EvalSymlinks(home)
		if err != nil {
			return err
		}
	}
	fmt.Fprintln(out, "실험 폴더", home)
	team, err := daemon.OpenDuo(ctx, home, root)
	if err != nil {
		return err
	}
	defer team.Close()
	fmt.Fprintf(out, "tmux -S %s attach -t duo\n", team.Socket())
	if root != "" {
		if err = team.Start(ctx); err != nil {
			fmt.Fprintln(out, err)
		}
	}
	return console(ctx, team, home, team.Project(), sc, out)
}

func console(ctx context.Context, team *daemon.Duo, home, root string, sc *bufio.Scanner, out io.Writer) error {
	var check func(context.Context) error
	if team != nil {
		check = teamCheck(team)
	}
	return consoleWith(ctx, team, home, root, sc, out, check)
}
func consoleWith(ctx context.Context, team *daemon.Duo, home, root string, sc *bufio.Scanner, out io.Writer, check func(context.Context) error) error {
	ctx, closeConsole := context.WithCancel(ctx)
	defer closeConsole()
	lines := make(chan string)
	go func() {
		defer close(lines)
		for sc.Scan() {
			select {
			case lines <- strings.TrimSpace(sc.Text()):
			case <-ctx.Done():
				return
			}
		}
	}()
	f := newFlow(root)
	if team != nil {
		f.mode = team.Team().Mode()
	}
	demo := team == nil
	results := make(chan result, 1)
	var cancel context.CancelFunc
	drain := func() {
		if cancel != nil {
			cancel()
			<-results
			cancel = nil
		}
	}
	defer drain()
	dispatch := func() error {
		if err := f.current(); err != nil {
			return err
		}
		worker, stop := context.WithCancel(ctx)
		cancel = stop
		r, prompt := f.pending, f.prompt()
		snapshot := *f
		fmt.Fprintf(out, "[%q] %s · %q · %s\n", f.label(), r.Role, f.paths(), r.Version[:10])
		go func() {
			results <- runStep(worker, team, check, snapshot, r, prompt)
		}()
		return nil
	}
	show := func() {
		if !demo {
			roles, e := team.Status(ctx)
			if e != nil {
				fmt.Fprintln(out, e)
				return
			}
			for _, r := range roles {
				fmt.Fprintf(out, "%s · %s %s · %s\n", r.Role, r.Provider, r.Pane, r.Reason)
				if r.Code != "" {
					self, _ := os.Executable()
					fmt.Fprintf(out, "Codex 셸 모드에서 !WMUX_HOME=%s '%s' join --code %s\n", home, strings.ReplaceAll(self, "'", "'\\''"), r.Code)
				}
			}
		}
		fmt.Fprintf(out, "%s · %q\n", f.state, f.feedback)
		if f.ticket != "" {
			fmt.Fprintf(out, "%q · 파일 %q · 버전 %s · 승인 코드 %s\n", f.label(), f.paths(), f.version()[:10], f.ticket)
			for i, p := range f.phases {
				if f.canAdvance() && i > f.index {
					fmt.Fprintf(out, "  %q\n", p.title)
				}
			}
			if !f.canAdvance() {
				fmt.Fprintln(out, "직접 테스트 통과 후 다음 Phase 열기 · tested", f.ticket)
			} else if f.index+1 < len(f.phases) {
				fmt.Fprintf(out, "approve %s %s hello.txt | expected.txt (예시 · 대상 전체 교체)\n", f.ticket, f.phases[f.index+1].number)
			}
			if f.stage() != "plan" {
				fmt.Fprintf(out, "revise %s 의견 · 자동 수정 %d/3\n", f.ticket, f.revisions)
			}
			if f.stage() == implement {
				fmt.Fprintln(out, "직접 확인 후 finish", f.ticket)
			}
		}
	}
	show()
	fmt.Fprintln(out, "status | retry | check | pause | exit(유지) | stop CONFIRM(팀 종료)")
	if demo {
		fmt.Fprintln(out, "design DEMO 인사말 출력")
	} else {
		fmt.Fprintln(out, "plan LIVE docs/feature/IMPLEMENT.md · 계획 확인 후 승인한 Phase만 실행")
		fmt.Fprintln(out, "design LIVE 목표 · 별도 모델에 목표·설계·대상 파일을 전송하고 DUO_DESIGN.md를 교체합니다. 대화 이력은 전달하지 않습니다.")
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case res := <-results:
			if res.event.ID == "" {
				cancel()
				cancel = nil
				if res.err != nil {
					fmt.Fprintln(out, res.err)
				} else {
					fmt.Fprintln(out, "격리 검사와 CLI 옵션 확인 통과 · 모델 호출 없음")
				}
				continue
			}
			if res.event != f.pending {
				continue
			}
			cancel()
			cancel = nil
			err := res.err

			if err == nil {
				err = f.accept(ctx, res.event, res.answer)
			}
			if err == nil && f.pending.ID != "" {
				err = dispatch()
			}
			if err != nil {
				f.stop("중단 · " + err.Error())
			}
			fmt.Fprintf(out, "%s · 리뷰 %q\n", f.state, f.feedback)
			if f.ticket != "" {
				show()
			}
		case line, ok := <-lines:
			if !ok {
				return sc.Err()
			}
			cmd, arg, _ := strings.Cut(line, " ")
			if cancel != nil && cmd != "pause" && cmd != "exit" && cmd != "stop" {
				fmt.Fprintln(out, f.state, "· pause로 중단할 수 있습니다")
				continue
			}
			switch cmd {
			case "exit":
				return nil
			case "stop":
				if arg == "CONFIRM" && !demo {
					drain()
					return team.Stop(ctx)
				}
			case "status":
				show()
			case "retry":
				if !demo && cancel == nil {
					if err := team.Start(ctx); err != nil {
						fmt.Fprintln(out, err)
					}
					show()
				}
			case "check":
				probeCtx, end := context.WithTimeout(ctx, 20*time.Second)
				cancel = end
				go func() { results <- result{err: teamCheck(team)(probeCtx)} }()
			case "pause":
				f.stop("중단 · 기존 승인 무효")
				fmt.Fprintln(out, "중단 요청 · 실행 정리 중")
				drain()
				show()
			case "approve", "revise", "finish", "tested":
				code, value, _ := strings.Cut(arg, " ")
				if err := f.decide(cmd, code, value); err != nil {
					fmt.Fprintln(out, err)
					continue
				}
				if f.pending.ID == "" {
					show()
					continue
				}
				if err := dispatch(); err != nil {
					f.stop("중단 · " + err.Error())
					show()
				}
			case "plan", "design":
				mode, goal, _ := strings.Cut(arg, " ")
				if (demo && mode != "DEMO") || (!demo && mode != "LIVE") {
					fmt.Fprintln(out, "실행 모드 확인 필요")
					continue
				}
				if cmd == "plan" {
					if err := f.plan(goal); err != nil {
						fmt.Fprintln(out, err)
					} else {
						show()
					}
					continue
				}
				if err := f.begin(goal); err != nil {
					fmt.Fprintln(out, err)
					continue
				}
				if err := dispatch(); err != nil {
					f.stop("중단 · " + err.Error())
					show()
				}
			default:
				fmt.Fprintln(out, "알 수 없는 명령")
			}
		}
	}
}

func teamCheck(team *daemon.Duo) func(context.Context) error {
	if team == nil {
		return checkTools
	}
	return func(ctx context.Context) error { return checkTeam(ctx, team.Team()) }
}
func ready(ctx context.Context, team *daemon.Duo) error {
	if team == nil {
		return nil
	}
	rs, err := team.Status(ctx)
	if err != nil {
		return err
	}
	for _, r := range rs {
		if !r.Connected {
			return fmt.Errorf("%s · %s", r.Role, r.Reason)
		}
	}
	return nil
}

func runStep(worker context.Context, team *daemon.Duo, check func(context.Context) error, snapshot flow, r request, prompt string) result {
	res := result{event: r}

	if check != nil {
		preflight, end := context.WithTimeout(worker, 20*time.Second)
		res.err = check(preflight)
		end()
		if res.err != nil {
			return res
		}
	}
	if res.err = ready(worker, team); res.err != nil {
		return res
	}
	if res.err = snapshot.current(); res.err != nil {
		return res
	}
	if res.err = worker.Err(); res.err != nil {
		return res
	}
	if team == nil {
		res = execute(worker, r, prompt, nil)
	} else {
		settings := team.Team()
		res = execute(worker, r, prompt, &settings)
	}
	if res.err == nil {
		res.err = ready(worker, team)
	}
	if res.err == nil {
		res.err = worker.Err()
	}
	return res
}
