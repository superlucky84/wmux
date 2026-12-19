package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/i18n"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
)

const sharingHelp = `  sharing on|off|reset|limit N --tower ID
                       에이전트끼리의 공유(기본 끔), 멈춘 자율 대화 다시 열기, 왕복 한도(기본 5, 0은 없음)
  automation pause|resume --tower ID
                       자동 전달 일시정지·재개 (지금 보내는 직접 지시는 일시정지 중에도 나감)
  automation auto-complete on|off [--after 30] --tower ID
                       유휴 자동 완료(opt-in, 기본 끔 · 기존 대기 작업 미소급 · 추정 완료 표시)
  receive [--wait 5m]  Antigravity 대화에서 관제 지시 한 건을 기다려 수신
에이전트가 자기 셸에서 쓰는 명령 (공유 켬·일시정지 아님일 때):
  peers [--json]       같은 관제탑의 다른 세션과 상태
  tell 별칭 [내용] [--stdin|--body-file 파일] [--json]
                       다른 세션에 메시지 (왕복 한도 안에서)
  handoff 별칭 [내용] [--stdin|--body-file 파일] [--json]
                       다음 담당자에게 작업 인계
  handoff --for 지시ID [결과] [--stdin|--body-file 파일] [--json]
                       승인된 다음 담당자에게 결과와 작업 인계
  report --for 지시ID [결과] [--stdin|--body-file 파일] [--json]
                       마지막 작업의 결과를 관제탑에 보고
  inbox [--json]       나에게 온 메시지 받기`

const maxAgentBodyReadBytes = controller.MaxPlanBody + 64*1024

type agentErrorOutput struct {
	OK              bool     `json:"ok"`
	Code            string   `json:"code"`
	Reason          string   `json:"reason"`
	PendingIDs      []string `json:"pending_ids"`
	SuggestedAction string   `json:"suggested_action,omitempty"`
}

type agentPeersOutput struct {
	OK    bool              `json:"ok"`
	Peers []controller.Peer `json:"peers"`
}

type agentInboxOutput struct {
	OK       bool                      `json:"ok"`
	Messages []controller.InboxMessage `json:"messages"`
}

type agentMessageOutput struct {
	OK                bool   `json:"ok"`
	Command           string `json:"command"`
	ForInstructionID  string `json:"for_instruction_id,omitempty"`
	To                string `json:"to,omitempty"`
	InstructionID     string `json:"instruction_id"`
	ConversationID    string `json:"conversation_id,omitempty"`
	RemainingMessages *int   `json:"remaining_messages,omitempty"`
	Stopped           *bool  `json:"stopped,omitempty"`
}

type cliAgentError struct {
	code            string
	reason          string
	pendingIDs      []string
	suggestedAction string
}

func (e *cliAgentError) Error() string { return e.reason }

func isKnownMessageOptionToken(arg string) bool {
	switch arg {
	case "--", "--json", "--stdin", "--for", "--body-file", "-h", "--help":
		return true
	}
	return strings.HasPrefix(arg, "--for=") || strings.HasPrefix(arg, "--body-file=")
}

func containsFlagBeforeTerminator(args []string, target string) bool {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return false
		}
		if a == target {
			return true
		}
		if (a == "--for" || a == "--body-file") && i+1 < len(args) {
			next := args[i+1]
			if a == "--for" && !strings.HasPrefix(next, "-") {
				i++
			} else if a == "--body-file" && !isKnownMessageOptionToken(next) {
				i++
			}
		}
	}
	return false
}

func isUnknownLongFlag(arg string) bool {
	return strings.HasPrefix(arg, "--") && len(arg) > 2 && !strings.ContainsAny(arg, " \t\r\n") && strings.Trim(arg, "-") != ""
}

