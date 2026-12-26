package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/superlucky84/wmux/internal/i18n"
	"github.com/superlucky84/wmux/internal/probe"
)

const helpEn = `  setup [--json] [--apply-codex-rules] [--apply-claude-statusline] [--apply-antigravity-statusline]
                       Check state folder, tmux 3.4+, CLI versions/logins, and Codex/Claude rules
                       The status line options turn the remaining limits of each session on (--remove-... turns them off)
  daemon run           Run the control-plane daemon in foreground (Ctrl+C to stop)
  daemon status [--json]
                       Show daemon status and tower summary
  daemon service print|install|remove [--enable]
                       Generate or manage a Linux systemd --user service unit
  tower create|list|main|sort|delete
                       Manage control towers and session list sorting
  session candidates|invite|launch|resume|restart|rename|role|move|exclude|remove
                       Manage tower member sessions
  join --tower ID [--alias A]
                       Join a control tower from inside a running agent CLI
  ui [--tower ID]      Open the control-tower TUI
  keys status|install|remove [--key v] [--persist]
                       Manage tmux popup key (auto-restored by daemon on reboot)
  status [--tmux] [--tower ID] [--json]
                       One-line summary for tmux status-right or JSON
  jump --attention [--tower ID] [--pick]
                       Jump to highest-priority session needing attention
  export --tower ID [--kind reply|report|log] [--to A] [--out FILE] [--copy]
                       Export reply, final report, or activity log as Markdown
  template list|show|save|delete|run
                       Manage workflow & session-set presets (human-approved proposal before execution)
  sharing on|off|reset|limit N --tower ID
                       Control peer sharing and autonomous turn limits
  automation pause|resume|auto-complete --tower ID
                       Control automation pause/resume and opt-in idle auto-complete
  relay status|on|off|config|reset [--tower ID] [--json]
                       Configure opt-in token-exhaustion auto-relay, auto-promote, and circuit breaker
  notify status|on|off|reset|test
                       Configure tmux and desktop notifications (test sends one; macOS asks to allow wmux)
  providers [--json]   Show detected CLI providers and capability levels
  usage [--json]       Show what is left of each service's 5-hour and weekly limits (no model call)
  mcp [config]         Run stdio MCP server (wmux_peers/tell/handoff/report/inbox/receive) or print setup snippets
  peers|tell|handoff|report|inbox|receive
                       Agent CLI coordination commands (--json, --stdin, --body-file)
  version [--short]    Show version, build info, and supported environments

Set WMUX_LANG=ko for Korean output or WMUX_LANG=en for English output.`

// reportedError marks an error already written to stdout (such as a structured --json failure) so main exits
// non-zero without appending a duplicate plain-text error line.
type reportedError struct{ err error }

func (e reportedError) Error() string { return e.err.Error() }
func (e reportedError) Unwrap() error { return e.err }

