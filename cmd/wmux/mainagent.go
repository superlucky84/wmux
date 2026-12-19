package main

import (
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
)

const mainHelp = `  models --provider P  메인으로 고를 수 있는 모델 (codex·antigravity는 목록, claude는 별칭)
  ask --tower ID 내용  메인 에이전트에게 묻기 (답과 제안을 기다려 보여 줌)
  main-read on|off --tower ID
                       메인 에이전트의 세션별 최신 답변 읽기 권한(opt-in, 최대 2KB, 기본 끔)
  proposal confirm|reject --tower ID [--only 1,3] PROPOSAL
                       메인 제안 등록(전체 또는 --only로 일부 동작 선택) 또는 취소`

func runModels(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("models", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	provider := flags.String("provider", "", "codex, claude, antigravity")
	if err := flags.Parse(args); err != nil {
		return err
	}
	home, err := store.DefaultHome()
	if err != nil {
		return err
	}
	client, err := connect(home)
	if err != nil {
		return err
	}
	defer client.Close()
	var list struct {
		Listed bool `json:"listed"`
		Models []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
		} `json:"models"`
		Login  string `json:"login"`
		Detail string `json:"detail"`
	}
	if err := callDaemonFor(client, time.Minute, "models.list", map[string]any{"provider": *provider}, &list); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s  로그인: %s %s\n", *provider, list.Login, list.Detail)
	for _, m := range list.Models {
		fmt.Fprintf(out, "  %-32s %s\n", m.ID, m.Label)
	}
	if !list.Listed {
		fmt.Fprintln(out, "  (목록 명령이 없어 별칭을 보입니다. 다른 모델 ID도 받고 첫 실행 결과로 확인합니다)")
	}
	return nil
}

type mainHistory struct {
	Messages []controller.MainMessage `json:"messages"`
	Busy     bool                     `json:"busy"`
}

func printProposal(out io.Writer, client *transport.Client, tower, id string) {
	var p controller.Proposal
	if err := callDaemon(client, "main.proposal", map[string]any{"controller_id": tower, "proposal_id": id}, &p); err != nil {
		return
	}
	fmt.Fprintf(out, "제안 %s (%s):\n", p.ID, p.State)
	for i, a := range p.Actions {
		switch a.Type {
		case "send":
			when := string(a.Condition)
			if a.SourceAlias != "" {
				when += " · 기준 " + a.SourceAlias
			}
			fmt.Fprintf(out, "  %d. %s에 보내기 (%s): %s\n", i+1, a.TargetAlias, when, a.Body)
			for _, item := range a.Attachments {
				fmt.Fprintf(out, "     첨부 · %s · %s · %s\n", item.Alias, item.CapturedAt, item.Preview)
			}
			for _, step := range a.Handoffs {
				fmt.Fprintf(out, "     → %s에 인계: %s\n", step.Target, step.Body)
			}
		case "cancel":
			fmt.Fprintf(out, "  %d. 지시 %s 취소\n", i+1, a.InstructionID)
		}
	}
	fmt.Fprintf(out, "등록: wmux proposal confirm --tower %s %s · 취소: wmux proposal reject --tower %s %s\n", tower, p.ID, tower, p.ID)
}