func defaultSuggestedAction(code string) string {
	switch code {
	case "not_member":
		return i18n.T(
			"사용자에게 이 세션을 관제탑에 초대(wmux join 또는 TUI Ctrl+N)해 달라고 요청하세요",
			"Ask the operator to invite this session to a control tower (wmux join or TUI Ctrl+N).",
		)
	case "stale_membership":
		return i18n.T(
			"현재 세션이 관제탑에서 제외되었거나 재참여되었습니다. 사용자에게 세션 상태를 확인해 달라고 요청하세요",
			"This session was excluded or re-joined under a new epoch. Ask the operator to check session status.",
		)
	case "sharing_disabled":
		return i18n.T(
			"사용자에게 관제탑에서 공유를 켜 달라고 요청하세요 (TUI Ctrl+K → 공유 켜기 또는 wmux sharing on --tower <ID>)",
			"Ask the operator to enable sharing on the tower (TUI /share or wmux sharing on --tower <ID>).",
		)
	case "automation_paused":
		return i18n.T(
			"사용자에게 자동 전달 재개를 요청하세요 (TUI /pause 또는 wmux automation resume --tower <ID>)",
			"Ask the operator to resume automation (TUI /pause or wmux automation resume --tower <ID>).",
		)
	case "conversation_limit":
		return i18n.T(
			"사용자에게 자율 대화를 다시 열어 달라고 요청하세요 (wmux sharing reset --tower <ID>)",
			"Ask the operator to reset the autonomous conversation limit (wmux sharing reset --tower <ID>).",
		)
	case "policy":
		return i18n.T(
			"사용자에게 관제탑의 공유 및 자동 전달 상태를 확인해 달라고 요청하세요",
			"Ask the operator to check sharing and automation status on the tower.",
		)
	case "not_found", "instruction_not_found":
		return i18n.T(
			"지시 ID를 확인하거나 wmux inbox --json 으로 수신함을 확인하세요",
			"Verify the instruction ID or check pending items with wmux inbox --json (or wmux_inbox).",
		)
	case "out_of_scope":
		return i18n.T(
			"이 세션에 배정된 지시 ID인지 확인하세요",
			"Verify that the instruction ID belongs to this session.",
		)
	case "transition", "not_awaiting_handoff":
		return i18n.T(
			"현재 인계 또는 보고 대기 중인 지시가 맞는지 확인하세요",
			"Verify that the instruction is currently awaiting handoff or report.",
		)
	case "proposal_changed":
		return i18n.T(
			"다음 담당자 세션이 변경되었습니다. 사용자에게 관제탑에서 대상 세션 상태를 확인해 달라고 요청하세요",
			"The next target session changed. Ask the operator to check the target session in the tower.",
		)
	case "daemon_unavailable":
		return i18n.T(
			"사용자에게 wmux 데몬 실행(brew services start wmux, systemctl --user start wmux 또는 wmux daemon run)을 요청하세요",
			"Ask the operator to start the wmux daemon (brew services start wmux, systemctl --user start wmux, or wmux daemon run).",
		)
	default:
		return i18n.T(
			"오류 내용을 확인한 뒤 다시 실행하세요",
			"Inspect the error reason and retry.",
		)
	}
}

func buildAgentErrorPayload(err error) agentErrorOutput {
	payload := agentErrorOutput{
		OK:         false,
		Code:       "internal",
		Reason:     err.Error(),
		PendingIDs: []string{},
	}
	var cliErr *cliAgentError
	var protoErr *transport.Error
	switch {
	case errors.As(err, &cliErr):
		payload.Code = cliErr.code
		payload.Reason = cliErr.reason
		if cliErr.pendingIDs != nil {
			payload.PendingIDs = cliErr.pendingIDs
		}
		payload.SuggestedAction = cliErr.suggestedAction
	case errors.As(err, &protoErr):
		payload.Code = protoErr.Code
		payload.Reason = protoErr.Message
		if len(protoErr.Details) > 0 {
			var detail controller.AgentErrorDetail
			if json.Unmarshal(protoErr.Details, &detail) == nil {
				if detail.Reason != "" {
					payload.Reason = detail.Reason
				}
				if detail.PendingIDs != nil {
					payload.PendingIDs = detail.PendingIDs
				}
				if detail.SuggestedAction != "" {
					payload.SuggestedAction = detail.SuggestedAction
				}
			}
		}
	default:
		if strings.Contains(err.Error(), "관제 데몬이 실행 중이 아닙니다") {
			payload.Code = "daemon_unavailable"
		}
	}
	if payload.SuggestedAction == "" {
		payload.SuggestedAction = defaultSuggestedAction(payload.Code)
	}
	return payload
}

