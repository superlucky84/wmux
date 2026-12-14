package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
)

const sharingHelp = `  sharing on|off|reset|limit N --tower ID
                       에이전트끼리의 공유(기본 끔), 멈춘 자율 대화 다시 열기, 왕복 한도(기본 5, 0은 없음)
  automation pause|resume --tower ID
                       자동 전달 일시정지·재개 (지금 보내는 직접 지시는 일시정지 중에도 나감)
  receive [--wait 5m]  Antigravity 대화에서 관제 지시 한 건을 기다려 수신
에이전트가 자기 셸에서 쓰는 명령 (공유 켬·일시정지 아님일 때):
  peers                같은 관제탑의 다른 세션과 상태
  tell 별칭 내용       다른 세션에 메시지 (왕복 한도 안에서)
  handoff 별칭 내용    다음 담당자에게 작업 인계
  handoff --for 지시ID 결과  승인된 다음 담당자에게 결과와 작업 인계
  report --for 지시ID 결과   마지막 작업의 결과를 관제탑에 보고
  inbox                나에게 온 메시지 받기`

func agentEnv() map[string]string {
	env := map[string]string{}
	for _, key := range nativeEnvKeys {
		if v := os.Getenv(key); v != "" {
			env[key] = v
		}
	}
	return env
}

func agentClient() (*transport.Client, error) {
	home, err := store.DefaultHome()
	if err != nil {
		return nil, err
	}
	return connect(home)
}

func runPeers(args []string, out io.Writer) error {
	client, err := agentClient()
	if err != nil {
		return err
	}
	defer client.Close()
	var peers []controller.Peer
	if err := callDaemon(client, "agent.peers", map[string]any{"native_env": agentEnv()}, &peers); err != nil {
		return err
	}
	if len(peers) == 0 {
		fmt.Fprintln(out, "같은 관제탑에 다른 세션이 없습니다.")
	}
	for _, p := range peers {
		task := p.TaskState
		if task == "" {
			task = "-"
		}
		fmt.Fprintf(out, "%s  %s  상태 %s  현재 작업 %s\n", p.Alias, p.Provider, p.Activity, task)
	}
	return nil
}

func runMessage(command string, args []string, out io.Writer) error {
	var id, to string
	if command == "report" || (command == "handoff" && len(args) > 0 && args[0] == "--for") {
		if len(args) < 3 || args[0] != "--for" || strings.TrimSpace(args[1]) == "" {
			return fmt.Errorf("wmux %s --for 지시ID 결과", command)
		}
		id, args = args[1], args[2:]
	} else {
		if len(args) < 2 {
			return fmt.Errorf("wmux %s 별칭 내용", command)
		}
		to, args = args[0], args[1:]
	}
	client, err := agentClient()
	if err != nil {
		return err
	}
	defer client.Close()
	var told controller.Told
	if err := callDaemon(client, "agent."+command, map[string]any{"to": to, "instruction_id": id, "body": strings.Join(args, " "), "native_env": agentEnv()}, &told); err != nil {
		return err
	}
	switch command {
	case "report":
		fmt.Fprintf(out, "관제탑에 결과를 보고했습니다(%s).\n", id)
		return nil
	case "handoff":
		fmt.Fprintf(out, "인계를 등록했습니다(%s).", told.InstructionID)
	default:
		fmt.Fprintf(out, "%s에게 보냈습니다(%s).", to, told.InstructionID)
	}
	switch {
	case told.Stopped:
		fmt.Fprint(out, " 왕복 한도에 이르러 이 대화는 여기서 멈춥니다.")
	case told.Remaining >= 0:
		fmt.Fprintf(out, " 이 대화에 남은 메시지 %d개.", told.Remaining)
	}
	fmt.Fprintln(out)
	return nil
}

func runInbox(args []string, out io.Writer) error {
	client, err := agentClient()
	if err != nil {
		return err
	}
	defer client.Close()
	var list []controller.InboxMessage
	if err := callDaemon(client, "agent.inbox", map[string]any{"native_env": agentEnv()}, &list); err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Fprintln(out, "새 메시지가 없습니다.")
	}
	for _, m := range list {
		fmt.Fprintf(out, "--- %s에게서 (%s)\n%s\n", m.From, m.SentAt, m.Body)
	}
	return nil
}

func runSharing(args []string, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("sharing on|off|reset|limit N --tower ID")
	}
	action := args[0]
	rest := args[1:]
	limit := 0
	if action == "limit" {
		if len(rest) == 0 {
			return fmt.Errorf("sharing limit N --tower ID")
		}
		n, err := strconv.Atoi(rest[0])
		if err != nil || n < 0 {
			return fmt.Errorf("왕복 한도는 0 이상의 수입니다")
		}
		limit, rest = n, rest[1:]
	}
	flags := flag.NewFlagSet("sharing", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	tower := flags.String("tower", "", "관제탑 ID")
	if err := flags.Parse(rest); err != nil {
		return err
	}
	if *tower == "" {
		return fmt.Errorf("--tower를 지정해 주세요")
	}
	client, err := agentClient()
	if err != nil {
		return err
	}
	defer client.Close()
	switch action {
	case "on", "off":
		var result map[string]int
		if err := callDaemon(client, "sharing.set", map[string]any{"controller_id": *tower, "enabled": action == "on"}, &result); err != nil {
			return err
		}
		if action == "on" {
			fmt.Fprintln(out, "공유를 켰습니다. 에이전트가 wmux peers·tell·handoff·report·inbox를 쓸 수 있습니다.")
		} else {
			fmt.Fprintf(out, "공유를 껐습니다. 아직 넘기지 않은 자율 메시지 %d개를 취소했습니다.\n", result["cancelled_autonomous"])
		}
	case "reset":
		var result map[string]int
		if err := callDaemon(client, "sharing.reset", map[string]any{"controller_id": *tower}, &result); err != nil {
			return err
		}
		fmt.Fprintf(out, "자율 대화 %d개를 다시 열었습니다.\n", result["conversations"])
	case "limit":
		if err := callDaemon(client, "sharing.limit", map[string]any{"controller_id": *tower, "limit": limit}, nil); err != nil {
			return err
		}
		fmt.Fprintf(out, "왕복 한도를 %d(으)로 정했습니다.\n", limit)
	default:
		return fmt.Errorf("알 수 없는 sharing 명령: %s", action)
	}
	return nil
}

func runAutomation(args []string, out io.Writer) error {
	if len(args) == 0 || (args[0] != "pause" && args[0] != "resume") {
		return fmt.Errorf("automation pause|resume --tower ID")
	}
	flags := flag.NewFlagSet("automation", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	tower := flags.String("tower", "", "관제탑 ID")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if *tower == "" {
		return fmt.Errorf("--tower를 지정해 주세요")
	}
	client, err := agentClient()
	if err != nil {
		return err
	}
	defer client.Close()
	if err := callDaemon(client, "automation."+args[0], map[string]any{"controller_id": *tower, "reason": "user"}, nil); err != nil {
		return err
	}
	if args[0] == "pause" {
		fmt.Fprintln(out, "자동 전달을 일시정지했습니다. 이미 넘긴 작업은 그대로이고, 지금 보내는 직접 지시는 나갑니다.")
	} else {
		fmt.Fprintln(out, "자동 전달을 재개했습니다. 기다리던 항목은 대기열 순서대로 이어 갑니다.")
	}
	return nil
}
