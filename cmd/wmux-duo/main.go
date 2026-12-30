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
	if len(args) != 2 || (args[0] != "create" && args[0] != "open") {
		return errors.New("wmux-duo create PROJECT | open EXPERIMENT_DIR")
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
	return console(ctx, team, home, root, sc, out)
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
	cmd := "status"
	for {
		switch cmd {
		case "check":
			if e := checkTools(ctx); e != nil {
				fmt.Fprintln(out, e)
			} else {
				fmt.Fprintln(out, "격리 검사와 CLI 옵션 확인 통과 · 모델 호출 없음")
			}
		case "exit":
			return nil
		case "stop CONFIRM":
			return team.Stop(ctx)
		case "retry", "status":
			if cmd == "retry" {
				if e := team.Start(ctx); e != nil {
					fmt.Fprintln(out, e)
				}
			}
			roles, e := team.Status(ctx)
			if e != nil {
				return e
			}
			for _, r := range roles {
				fmt.Fprintf(out, "%s · %s %s · %s\n", r.Role, r.Provider, r.Pane, r.Reason)
				if r.Code != "" {
					self, _ := os.Executable()
					fmt.Fprintf(out, "Codex 셸 모드에서 !WMUX_HOME=%s '%s' join --code %s\n", home, strings.ReplaceAll(self, "'", "'\\''"), r.Code)
				}
			}
		default:
			fmt.Fprintln(out, "알 수 없는 명령")
		}
		fmt.Fprint(out, "[작업 잠금] status | retry | check | exit(유지) | stop CONFIRM(팀 종료) > ")
		select {
		case <-ctx.Done():
			return nil
		case line, ok := <-lines:
			if !ok {
				return sc.Err()
			}
			cmd = line
		}
	}
}