func failAgentCommand(out io.Writer, asJSON bool, err error) error {
	if !asJSON {
		return err
	}
	_ = writeJSON(out, buildAgentErrorPayload(err))
	return reportedError{err: err}
}

func parseSimpleAgentFlags(command string, args []string) (asJSON bool, help bool, err error) {
	asJSON = containsFlagBeforeTerminator(args, "--json")
	for _, a := range args {
		switch a {
		case "--json":
			asJSON = true
		case "-h", "--help":
			help = true
		default:
			if strings.HasPrefix(a, "-") {
				return asJSON, false, &cliAgentError{
					code:            "invalid_args",
					reason:          fmt.Sprintf("알 수 없는 옵션: %s", a),
					suggestedAction: fmt.Sprintf("wmux %s [--json]", command),
				}
			}
			return asJSON, false, &cliAgentError{
				code:            "invalid_args",
				reason:          fmt.Sprintf("%s는 위치 인자를 받지 않습니다: %s", command, a),
				suggestedAction: fmt.Sprintf("wmux %s [--json]", command),
			}
		}
	}
	return asJSON, help, nil
}

type parsedMessageArgs struct {
	asJSON    bool
	help      bool
	fromStdin bool
	bodyFile  string
	hasFor    bool
	forID     string
	to        string
	bodyParts []string
}

func messageUsageHint(command string) string {
	switch command {
	case "report":
		return "wmux report --for <지시ID> [<결과> | --stdin | --body-file <파일>] [--json]"
	case "handoff":
		return "wmux handoff (--for <지시ID> | <별칭>) [<결과> | --stdin | --body-file <파일>] [--json]"
	default:
		return "wmux tell <별칭> [<내용> | --stdin | --body-file <파일>] [--json]"
	}
}

