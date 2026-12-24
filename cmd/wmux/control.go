package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/i18n"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/antigravity"
	"github.com/superlucky84/wmux/internal/providers/claude"
	"github.com/superlucky84/wmux/internal/providers/codex"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
	"github.com/superlucky84/wmux/internal/tui"
)

const controlHelp = `  setup [--json] [--apply-codex-rules] [--apply-claude-statusline] [--apply-antigravity-statusline]
                       상태 폴더·tmux 3.4+·CLI 버전과 로그인·Codex/Claude 규칙 확인 (기본 읽기 전용)
                       상태줄 옵션은 세션별 남은 한도 받기를 켬 (끄기: --remove-…)
  daemon run           관제 데몬을 전경에서 실행 (Ctrl+C로 종료)
  daemon status [--json]
                       데몬 상태와 관제탑 요약
  daemon service print|install|remove [--enable]
                       Linux systemd 사용자 서비스 유닛 출력·설치·제거
  tower create NAME [--main-provider P] [--main-model M] [--tmux-socket S]
                       관제탑 만들기
  tower list [--json]  관제탑과 소속 세션 목록
  tower main claude|codex|antigravity [--model M] --tower ID
                       메인 없는 관제탑의 메인 고르기 · 같은 서비스의 모델 바꾸기 (목록: wmux models)
  tower sort created|tmux|project|recent|manual --tower ID
                       관제탑 내 세션 목록 정렬·그룹화 모드 변경 (기본: created, recent: 확인 필요·새 응답·최근 응답이 위)
  tower delete ID      관제탑 삭제 (소속 세션의 원래 CLI와 대화는 유지)`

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
		extendPath()
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		codexAdapter := codex.New()
		claudeAdapter := claude.New()
		claudeAdapter.UsageFile = claude.UsageFile(home)
		agyAdapter := antigravity.New()
		agyAdapter.UsageFile = antigravity.UsageFile(home)
		defer codexAdapter.Close()
		self, _ := os.Executable()
		d := &daemon.Daemon{Home: home, Version: version, AutoBindBin: self, DefaultTower: i18n.T("기본", "Default"), Adapters: map[string]controller.Adapter{
			"codex": codexAdapter, "claude": claudeAdapter, "antigravity": agyAdapter}}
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
	case "service":
		return runDaemonService(args[1:], out)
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
		socket := flags.String("tmux-socket", "", "관제탑이 쓰는 tmux 서버 socket (기본: 현재 tmux)")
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
		if *socket == "" {
			*socket = tmuxSocketFromEnv()
		}
		if err := callDaemon(client, "tower.create", controller.Controller{Name: args[1], MainProvider: *provider, MainModel: *model,
			TmuxServer: *socket}, &created); err != nil {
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
	case "main":
		const usage = "사용법: wmux tower main claude|codex|antigravity [--model M] --tower ID"
		if len(args) < 2 || strings.HasPrefix(args[1], "-") {
			return errors.New(usage)
		}
		flags := flag.NewFlagSet("tower main", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		tower := flags.String("tower", "", "관제탑 ID")
		model := flags.String("model", "", "메인 모델 (비우면 CLI 기본값)")
		if err := flags.Parse(args[2:]); err != nil {
			return err
		}
		if *tower == "" || flags.NArg() != 0 {
			return errors.New(usage)
		}
		client, err := connect(home)
		if err != nil {
			return err
		}
		defer client.Close()
		provider := strings.ToLower(strings.TrimSpace(args[1]))
		if err := callDaemonFor(client, 40*time.Second, "tower.set_main", map[string]any{
			"controller_id": *tower, "main_provider": provider, "main_model": *model,
		}, nil); err != nil {
			return err
		}
		shown := *model
		if shown == "" {
			shown = "기본값"
		}
		fmt.Fprintf(out, "관제탑 %s의 메인을 정했습니다: %s / %s\n", *tower, provider, shown)
		return nil
	case "sort":
		if len(args) < 2 {
			return fmt.Errorf("사용법: wmux tower sort created|tmux|project|recent|manual --tower ID")
		}
		mode := controller.SessionSort(strings.ToLower(strings.TrimSpace(args[1])))
		if !controller.ValidSessionSort(mode) {
			return fmt.Errorf("지원하지 않는 정렬 모드입니다: %q (created, tmux, project, recent, manual)", args[1])
		}
		flags := flag.NewFlagSet("tower sort", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		tower := flags.String("tower", "", "관제탑 ID")
		if err := flags.Parse(args[2:]); err != nil {
			return err
		}
		if *tower == "" || flags.NArg() != 0 {
			return fmt.Errorf("사용법: wmux tower sort created|tmux|project|recent|manual --tower ID")
		}
		client, err := connect(home)
		if err != nil {
			return err
		}
		defer client.Close()
		if err := callDaemon(client, "tower.sort", map[string]any{
			"controller_id": *tower,
			"session_sort":  mode,
		}, nil); err != nil {
			return err
		}
		fmt.Fprintf(out, "관제탑 %s의 세션 목록 정렬을 %s(으)로 변경했습니다.\n", *tower, mode)
		return nil
	case "delete":
		flags := flag.NewFlagSet("tower delete", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		tower := flags.String("tower", "", "관제탑 ID")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		id := *tower
		if id == "" && flags.NArg() > 0 {
			id = flags.Arg(0)
		}
		if id == "" {
			return fmt.Errorf("삭제할 관제탑 ID를 지정해 주세요 (wmux tower delete ID)")
		}
		client, err := connect(home)
		if err != nil {
			return err
		}
		defer client.Close()
		var result map[string]any
		if err := callDaemon(client, "tower.delete", map[string]any{"controller_id": id}, &result); err != nil {
			return err
		}
		tui.ClearLastTower(home, id)
		fmt.Fprintf(out, "관제탑 %s를 삭제했습니다. 원래 CLI와 대화는 그대로 유지됩니다.\n", id)
		return nil
	default:
		return fmt.Errorf("알 수 없는 tower 명령: %s", args[0])
	}
}

func connect(home string) (*transport.Client, error) {
	return connectContext(context.Background(), home)
}

func connectContext(parent context.Context, home string) (*transport.Client, error) {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	client, hello, err := transport.Dial(ctx, home, 0, "wmux-cli")
	if err != nil {
		if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
			return nil, fmt.Errorf("관제 데몬이 실행 중이 아닙니다. brew services start wmux 또는 wmux daemon run으로 시작해 주세요")
		}
		return nil, err
	}
	if note := versionNote(hello.Version); note != "" {
		fmt.Fprintln(os.Stderr, note)
	}
	return client, nil
}

func callDaemon(client *transport.Client, method string, params, out any) error {
	return callDaemonContext(context.Background(), client, 10*time.Second, method, params, out)
}

// callDaemonFor waits longer for requests that start a CLI.
func callDaemonFor(client *transport.Client, timeout time.Duration, method string, params, out any) error {
	return callDaemonContext(context.Background(), client, timeout, method, params, out)
}

func callDaemonContext(parent context.Context, client *transport.Client, timeout time.Duration, method string, params, out any) error {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	return client.Call(ctx, method, params, out)
}

// runProviders shows what each provider supports and why, and its login state.
func runProviders(args []string, out io.Writer) error {
	asJSON := len(args) == 1 && args[0] == "--json"
	home, err := store.DefaultHome()
	if err != nil {
		return err
	}
	client, err := connect(home)
	if err != nil {
		return err
	}
	defer client.Close()
	var list []daemon.ProviderStatus
	if err := callDaemonFor(client, time.Minute, "providers.status", nil, &list); err != nil {
		return err
	}
	if asJSON {
		return writeJSON(out, list)
	}
	for _, p := range list {
		fmt.Fprintf(out, "%s  로그인: %s\n", p.Provider, p.Login)
		for _, capability := range []providers.Capability{providers.CapBind, providers.CapObserve, providers.CapSubmit, providers.CapReceiptLookup,
			providers.CapInterrupt, providers.CapResume, providers.CapRestart, providers.CapMainPlan} {
			support, ok := p.Capabilities[capability]
			if !ok {
				support = providers.Support{Level: providers.Unknown}
			}
			fmt.Fprintf(out, "  %-14s %-12s %s\n", capability, support.Level, support.Reason)
		}
	}
	return nil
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
		extras := " · ⚠ 메인 없음"
		if t.MainProvider != "" {
			extras = " · 메인 " + strings.TrimSuffix(t.MainProvider+"/"+t.MainModel, "/")
		}
		if t.MainReadReplies {
			extras += " · 메인읽기 켬"
		}
		if t.AutoComplete {
			sec := t.AutoCompleteAfterSec
			if sec <= 0 {
				sec = controller.DefaultAutoCompleteAfterSec
			}
			extras += fmt.Sprintf(" · 자동완료 %d초", sec)
		}
		if t.SessionSort != "" && t.SessionSort != controller.SessionSortCreated {
			extras += " · 정렬:" + string(t.SessionSort)
		}
		fmt.Fprintf(out, "%s  %s  [%s · %s%s · 세션 %d · 주의 %d]\n", t.ID, t.Name, state, sharing, extras, len(t.Sessions), t.Attention)
		for _, s := range t.Sessions {
			meta := ""
			if s.Role != "" {
				meta += " [" + s.Role + "]"
			}
			if s.TmuxSession != "" {
				meta += " tmux:" + s.TmuxSession
			}
			if s.GitBranch != "" {
				meta += " git:" + s.GitBranch
				if s.GitWorktree {
					meta += "(wt)"
				}
			}
			fmt.Fprintf(out, "    %-6s %-12s %-18s 주의 %d%s\n", s.Alias, s.Provider, s.Activity, s.Attention, meta)
		}
	}
}

