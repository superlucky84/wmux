package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/i18n"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/templates"
)

const templateHelp = `  template list|show|save|delete|run
                       워크플로우·세션 세트 프리셋(템플릿) 관리 및 제안 생성 (실행 전 사용자 확인)`

type multiVarFlag map[string]string

func (m *multiVarFlag) String() string { return "" }

func (m *multiVarFlag) Set(val string) error {
	k, v, ok := strings.Cut(val, "=")
	k = strings.TrimSpace(k)
	if !ok || k == "" {
		return fmt.Errorf("--var는 key=value 형식이어야 합니다: %q", val)
	}
	if *m == nil {
		*m = map[string]string{}
	}
	(*m)[k] = v
	return nil
}

// parseNameAndFlags supports both `<name> --flags...` and `--flags... <name>` CLI orderings.
func parseNameAndFlags(flags *flag.FlagSet, args []string) (string, error) {
	if len(args) >= 1 && !strings.HasPrefix(args[0], "-") {
		name := args[0]
		if err := flags.Parse(args[1:]); err != nil {
			return "", err
		}
		if flags.NArg() != 0 {
			return "", fmt.Errorf("예상하지 못한 위치 인자: %s", strings.Join(flags.Args(), " "))
		}
		return name, nil
	}
	if err := flags.Parse(args); err != nil {
		return "", err
	}
	if flags.NArg() != 1 {
		return "", fmt.Errorf("프리셋 이름을 하나 지정해 주세요")
	}
	return flags.Arg(0), nil
}

func absProjectDir(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	return filepath.Abs(raw)
}

