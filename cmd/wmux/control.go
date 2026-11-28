package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
)

const controlHelp = `  daemon run           관제 데몬을 전경에서 실행 (Ctrl+C로 종료)
  daemon status [--json]
                       데몬 상태와 관제탑 요약
  tower create NAME [--main-provider P] [--main-model M]
                       관제탑 만들기
  tower list [--json]  관제탑과 소속 세션 목록`

func runDaemon(args []string, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("daemon run 또는 daemon status를 지정해 주세요")
	}
	home, err := store.DefaultHome()
	if err != nil {
		return err
	}
	switch args[0] {
	case "run":
		if len(args) != 1 {
			return fmt.Errorf("daemon run은 인자를 받지 않습니다")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		// No provider adapter is connected in Phase 1; instructions wait with the reason shown in daemon status.
		d := &daemon.Daemon{Home: home, Version: version, Adapters: map[string]controller.Adapter{}}
		go func() {
			select {
			case <-d.Ready():
				fmt.Fprintf(os.Stderr, "wmux daemon: %s 에서 대기 중 (재시작 복구 뒤 모든 관제탑의 자동화는 일시정지 상태)\n", home)
			case <-ctx.Done():
			}
		}()
		return d.Run(ctx)
	case "status":
		flags := flag.NewFlagSet("daemon status", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		asJSON := flags.Bool("json", false, "JSON 결과")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		client, err := connect(home)
		if err != nil {
			return err
		}
		defer client.Close()
		var view daemon.SnapshotView
		if err := callDaemon(client, "snapshot", struct{}{}, &view); err != nil {
			return err
		}
		if *asJSON {
			return writeJSON(out, view)
		}
		fmt.Fprintf(out, "wmux daemon %s · 이벤트 %d · 메인: %s\n", view.Daemon.Version, view.Seq, view.Daemon.Main)
		if r := view.Daemon.Recovery; len(r.Attempts) > 0 {
			fmt.Fprintf(out, "재시작 복구: 결과를 확인한 시도 %d개\n", len(r.Attempts))
		}
		printTowers(out, view.Towers)
		return nil
	default:
		return fmt.Errorf("알 수 없는 daemon 명령: %s", args[0])
	}
}

func runTower(args []string, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("tower create 또는 tower list를 지정해 주세요")
	}
	home, err := store.DefaultHome()
	if err != nil {
		return err
	}
	switch args[0] {
	case "create":
		flags := flag.NewFlagSet("tower create", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		provider := flags.String("main-provider", "", "메인 서비스")
		model := flags.String("main-model", "", "메인 모델")
		if len(args) < 2 {
			return fmt.Errorf("관제탑 이름을 지정해 주세요")
		}
		if err := flags.Parse(args[2:]); err != nil {
			return err
		}
		client, err := connect(home)
		if err != nil {
			return err
		}
		defer client.Close()
		var created controller.Controller
		if err := callDaemon(client, "tower.create", controller.Controller{Name: args[1], MainProvider: *provider, MainModel: *model}, &created); err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "%s %s\n", created.ID, created.Name)
		return err
	case "list":
		flags := flag.NewFlagSet("tower list", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		asJSON := flags.Bool("json", false, "JSON 결과")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		client, err := connect(home)
		if err != nil {
			return err
		}
		defer client.Close()
		var towers []controller.TowerSummary
		if err := callDaemon(client, "tower.list", struct{}{}, &towers); err != nil {
			return err
		}
		if *asJSON {
			return writeJSON(out, towers)
		}
		printTowers(out, towers)
		return nil
	default:
		return fmt.Errorf("알 수 없는 tower 명령: %s", args[0])
	}
}

func connect(home string) (*transport.Client, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client, _, err := transport.Dial(ctx, home, 0, "wmux-cli")
	if err != nil {
		if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
			return nil, fmt.Errorf("관제 데몬이 실행 중이 아닙니다. 먼저 wmux daemon run을 실행해 주세요")
		}
		return nil, err
	}
	return client, nil
}

func callDaemon(client *transport.Client, method string, params, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return client.Call(ctx, method, params, out)
}

func printTowers(out io.Writer, towers []controller.TowerSummary) {
	if len(towers) == 0 {
		fmt.Fprintln(out, "관제탑이 없습니다.")
		return
	}
	for _, t := range towers {
		state := "자동화 실행"
		if t.AutomationPaused {
			state = "자동화 일시정지"
			if t.PausedReason != "" {
				state += "(" + t.PausedReason + ")"
			}
		}
		sharing := "공유 끔"
		if t.SharingEnabled {
			sharing = "공유 켬"
		}
		fmt.Fprintf(out, "%s  %s  [%s · %s · 세션 %d · 주의 %d]\n", t.ID, t.Name, state, sharing, len(t.Sessions), t.Attention)
		for _, s := range t.Sessions {
			fmt.Fprintf(out, "    %-6s %-12s %-18s 주의 %d\n", s.Alias, s.Provider, s.Activity, s.Attention)
		}
	}
}