const sessionHelp = `  join --tower ID --alias A [--session S] | join --code CODE
                       에이전트 CLI 안에서 실행해 그 pane을 관제탑에 참여 (예: !wmux join ...)
  session candidates --tower ID
                       관제탑 tmux 서버의 pane 후보 (화면 내용은 읽지 않음)
  session invite --tower ID --pane %N --alias A
                       관제에서 pane 초대
  session launch --tower ID --provider P --root DIR --alias A [--target T] [--split]
                       새 세션 실행 (실행 의도를 먼저 기록, 재시작 때 다시 띄우지 않음)
  session resume --tower ID --session S [--root DIR] [--target T] [--split]
                       CLI가 끝난 세션의 원래 대화를 새 pane에서 다시 열기
  session restart --tower ID --session S --confirm
                       idle인 CLI를 종료하고 원래 대화로 다시 열기
  session exclude --tower ID --session S
                       관제에서만 제외 (CLI와 작업은 그대로)
  session remove --tower ID --session S
                       제외된 세션을 목록에서 완전히 삭제 (별칭 재사용 가능, CLI는 유지)
  session rename --tower ID --session S --alias A
                       초대된 세션의 별칭(이름) 변경
  session role --tower ID --session S [--clear | --role 역할 | 역할]
                       세션 역할(Role) 태그 설정 또는 해제 (메인 에이전트 역할 라우팅에 활용)
  providers [--json]   서비스별 기능 수준(전달·중단·재개·재시작)과 로그인 상태
  usage [--json]       서비스별 5시간·주간 남은 한도와 초기화 시각 (모델 호출 없음)`