func isReportedError(err error) bool {
	var r reportedError
	return errors.As(err, &r)
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "__input_fixture" {
		probe.InputFixture(os.Stdin, os.Stdout)
		return
	}
	if err := runWithIO(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		if !isReportedError(err) {
			fmt.Fprintln(os.Stderr, "wmux:", err)
		}
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	return runWithIO(args, os.Stdin, out)
}

func runWithIO(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		if i18n.IsEnglish() {
			_, err := fmt.Fprintln(out, "wmux "+version+" — Human-Approved Multi-Agent Handoff & Fan-In Control Tower\n\n"+helpEn)
			return err
		}
		_, err := fmt.Fprintln(out, "wmux "+version+"\n\n"+controlHelp+"\n"+sessionHelp+"\n"+uiHelp+"\n"+statusHelp+"\n"+templateHelp+"\n"+sendHelp+"\n"+mainHelp+"\n"+sharingHelp+"\n"+relayHelp+"\n"+mcpHelp+"\n"+notifyHelp+"\n\n  doctor [--json]       실행 파일과 연동 후보 확인\n  probe codex          초기화·모델 목록 프로토콜 확인 (모델 실행 없음)\n  probe tmux           격리된 합성 입력으로 tmux 입력 충돌 실증\n  probe codex-live --project DIR --allow-model-calls\n                       격리 app-server·tmux에서 실제 Codex TUI와 네이티브 대기열 실증 (모델 호출 있음)\n  probe codex-shared --project DIR --allow-model-calls\n                       실행 중인 공유 daemon과 격리 테스트 pane 두 개의 대응·대기열 확인 (모델 약 3회)\n  version [--short]    버전·빌드 정보·지원 환경\n\n  (영어 출력: WMUX_LANG=en)")
		return err
	}
	switch args[0] {
	case "daemon":
		return runDaemon(args[1:], out)
	case "mcp":
		return runMCP(args[1:], in, out)
	case "template":
		return runTemplate(args[1:], in, out)
	case "tower":
		return runTower(args[1:], out)
	case "join":
		return runJoin(args[1:], out)
	case "setup":
		return runSetup(args[1:], out)
	case "session":
		return runSession(args[1:], out)
	case "providers":
		return runProviders(args[1:], out)
	case "usage":
		return runUsage(args[1:], out)
	case "relay":
		return runRelay(args[1:], out)
	case claudeStatusLine.command:
		return runStatusLine(claudeStatusLine, args[1:], os.Stdin, out)
	case agyStatusLine.command:
		return runStatusLine(agyStatusLine, args[1:], os.Stdin, out)
	case "ui":
		return runUI(args[1:], out)
	case "sidebar":
		return runSidebar(args[1:], out)
	case "pick":
		return runPick(args[1:], out)
	case "popup":
		return runPopup(args[1:], out)
	case "keys":
		return runKeys(args[1:], out)
	case "send":
		return runSend(args[1:], out)
	case "queue":
		return runQueue(args[1:], out)
	case "goto":
		return runGoto(args[1:], out)
	case "status":
		return runStatus(args[1:], out)
	case "jump":
		return runJump(args[1:], out)
	case "export":
		return runExport(args[1:], out)
	case "replies":
		return runReplies(args[1:], out)
	case "models":
		return runModels(args[1:], out)
	case "ask":
		return runAsk(args[1:], out)
	case "main-read":
		return runMainRead(args[1:], out)
	case "proposal":
		return runProposal(args[1:], out)
	case "peers":
		return runPeers(args[1:], out)
	case "tell", "handoff", "report":
		return runMessage(args[0], args[1:], in, out)
	case "receive":
		return runReceive(args[1:], out)
	case "inbox":
		return runInbox(args[1:], out)
	case "sharing":
		return runSharing(args[1:], out)
	case "automation":
		return runAutomation(args[1:], out)
	case "notify":
		return runNotify(args[1:], out)
	case "version", "--version":
		_, err := fmt.Fprintln(out, versionText(len(args) > 1 && args[1] == "--short"))
		return err
	case "doctor":
		flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		asJSON := flags.Bool("json", false, "JSON 결과")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return fmt.Errorf("doctor는 위치 인자를 받지 않습니다")
		}
		report := probe.Doctor(context.Background(), probe.ExecRunner{})
		if *asJSON {
			return writeJSON(out, report)
		}
		fmt.Fprintf(out, "wmux %s · %s/%s\n\n", version, report.OS, report.Arch)
		for _, tool := range report.Tools {
			fmt.Fprintf(out, "%-9s %-14s %s\n", tool.Name, tool.Status, tool.Version)
		}
		_, err := fmt.Fprintln(out, "\n버전·도움말 확인 결과입니다. 실제 자동 전달 지원은 아직 검증하지 않았습니다.")
		return err
	case "probe":
		if len(args) < 2 {
			return fmt.Errorf("probe codex 또는 probe tmux를 지정해 주세요")
		}
		if args[1] == "codex-live" {
			return runCodexLive(args[2:], out)
		}
		if args[1] == "codex-shared" {
			return runCodexReal(args[2:], out, true)
		}
		flags := flag.NewFlagSet("probe", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		timeout := flags.Duration("timeout", 10*time.Second, "최대 실행 시간")
		transport := flags.String("transport", "stdio", "Codex 실증 연결: stdio")
		if err := flags.Parse(args[2:]); err != nil {
			return err
		}
		if flags.NArg() != 0 || *timeout <= 0 || *timeout > time.Minute {
			return fmt.Errorf("실증 시간은 0초 초과 1분 이하로 지정해 주세요")
		}
		ctx, cancel := context.WithTimeout(context.Background(), *timeout)
		defer cancel()
		switch args[1] {
		case "codex":
			if *transport != "stdio" {
				return fmt.Errorf("현재 Codex 실증은 stdio만 지원합니다. Unix socket의 WebSocket 연결은 별도 검증 대상입니다")
			}
			return writeJSON(out, probe.CodexMetadata(ctx, *transport))
		case "tmux":
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			return writeJSON(out, probe.TmuxInput(ctx, exe))
		default:
			return fmt.Errorf("알 수 없는 실증 대상: %s", args[1])
		}
	default:
		return fmt.Errorf("알 수 없는 명령: %s (wmux help를 확인해 주세요)", args[0])
	}
}

func runCodexLive(args []string, out io.Writer) error {
	return runCodexReal(args, out, false)
}

func runCodexReal(args []string, out io.Writer, shared bool) error {
	name := "codex-live"
	if shared {
		name = "codex-shared"
	}
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	project := flags.String("project", "", "Codex가 이미 신뢰하는 테스트 전용 디렉터리")
	allow := flags.Bool("allow-model-calls", false, "실제 모델 호출 허용")
	keep := flags.Bool("keep-thread", false, "실증 thread를 보관 처리하지 않음")
	verbose := flags.Bool("verbose", false, "진행 상황을 stderr에 출력")
	stepTimeout := flags.Duration("step-timeout", 90*time.Second, "모델 turn 하나의 최대 대기 시간")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *project == "" {
		return fmt.Errorf("--project DIR을 지정해 주세요")
	}
	if !*allow {
		return fmt.Errorf("이 실증은 실제 Codex 모델을 여러 번 호출합니다. 동의하면 --allow-model-calls를 추가해 주세요")
	}
	if *stepTimeout <= 0 || *stepTimeout > 5*time.Minute {
		return fmt.Errorf("step-timeout은 0초 초과 5분 이하로 지정해 주세요")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	options := probe.CodexLiveOptions{Project: *project, StepTimeout: *stepTimeout, Archive: !*keep}
	if *verbose {
		options.Log = os.Stderr
	}
	if shared {
		return writeJSON(out, probe.CodexShared(ctx, options))
	}
	return writeJSON(out, probe.CodexLive(ctx, options))
}

func writeJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return encoder.Encode(value)
}