func parseMessageArgs(command string, args []string) (parsedMessageArgs, error) {
	res := parsedMessageArgs{asJSON: containsFlagBeforeTerminator(args, "--json")}
	var pos []string
	afterTerminator := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if afterTerminator {
			pos = append(pos, a)
			continue
		}
		switch {
		case a == "--":
			afterTerminator = true
		case a == "-h" || a == "--help":
			res.help = true
			return res, nil
		case a == "--json":
			res.asJSON = true
		case a == "--stdin":
			res.fromStdin = true
		case a == "--body-file":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" || isKnownMessageOptionToken(args[i+1]) {
				return res, &cliAgentError{
					code:            "invalid_args",
					reason:          "--body-file 뒤에 파일 경로를 지정해 주세요",
					suggestedAction: messageUsageHint(command),
				}
			}
			if res.bodyFile != "" {
				return res, &cliAgentError{
					code:            "invalid_args",
					reason:          "--body-file은 한 번만 지정할 수 있습니다",
					suggestedAction: messageUsageHint(command),
				}
			}
			i++
			res.bodyFile = args[i]
		case strings.HasPrefix(a, "--body-file="):
			val := strings.TrimPrefix(a, "--body-file=")
			if strings.TrimSpace(val) == "" {
				return res, &cliAgentError{
					code:            "invalid_args",
					reason:          "--body-file 뒤에 파일 경로를 지정해 주세요",
					suggestedAction: messageUsageHint(command),
				}
			}
			if res.bodyFile != "" {
				return res, &cliAgentError{
					code:            "invalid_args",
					reason:          "--body-file은 한 번만 지정할 수 있습니다",
					suggestedAction: messageUsageHint(command),
				}
			}
			res.bodyFile = val
		case a == "--for":
			if command == "tell" {
				return res, &cliAgentError{
					code:            "invalid_args",
					reason:          "tell은 --for 옵션을 지원하지 않습니다",
					suggestedAction: messageUsageHint(command),
				}
			}
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" || strings.HasPrefix(args[i+1], "-") {
				return res, &cliAgentError{
					code:            "invalid_args",
					reason:          "--for 뒤에 지시 ID를 지정해 주세요",
					suggestedAction: messageUsageHint(command),
				}
			}
			if res.hasFor {
				return res, &cliAgentError{
					code:            "invalid_args",
					reason:          "--for는 한 번만 지정할 수 있습니다",
					suggestedAction: messageUsageHint(command),
				}
			}
			i++
			res.hasFor = true
			res.forID = strings.TrimSpace(args[i])
		case strings.HasPrefix(a, "--for="):
			if command == "tell" {
				return res, &cliAgentError{
					code:            "invalid_args",
					reason:          "tell은 --for 옵션을 지원하지 않습니다",
					suggestedAction: messageUsageHint(command),
				}
			}
			val := strings.TrimSpace(strings.TrimPrefix(a, "--for="))
			if val == "" || strings.HasPrefix(val, "-") {
				return res, &cliAgentError{
					code:            "invalid_args",
					reason:          "--for 뒤에 지시 ID를 지정해 주세요",
					suggestedAction: messageUsageHint(command),
				}
			}
			if res.hasFor {
				return res, &cliAgentError{
					code:            "invalid_args",
					reason:          "--for는 한 번만 지정할 수 있습니다",
					suggestedAction: messageUsageHint(command),
				}
			}
			res.hasFor = true
			res.forID = val
		case isUnknownLongFlag(a):
			return res, &cliAgentError{
				code:            "invalid_args",
				reason:          fmt.Sprintf("알 수 없는 옵션: %s", a),
				suggestedAction: messageUsageHint(command),
			}
		default:
			pos = append(pos, a)
		}
	}
	if res.fromStdin && res.bodyFile != "" {
		return res, &cliAgentError{
			code:            "invalid_args",
			reason:          "--stdin과 --body-file은 함께 쓸 수 없습니다",
			suggestedAction: "본문 입력 방식(위치 인자, --stdin, --body-file 중 하나)만 선택해 다시 실행하세요",
		}
	}
	switch {
	case command == "report":
		res.bodyParts = pos
		if !res.hasFor && !res.fromStdin && res.bodyFile == "" && len(res.bodyParts) == 0 {
			return res, &cliAgentError{
				code:            "invalid_args",
				reason:          "wmux report --for 지시ID <결과 | --stdin | --body-file 파일>",
				suggestedAction: messageUsageHint(command),
			}
		}
	case command == "handoff" && res.hasFor:
		res.bodyParts = pos
	default:
		if len(pos) == 0 {
			return res, &cliAgentError{
				code:            "invalid_args",
				reason:          fmt.Sprintf("wmux %s 별칭 <내용 | --stdin | --body-file 파일>", command),
				suggestedAction: messageUsageHint(command),
			}
		}
		res.to = strings.TrimSpace(pos[0])
		if res.to == "" {
			return res, &cliAgentError{
				code:            "invalid_args",
				reason:          "대상 별칭이 비어 있습니다",
				suggestedAction: "wmux peers --json 으로 대상 별칭을 확인한 뒤 다시 실행하세요",
			}
		}
		res.bodyParts = pos[1:]
	}
	if (res.fromStdin || res.bodyFile != "") && len(res.bodyParts) > 0 {
		return res, &cliAgentError{
			code:            "invalid_args",
			reason:          "--stdin 또는 --body-file을 쓸 때는 위치 인자 본문을 함께 넘길 수 없습니다",
			suggestedAction: "본문 입력 방식(위치 인자, --stdin, --body-file 중 하나)만 선택해 다시 실행하세요",
		}
	}
	if !res.fromStdin && res.bodyFile == "" && len(res.bodyParts) == 0 {
		usage := fmt.Sprintf("wmux %s 별칭 <내용 | --stdin | --body-file 파일>", command)
		if command == "report" || res.hasFor {
			usage = fmt.Sprintf("wmux %s --for 지시ID <결과 | --stdin | --body-file 파일>", command)
		}
		return res, &cliAgentError{
			code:            "invalid_args",
			reason:          usage,
			suggestedAction: messageUsageHint(command),
		}
	}
	return res, nil
}