// nativeEnvKeys are the only environment values a join passes on: the conversation IDs agent CLIs give their
// commands.
var nativeEnvKeys = []string{"CODEX_THREAD_ID", "ANTIGRAVITY_CONVERSATION_ID"}

func runJoin(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("join", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	tower := flags.String("tower", "", "관제탑 ID")
	alias := flags.String("alias", "", "세션 별칭")
	session := flags.String("session", "", "제외됐던 세션에 다시 참여")
	code := flags.String("code", "", "관제에서 초대할 때 받은 짝 맞추기 코드")
	if err := flags.Parse(args); err != nil {
		return err
	}
	socket, pane := tmuxSocketFromEnv(), os.Getenv("TMUX_PANE")
	// Without TMUX_PANE the daemon finds the pane from this process's ancestry on the tower's tmux server.
	if *code == "" && (*tower == "" || (*alias == "" && *session == "")) {
		return fmt.Errorf("--tower와 --alias(또는 --session)를 지정해 주세요")
	}
	env := map[string]string{}
	for _, key := range nativeEnvKeys {
		if value := os.Getenv(key); value != "" {
			env[key] = value
		}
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
	var result daemon.AttachResult
	if err := callDaemon(client, "session.join", map[string]any{"controller_id": *tower, "alias": *alias, "session_id": *session,
		"tmux_socket": socket, "pane_id": pane, "native_env": env, "code": *code}, &result); err != nil {
		return err
	}
	if result.Pending {
		_, err = fmt.Fprintf(out, "확인 중입니다: 세션 %s. 이 명령의 기록을 확인한 뒤 대화가 연결됩니다\n", result.SessionID)
		return err
	}
	_, err = fmt.Fprintf(out, "참여했습니다: 세션 %s (가입 세대 %d)\n", result.SessionID, result.Epoch)
	if result.Provider == "antigravity" && err == nil {
		printAttachHint(out, result)
	}
	return err
}

func tmuxSocketFromEnv() string {
	value := os.Getenv("TMUX")
	for i := 0; i < len(value); i++ {
		if value[i] == ',' {
			return value[:i]
		}
	}
	return value
}

func printAttachHint(out io.Writer, result daemon.AttachResult) {
	if result.Provider == "antigravity" {
		fmt.Fprintln(out, "관제 지시를 받으려면 Antigravity 대화에서 에이전트에게 wmux receive를 실행해 달라고 해 주세요.")
	} else if result.PairingCode != "" {
		fmt.Fprintf(out, "대화 연결: 그 pane의 CLI 안에서 !wmux join --code %s 를 실행해 주세요 (15분 안에 한 번)\n", result.PairingCode)
	}
}

func runSession(args []string, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("session candidates 또는 session invite를 지정해 주세요")
	}
	flags := flag.NewFlagSet("session "+args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	tower := flags.String("tower", "", "관제탑 ID")
	pane := flags.String("pane", "", "pane ID (%N)")
	alias := flags.String("alias", "", "세션 별칭")
	socket := flags.String("tmux-socket", "", "tmux 서버 socket (관제탑에 없을 때)")
	asJSON := flags.Bool("json", false, "JSON 결과")
	provider := flags.String("provider", "", "새 세션의 서비스 (codex, claude, antigravity)")
	root := flags.String("root", "", "새 세션의 프로젝트 루트 (절대 경로)")
	target := flags.String("target", "", "새 창을 열 tmux session, 또는 나눌 pane")
	split := flags.Bool("split", false, "target pane을 나눠서 실행")
	sessionID := flags.String("session", "", "세션 ID")
	role := flags.String("role", "", "세션 역할 태그 (session role)")
	clearRole := flags.Bool("clear", false, "세션 역할 태그 해제 (session role)")
	confirm := flags.Bool("confirm", false, "실행 중인 CLI 종료에 동의 (restart)")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if *tower == "" {
		return fmt.Errorf("--tower를 지정해 주세요")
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
	switch args[0] {
	case "candidates":
		var list []daemon.Candidate
		if err := callDaemon(client, "session.candidates", map[string]any{"controller_id": *tower, "tmux_socket": *socket}, &list); err != nil {
			return err
		}
		if *asJSON {
			return writeJSON(out, list)
		}
		for _, c := range list {
			state := string(c.Provider)
			if state == "" {
				state = "-"
			}
			if c.JoinedSessionID != "" {
				state += " (참여 중)"
			}
			fmt.Fprintf(out, "%-5s %-24s %-12s %s\n", c.ID, state, c.Command, c.CWD)
		}
		return nil
	case "launch":
		placement := "window"
		if *split {
			placement = "split"
		}
		var result daemon.AttachResult
		if err := callDaemonFor(client, time.Minute, "session.launch", map[string]any{"controller_id": *tower, "provider": *provider, "project_root": *root,
			"alias": *alias, "target": *target, "placement": placement, "tmux_socket": *socket}, &result); err != nil {
			return err
		}
		fmt.Fprintf(out, "새 세션을 실행했습니다: 세션 %s\n", result.SessionID)
		printAttachHint(out, result)
		return nil
	case "resume", "restart":
		placement := "window"
		if *split {
			placement = "split"
		}
		var result daemon.AttachResult
		if err := callDaemonFor(client, time.Minute, "session."+args[0], map[string]any{"controller_id": *tower, "session_id": *sessionID,
			"project_root": *root, "target": *target, "placement": placement, "confirm": *confirm, "tmux_socket": *socket}, &result); err != nil {
			return err
		}
		fmt.Fprintf(out, "원래 대화를 다시 열었습니다: 세션 %s (가입 세대 %d). 이전 세대의 미전달 지시는 보류됩니다.\n", result.SessionID, result.Epoch)
		printAttachHint(out, result)
		return nil
	case "exclude":
		// The request names the membership epoch shown now, so a stale view is refused.
		var towers []controller.TowerSummary
		if err := callDaemon(client, "tower.list", struct{}{}, &towers); err != nil {
			return err
		}
		ref := controller.SessionRef{SessionID: *sessionID}
		for _, t := range towers {
			for _, s := range t.Sessions {
				if t.ID == *tower && s.SessionID == *sessionID {
					ref.Epoch = s.Epoch
				}
			}
		}
		if ref.Epoch == 0 {
			return fmt.Errorf("관제탑 %s에 참여 중인 세션 %s가 없습니다", *tower, *sessionID)
		}
		var result map[string]any
		if err := callDaemon(client, "session.exclude", map[string]any{"controller_id": *tower, "session": ref, "reason": "user excluded"},
			&result); err != nil {
			return err
		}
		fmt.Fprintln(out, "관제에서 제외했습니다. CLI와 진행 중인 작업은 그대로입니다.")
		return nil
	case "remove":
		if *sessionID == "" {
			return fmt.Errorf("--session ID를 지정해 주세요")
		}
		var result map[string]any
		if err := callDaemon(client, "session.remove", map[string]any{"controller_id": *tower, "session_id": *sessionID}, &result); err != nil {
			return err
		}
		fmt.Fprintln(out, "제외된 세션을 목록에서 삭제했습니다. 원래 CLI와 대화는 그대로입니다.")
		return nil
	case "rename":
		if *sessionID == "" {
			return fmt.Errorf("--session ID를 지정해 주세요")
		}
		if strings.TrimSpace(*alias) == "" {
			return fmt.Errorf("--alias 새 별칭을 지정해 주세요")
		}
		var result struct {
			OldAlias string `json:"old_alias"`
			Alias    string `json:"alias"`
		}
		if err := callDaemon(client, "session.rename", map[string]any{
			"controller_id": *tower, "session_id": *sessionID, "alias": *alias,
		}, &result); err != nil {
			return err
		}
		fmt.Fprintf(out, "세션 이름을 바꿨습니다: %s → %s\n", result.OldAlias, result.Alias)
		return nil
	case "role":
		if *sessionID == "" {
			return fmt.Errorf("--session ID를 지정해 주세요")
		}
		roleVal := strings.TrimSpace(*role)
		if flags.NArg() > 0 {
			if roleVal != "" {
				return fmt.Errorf("--role과 위치 인자를 함께 지정할 수 없습니다")
			}
			roleVal = strings.TrimSpace(strings.Join(flags.Args(), " "))
		}
		if *clearRole {
			if roleVal != "" {
				return fmt.Errorf("--clear와 역할 값을 함께 지정할 수 없습니다")
			}
		} else if roleVal == "" {
			return fmt.Errorf("역할 태그를 지정하거나 --clear로 해제하세요 (예: wmux session role --tower ID --session S backend)")
		}
		var result struct {
			Alias string `json:"alias"`
			Role  string `json:"role"`
		}
		if err := callDaemon(client, "session.role", map[string]any{
			"controller_id": *tower, "session_id": *sessionID, "role": roleVal,
		}, &result); err != nil {
			return err
		}
		if result.Role == "" {
			fmt.Fprintf(out, "%s 세션의 역할을 해제했습니다.\n", result.Alias)
		} else {
			fmt.Fprintf(out, "%s 세션의 역할을 [%s](으)로 설정했습니다.\n", result.Alias, result.Role)
		}
		return nil
	case "invite":
		var result daemon.AttachResult
		if err := callDaemonFor(client, 15*time.Second, "session.invite", map[string]any{"controller_id": *tower, "pane_id": *pane, "alias": *alias,
			"tmux_socket": *socket}, &result); err != nil {
			return err
		}
		fmt.Fprintf(out, "초대했습니다: 세션 %s (가입 세대 %d)\n", result.SessionID, result.Epoch)
		printAttachHint(out, result)
		return nil
	}
	return fmt.Errorf("알 수 없는 session 명령: %s", args[0])
}

// versionNote warns when the daemon runs another wmux version (after an update, before its restart).
func versionNote(daemonVersion string) string {
	if daemonVersion == "" || daemonVersion == version {
		return ""
	}
	return "wmux: 데몬은 " + daemonVersion + ", 이 명령은 " + version + "입니다. 업데이트 뒤라면 brew services restart wmux로 데몬을 다시 시작해 주세요"
}

// extendPath adds the folders agent CLIs usually live in, when they exist and are missing, so a daemon started by
// launchd (a short PATH) still finds tmux and the CLIs. WMUX_EXTRA_PATH adds more (colon separated).
func extendPath() {
	home, _ := os.UserHomeDir()
	candidates := []string{"/opt/homebrew/bin", "/usr/local/bin", filepath.Join(home, ".local", "bin"), filepath.Join(home, "bin")}
	if extra := os.Getenv("WMUX_EXTRA_PATH"); extra != "" {
		candidates = append(candidates, filepath.SplitList(extra)...)
	}
	path := filepath.SplitList(os.Getenv("PATH"))
	for _, dir := range candidates {
		if dir == "" || slices.Contains(path, dir) {
			continue
		}
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			path = append(path, dir)
		}
	}
	os.Setenv("PATH", strings.Join(path, string(os.PathListSeparator)))
}