func runTemplate(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(i18n.T(
			"사용법: wmux template list|show|save|delete|run ...",
			"usage: wmux template list|show|save|delete|run ...",
		))
	}
	home, err := store.DefaultHome()
	if err != nil {
		return err
	}
	cwd, _ := os.Getwd()

	switch args[0] {
	case "list":
		flags := flag.NewFlagSet("template list", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		dir := flags.String("dir", cwd, "프로젝트 프리셋을 함께 찾을 디렉터리")
		asJSON := flags.Bool("json", false, "JSON 출력")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return fmt.Errorf("사용법: wmux template list [--dir DIR] [--json]")
		}
		absDir, err := absProjectDir(*dir)
		if err != nil {
			return err
		}
		list, err := templates.List(home, absDir)
		if err != nil {
			return err
		}
		if *asJSON {
			return writeJSON(out, list)
		}
		if len(list) == 0 {
			fmt.Fprintln(out, i18n.T("사용 가능한 프리셋이 없습니다.", "No templates found."))
			return nil
		}
		for _, t := range list {
			var tags []string
			tags = append(tags, t.Source)
			if len(t.Sessions) > 0 {
				tags = append(tags, fmt.Sprintf("세션 %d", len(t.Sessions)))
			}
			if len(t.Actions) > 0 {
				tags = append(tags, fmt.Sprintf("작업 %d", len(t.Actions)))
			}
			if len(t.Vars) > 0 {
				var vn []string
				for _, v := range t.Vars {
					vn = append(vn, v.Name)
				}
				tags = append(tags, "변수:"+strings.Join(vn, ","))
			}
			desc := t.Description
			if desc != "" {
				desc = "  " + desc
			}
			fmt.Fprintf(out, "%-20s [%s]%s\n", t.Name, strings.Join(tags, " · "), desc)
		}
		return nil

	case "show":
		flags := flag.NewFlagSet("template show", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		dir := flags.String("dir", cwd, "프로젝트 디렉터리")
		_ = flags.Bool("json", false, "JSON 출력")
		name, err := parseNameAndFlags(flags, args[1:])
		if err != nil {
			return fmt.Errorf("사용법: wmux template show <이름> [--dir DIR] [--json]")
		}
		absDir, err := absProjectDir(*dir)
		if err != nil {
			return err
		}
		t, err := templates.Get(home, absDir, name)
		if err != nil {
			return err
		}
		return writeJSON(out, t)

	case "save":
		flags := flag.NewFlagSet("template save", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		filePath := flags.String("file", "", "저장할 JSON 프리셋 파일 경로")
		fromStdin := flags.Bool("stdin", false, "표준 입력에서 JSON 프리셋 읽기")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 || (*filePath == "" && !*fromStdin) || (*filePath != "" && *fromStdin) {
			return fmt.Errorf("사용법: wmux template save --file <파일.json> 또는 --stdin")
		}
		var raw []byte
		if *fromStdin {
			if in == nil {
				in = os.Stdin
			}
			const limit = 1 << 20
			data, err := io.ReadAll(io.LimitReader(in, limit+1))
			if err != nil {
				return err
			}
			if len(data) > limit {
				return fmt.Errorf("프리셋 JSON 크기가 1 MiB를 넘습니다")
			}
			raw = data
		} else {
			data, err := readSmallRegularFile(*filePath)
			if err != nil {
				return err
			}
			raw = data
		}
		tmpl, err := templates.ParseJSON(raw)
		if err != nil {
			return err
		}
		savedPath, err := templates.Save(home, tmpl)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "프리셋 %q를 저장했습니다: %s\n", tmpl.Name, savedPath)
		return nil

	case "delete":
		flags := flag.NewFlagSet("template delete", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		name, err := parseNameAndFlags(flags, args[1:])
		if err != nil {
			return fmt.Errorf("사용법: wmux template delete <이름>")
		}
		removedPath, err := templates.Delete(home, name)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "프리셋 %q를 삭제했습니다: %s\n", name, removedPath)
		return nil

	case "run":
		flags := flag.NewFlagSet("template run", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		tower := flags.String("tower", "", "관제탑 ID")
		dir := flags.String("dir", cwd, "프로젝트 디렉터리")
		socket := flags.String("tmux-socket", "", "세션 실행 시 사용할 tmux 소켓")
		yes := flags.Bool("yes", false, "세션 세트 프리셋의 새 세션 실행에 동의")
		asJSON := flags.Bool("json", false, "JSON 출력")
		vars := multiVarFlag{}
		flags.Var(&vars, "var", "프리셋 변수 (key=value, 여러 번 지정 가능)")
		name, parseErr := parseNameAndFlags(flags, args[1:])
		if parseErr != nil || strings.TrimSpace(*tower) == "" {
			return fmt.Errorf("사용법: wmux template run <이름> --tower ID [--var key=val]... [--dir DIR] [--yes] [--json]")
		}
		absDir, err := absProjectDir(*dir)
		if err != nil {
			return err
		}
		tmpl, err := templates.Get(home, absDir, name)
		if err != nil {
			return err
		}
		client, err := connect(home)
		if err != nil {
			return err
		}
		defer client.Close()

		resultPayload := map[string]any{"template": tmpl.Name}
		if len(tmpl.Sessions) > 0 {
			var launchRes struct {
				ToLaunch []templates.SessionSpec `json:"to_launch,omitempty"`
				Launched []struct {
					Alias       string `json:"alias"`
					Provider    string `json:"provider"`
					Role        string `json:"role,omitempty"`
					SessionID   string `json:"session_id"`
					Epoch       int    `json:"epoch"`
					PairingCode string `json:"pairing_code,omitempty"`
				} `json:"launched,omitempty"`
				Skipped []string `json:"skipped,omitempty"`
				Failed  []string `json:"failed,omitempty"`
			}
			timeout := 15 * time.Second
			if *yes {
				timeout = time.Duration(len(tmpl.Sessions)+1) * 35 * time.Second
			}
			if err := callDaemonFor(client, timeout, "template.launch_sessions", map[string]any{
				"controller_id": *tower,
				"name":          name,
				"project_dir":   absDir,
				"default_root":  absDir,
				"tmux_socket":   *socket,
				"vars":          map[string]string(vars),
				"dry_run":       !*yes,
			}, &launchRes); err != nil {
				return err
			}
			resultPayload["sessions"] = launchRes
			if !*yes && len(launchRes.ToLaunch) > 0 {
				if *asJSON {
					resultPayload["needs_confirmation"] = true
					return writeJSON(out, resultPayload)
				}
				fmt.Fprintf(out, "프리셋 %q 세션 실행 미리보기 (실행하려면 --yes를 붙이세요):\n", tmpl.Name)
				for _, s := range launchRes.ToLaunch {
					role := ""
					if s.Role != "" {
						role = " [" + s.Role + "]"
					}
					fmt.Fprintf(out, "  + %s (%s%s) · %s · %s\n", s.Alias, s.Provider, role, s.Placement, s.ProjectRoot)
				}
				if len(launchRes.Skipped) > 0 {
					fmt.Fprintf(out, "  (이미 활성 상태라 건너뜀: %s)\n", strings.Join(launchRes.Skipped, ", "))
				}
				return nil
			}
			if !*asJSON {
				for _, l := range launchRes.Launched {
					role := ""
					if l.Role != "" {
						role = " [" + l.Role + "]"
					}
					fmt.Fprintf(out, "세션 실행: %s (%s%s · %s)\n", l.Alias, l.Provider, role, l.SessionID)
					if l.PairingCode != "" {
						fmt.Fprintf(out, "  Codex 연결 명령: !wmux join --code %s\n", l.PairingCode)
					}
				}
				if len(launchRes.Skipped) > 0 {
					fmt.Fprintf(out, "이미 참여 중이라 건너뛴 세션: %s\n", strings.Join(launchRes.Skipped, ", "))
				}
				if len(launchRes.Failed) > 0 {
					fmt.Fprintf(out, "실행 실패: %s\n", strings.Join(launchRes.Failed, "; "))
				}
			}
			if len(launchRes.Failed) > 0 {
				failErr := fmt.Errorf("일부 세션 실행에 실패했습니다: %s", strings.Join(launchRes.Failed, "; "))
				if *asJSON {
					_ = writeJSON(out, resultPayload)
					return reportedError{err: failErr}
				}
				return failErr
			}
		}

		if len(tmpl.Actions) > 0 {
			var prop controller.Proposal
			if err := callDaemon(client, "template.propose", map[string]any{
				"controller_id": *tower,
				"name":          name,
				"project_dir":   absDir,
				"vars":          map[string]string(vars),
			}, &prop); err != nil {
				return err
			}
			resultPayload["proposal"] = prop
			if *asJSON {
				return writeJSON(out, resultPayload)
			}
			fmt.Fprintf(out, "프리셋 %q 제안 %s을(를) 만들었습니다 (아직 실행되지 않음):\n", tmpl.Name, prop.ID)
			for i, a := range prop.Actions {
				fmt.Fprintf(out, "  %d. %s에 보내기 (%s): %s\n", i+1, a.TargetAlias, a.Condition, a.Body)
				for _, h := range a.Handoffs {
					fmt.Fprintf(out, "     ↳ 인계 → %s: %s\n", h.Target, h.Body)
				}
			}
			fmt.Fprintf(out, "승인하려면: wmux proposal confirm --tower %s %s\n", *tower, prop.ID)
			return nil
		}

		if *asJSON {
			return writeJSON(out, resultPayload)
		}
		return nil

	default:
		return fmt.Errorf("알 수 없는 template 명령: %s", args[0])
	}
}