func readMessageBody(parsed parsedMessageArgs, in io.Reader) (string, error) {
	var raw string
	switch {
	case parsed.fromStdin:
		if in == nil {
			in = os.Stdin
		}
		data, err := io.ReadAll(io.LimitReader(in, maxAgentBodyReadBytes+1))
		if err != nil {
			return "", &cliAgentError{
				code:            "stdin_error",
				reason:          fmt.Sprintf("표준 입력을 읽지 못했습니다: %v", err),
				suggestedAction: "표준 입력(heredoc 등) 또는 --body-file로 내용을 전달해 다시 실행하세요",
			}
		}
		if len(data) > maxAgentBodyReadBytes {
			return "", &cliAgentError{
				code:            "body_too_large",
				reason:          fmt.Sprintf("내용이 %d바이트를 넘습니다", controller.MaxPlanBody),
				suggestedAction: fmt.Sprintf("핵심 요약만 남겨 %d바이트 이하로 줄인 뒤 다시 실행하세요", controller.MaxPlanBody),
			}
		}
		raw = string(data)
	case parsed.bodyFile != "":
		f, err := os.Open(parsed.bodyFile)
		if err != nil {
			return "", &cliAgentError{
				code:            "body_file_error",
				reason:          fmt.Sprintf("본문 파일을 읽지 못했습니다: %v", err),
				suggestedAction: "--body-file 경로와 파일 읽기 권한을 확인한 뒤 다시 실행하세요",
			}
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, maxAgentBodyReadBytes+1))
		if err != nil {
			return "", &cliAgentError{
				code:            "body_file_error",
				reason:          fmt.Sprintf("본문 파일을 읽지 못했습니다: %v", err),
				suggestedAction: "--body-file 경로와 파일 읽기 권한을 확인한 뒤 다시 실행하세요",
			}
		}
		if len(data) > maxAgentBodyReadBytes {
			return "", &cliAgentError{
				code:            "body_too_large",
				reason:          fmt.Sprintf("내용이 %d바이트를 넘습니다", controller.MaxPlanBody),
				suggestedAction: fmt.Sprintf("핵심 요약만 남겨 %d바이트 이하로 줄인 뒤 다시 실행하세요", controller.MaxPlanBody),
			}
		}
		raw = string(data)
	default:
		raw = strings.Join(parsed.bodyParts, " ")
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", &cliAgentError{
			code:            "empty_body",
			reason:          "보낼 내용이 비어 있습니다",
			suggestedAction: "비어 있지 않은 내용을 위치 인자, --stdin, 또는 --body-file로 전달하세요",
		}
	}
	if len(trimmed) > controller.MaxPlanBody {
		return "", &cliAgentError{
			code:            "body_too_large",
			reason:          fmt.Sprintf("내용이 %d바이트를 넘습니다 (현재 %d바이트)", controller.MaxPlanBody, len(trimmed)),
			suggestedAction: fmt.Sprintf("핵심 요약만 남겨 %d바이트 이하로 줄인 뒤 다시 실행하세요", controller.MaxPlanBody),
		}
	}
	return trimmed, nil
}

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
	asJSON, help, err := parseSimpleAgentFlags("peers", args)
	if err != nil {
		return failAgentCommand(out, asJSON, err)
	}
	if help {
		_, err := fmt.Fprintln(out, "사용법: wmux peers [--json]")
		return err
	}
	client, err := agentClient()
	if err != nil {
		return failAgentCommand(out, asJSON, err)
	}
	defer client.Close()
	var peers []controller.Peer
	if err := callDaemon(client, "agent.peers", map[string]any{"native_env": agentEnv()}, &peers); err != nil {
		return failAgentCommand(out, asJSON, err)
	}
	if asJSON {
		if peers == nil {
			peers = []controller.Peer{}
		}
		return writeJSON(out, agentPeersOutput{OK: true, Peers: peers})
	}
	if len(peers) == 0 {
		fmt.Fprintln(out, "같은 관제탑에 다른 세션이 없습니다.")
	}
	for _, p := range peers {
		task := p.TaskState
		if task == "" {
			task = "-"
		}
		roleTag := ""
		if p.Role != "" {
			roleTag = "  역할 " + p.Role
		}
		fmt.Fprintf(out, "%s  %s  상태 %s  현재 작업 %s%s\n", p.Alias, p.Provider, p.Activity, task, roleTag)
	}
	return nil
}

