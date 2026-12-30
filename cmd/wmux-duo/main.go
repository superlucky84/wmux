//go:build duo

// Command wmux-duo is an opt-in development console, never installed with wmux.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/superlucky84/wmux/internal/daemon"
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
		fmt.Fprintf(out, "프로젝트 %q\n설계·구현 Codex / 리뷰 Claude · 각 CLI 기본 권한 · 작업 잠금\n두 CLI를 실행하려면 create 입력 > ", path)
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
	demo := team == nil
	ready := func() error {
		if demo {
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
	results := make(chan result, 1)
	var cancel context.CancelFunc
	defer func() {
		if cancel != nil {
			cancel()
		}
	}()
	dispatch := func() error {
		if err := f.current(); err != nil {
			return err
		}
		if err := ready(); err != nil {
			return err
		}
		if !demo {
			if err := checkTools(ctx); err != nil {
				return err
			}
		}
		var worker context.Context
		worker, cancel = context.WithDeadline(ctx, f.deadline)
		r, prompt := f.pending, f.prompt()
		fmt.Fprintf(out, "[%s] %s · %s · %s\n", r.Stage, r.Role, f.file.path, r.Version[:10])
		go func() {
			res := execute(worker, r, prompt, demo)
			select {
			case results <- res:
			case <-ctx.Done():
			}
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
			fmt.Fprintf(out, "검토한 파일 %q · 버전 %s · 승인 코드 %s\n", f.file.path, version(f.file)[:10], f.ticket)
			fmt.Fprintf(out, "approve %s hello.txt (예시 · 대상 전체 교체) | revise %s 의견\n", f.ticket, f.ticket)
			if f.file.stage == implement {
				fmt.Fprintln(out, "직접 확인 후 finish", f.ticket)
			}
		}
	}
	show()
	fmt.Fprintln(out, "status | retry | check | pause | exit(유지) | stop CONFIRM(팀 종료)")
	if demo {
		fmt.Fprintln(out, "design DEMO 인사말 출력")
	} else {
		fmt.Fprintln(out, "design LIVE 목표 · 별도 모델 호출 및 DUO_DESIGN.md 교체")
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case res := <-results:
			if res.event != f.pending {
				continue
			}
			cancel()
			cancel = nil
			err := res.err
			if err == nil {
				err = ready()
			}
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
			switch cmd {
			case "exit":
				return nil
			case "stop":
				if arg == "CONFIRM" && !demo {
					if cancel != nil {
						cancel()
					}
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
				if e := checkTools(ctx); e != nil {
					fmt.Fprintln(out, e)
				} else {
					fmt.Fprintln(out, "격리 검사와 CLI 옵션 확인 통과 · 모델 호출 없음")
				}
			case "pause":
				if cancel != nil {
					cancel()
					cancel = nil
				}
				f.stop("중단 · 기존 승인 무효")
				show()
			case "approve", "revise", "finish":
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
			case "design":
				mode, goal, _ := strings.Cut(arg, " ")
				if (demo && mode != "DEMO") || (!demo && mode != "LIVE") {
					fmt.Fprintln(out, "실행 모드 확인 필요")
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