func runAsk(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("ask", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	tower := flags.String("tower", "", "관제탑 ID")
	wait := flags.Duration("wait", 3*time.Minute, "답을 기다리는 시간")
	if err := flags.Parse(args); err != nil {
		return err
	}
	text := strings.TrimSpace(strings.Join(flags.Args(), " "))
	if *tower == "" || text == "" {
		return fmt.Errorf("--tower와 내용을 지정해 주세요")
	}
	home, err := store.DefaultHome()
	if err != nil {
		return err
	}
	client, err := connect(home)
	if err != nil {
		return err
	}
	defer client.Close()
	var asked controller.MainMessage
	if err := callDaemon(client, "main.ask", map[string]any{"controller_id": *tower, "text": text}, &asked); err != nil {
		return err
	}
	deadline := time.Now().Add(*wait)
	for time.Now().Before(deadline) {
		var h mainHistory
		if err := callDaemon(client, "main.history", map[string]any{"controller_id": *tower, "limit": 20}, &h); err != nil {
			return err
		}
		if !h.Busy {
			for _, m := range h.Messages {
				if m.Seq <= asked.Seq {
					continue
				}
				label := map[string]string{"main": "메인", "system": "알림"}[m.Role]
				fmt.Fprintf(out, "%s: %s\n", label, m.Text)
				if m.ProposalID != "" && m.Role == "main" {
					printProposal(out, client, *tower, m.ProposalID)
				}
			}
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("메인이 %s 안에 답하지 않았습니다", *wait)
}

func runProposal(args []string, out io.Writer) error {
	if len(args) == 0 || (args[0] != "confirm" && args[0] != "reject") {
		return fmt.Errorf("proposal confirm 또는 proposal reject를 지정해 주세요")
	}
	flags := flag.NewFlagSet("proposal", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	tower := flags.String("tower", "", "관제탑 ID")
	only := flags.String("only", "", "부분 승인할 동작 번호 목록 (1부터 시작, 예: 1,3)")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	onlySet := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "only" {
			onlySet = true
		}
	})
	if *tower == "" || flags.NArg() != 1 {
		return fmt.Errorf("--tower와 제안 ID를 지정해 주세요")
	}
	home, err := store.DefaultHome()
	if err != nil {
		return err
	}
	client, err := connect(home)
	if err != nil {
		return err
	}
	defer client.Close()
	if args[0] == "reject" {
		if onlySet {
			return fmt.Errorf("--only는 proposal confirm에서만 사용할 수 있습니다")
		}
		if err := callDaemon(client, "main.reject", map[string]any{"controller_id": *tower, "proposal_id": flags.Arg(0)}, nil); err != nil {
			return err
		}
		fmt.Fprintln(out, "제안을 취소했습니다.")
		return nil
	}
	params := map[string]any{"controller_id": *tower, "proposal_id": flags.Arg(0)}
	if onlySet {
		if strings.TrimSpace(*only) == "" {
			return fmt.Errorf("--only에 승인할 동작 번호를 지정하세요 (예: --only 1,3)")
		}
		var overrides []controller.ActionOverride
		for _, tok := range strings.Split(*only, ",") {
			tok = strings.TrimSpace(tok)
			if tok == "" {
				return fmt.Errorf("--only 형식을 확인하세요 (예: --only 1,3)")
			}
			n, err := strconv.Atoi(tok)
			if err != nil || n < 1 {
				return fmt.Errorf("--only 동작 번호는 1 이상의 숫자여야 합니다: %q", tok)
			}
			overrides = append(overrides, controller.ActionOverride{Index: n - 1})
		}
		params["actions"] = overrides
	}
	var result struct {
		Instructions []string `json:"instructions"`
	}
	if err := callDaemon(client, "main.confirm", params, &result); err != nil {
		return err
	}
	if len(result.Instructions) == 0 {
		fmt.Fprintln(out, "선택한 취소 동작을 처리했습니다.")
		return nil
	}
	fmt.Fprintf(out, "등록했습니다: %s\n", strings.Join(result.Instructions, ", "))
	return nil
}

func runMainRead(args []string, out io.Writer) error {
	if len(args) == 0 || (args[0] != "on" && args[0] != "off") {
		return fmt.Errorf("main-read on|off --tower ID")
	}
	flags := flag.NewFlagSet("main-read", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	tower := flags.String("tower", "", "관제탑 ID")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if *tower == "" || flags.NArg() != 0 {
		return fmt.Errorf("사용법: wmux main-read on|off --tower ID")
	}
	home, err := store.DefaultHome()
	if err != nil {
		return err
	}
	client, err := connect(home)
	if err != nil {
		return err
	}
	defer client.Close()
	enabled := args[0] == "on"
	if err := callDaemon(client, "main.read_replies", map[string]any{
		"controller_id": *tower,
		"enabled":       enabled,
	}, nil); err != nil {
		return err
	}
	if enabled {
		fmt.Fprintln(out, "메인 에이전트 답변 읽기를 켰습니다 (세션별 최신 답변 최대 2KB 전달).")
	} else {
		fmt.Fprintln(out, "메인 에이전트 답변 읽기를 껐습니다 (답변 원문 비노출).")
	}
	return nil
}