func runMessage(command string, args []string, in io.Reader, out io.Writer) error {
	parsed, err := parseMessageArgs(command, args)
	if err != nil {
		return failAgentCommand(out, parsed.asJSON, err)
	}
	if parsed.help {
		_, err := fmt.Fprintln(out, "사용법:", messageUsageHint(command))
		return err
	}
	body, err := readMessageBody(parsed, in)
	if err != nil {
		return failAgentCommand(out, parsed.asJSON, err)
	}
	client, err := agentClient()
	if err != nil {
		return failAgentCommand(out, parsed.asJSON, err)
	}
	defer client.Close()
	var told controller.Told
	if err := callDaemon(client, "agent."+command, map[string]any{
		"to":             parsed.to,
		"instruction_id": parsed.forID,
		"body":           body,
		"native_env":     agentEnv(),
	}, &told); err != nil {
		return failAgentCommand(out, parsed.asJSON, err)
	}
	if parsed.asJSON {
		res := agentMessageOutput{
			OK:               true,
			Command:          command,
			ForInstructionID: parsed.forID,
			To:               told.To,
			InstructionID:    told.InstructionID,
			ConversationID:   told.ConversationID,
		}
		if res.To == "" {
			res.To = parsed.to
		}
		if command != "report" {
			rem := told.Remaining
			stopped := told.Stopped
			res.RemainingMessages = &rem
			res.Stopped = &stopped
		}
		return writeJSON(out, res)
	}
	switch command {
	case "report":
		fmt.Fprintf(out, "관제탑에 결과를 보고했습니다(%s).\n", parsed.forID)
		return nil
	case "handoff":
		fmt.Fprintf(out, "인계를 등록했습니다(%s).", told.InstructionID)
	default:
		fmt.Fprintf(out, "%s에게 보냈습니다(%s).", parsed.to, told.InstructionID)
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
	asJSON, help, err := parseSimpleAgentFlags("inbox", args)
	if err != nil {
		return failAgentCommand(out, asJSON, err)
	}
	if help {
		_, err := fmt.Fprintln(out, "사용법: wmux inbox [--json]")
		return err
	}
	client, err := agentClient()
	if err != nil {
		return failAgentCommand(out, asJSON, err)
	}
	defer client.Close()
	var list []controller.InboxMessage
	if err := callDaemon(client, "agent.inbox", map[string]any{"native_env": agentEnv()}, &list); err != nil {
		return failAgentCommand(out, asJSON, err)
	}
	if asJSON {
		if list == nil {
			list = []controller.InboxMessage{}
		}
		return writeJSON(out, agentInboxOutput{OK: true, Messages: list})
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
	if len(args) == 0 {
		return fmt.Errorf("automation pause|resume|auto-complete --tower ID")
	}
	if args[0] == "auto-complete" {
		if len(args) < 2 || (args[1] != "on" && args[1] != "off") {
			return fmt.Errorf("automation auto-complete on|off [--after 30] --tower ID")
		}
		flags := flag.NewFlagSet("automation auto-complete", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		tower := flags.String("tower", "", "관제탑 ID")
		after := flags.Int("after", 0, "응답 후 유휴 대기 시간(초, 5~3600, 생략 시 현재/기본 30초)")
		if err := flags.Parse(args[2:]); err != nil {
			return err
		}
		if *tower == "" || flags.NArg() != 0 {
			return fmt.Errorf("사용법: wmux automation auto-complete on|off [--after 30] --tower ID")
		}
		client, err := agentClient()
		if err != nil {
			return err
		}
		defer client.Close()
		enabled := args[1] == "on"
		var res struct {
			Enabled  bool `json:"enabled"`
			AfterSec int  `json:"after_sec"`
		}
		if err := callDaemon(client, "automation.auto_complete", map[string]any{
			"controller_id": *tower,
			"enabled":       enabled,
			"after_sec":     *after,
		}, &res); err != nil {
			return err
		}
		if enabled {
			fmt.Fprintf(out, "자동 완료를 켰습니다 (응답 후 유휴 %d초 지속 시 추정 완료 · 기존 대기 작업 미소급).\n", res.AfterSec)
		} else {
			fmt.Fprintln(out, "자동 완료를 껐습니다 (수동 완료 확인 y만 사용).")
		}
		return nil
	}
	if args[0] != "pause" && args[0] != "resume" {
		return fmt.Errorf("automation pause|resume|auto-complete --tower ID")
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
