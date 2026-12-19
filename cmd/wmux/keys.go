package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/tmux"
)

// The key rules of DESIGN 11.1 and 11.3: the default is prefix+v; a key in use is shown with what
// uses it and taken only with confirmation; a key written in the user's tmux config is never replaced at run time
// (the line to change is shown instead); after every change the table is read again; the user's config files are
// never edited unless the user explicitly opts in with `--persist`.
type keyTool struct {
	socket string
	home   string
	key    string
}

func (k keyTool) tmux(args ...string) (string, error) {
	if k.socket != "" {
		args = append([]string{"-S", k.socket}, args...)
	}
	out, err := exec.Command("tmux", args...).CombinedOutput()
	return string(out), err
}

func (k keyTool) binding() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return tmux.KeyBinding(ctx, k.socket, k.key)
}

func (k keyTool) others() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return tmux.OtherBindings(ctx, k.socket, k.key)
}

func (k keyTool) run() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	return tmux.PopupRunCommand(self, os.Getenv(store.HomeEnv)), nil
}

func (k keyTool) conf() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	return tmux.PopupConfContent(k.key, k.home, self, os.Getenv(store.HomeEnv))
}

func ours(line string) bool { return tmux.IsPopupBinding(line) }

func bindsPrefixKey(line, key string) bool { return tmux.BindsPrefixKey(line, key) }

func boolPtr(v bool) *bool { return &v }

func isNoTmuxServerErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no server running") ||
		strings.Contains(msg, "error connecting to") ||
		strings.Contains(msg, "no such file or directory")
}

func runKeys(args []string, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("keys status, keys install 또는 keys remove를 지정해 주세요")
	}
	sub := args[0]
	if sub != "status" && sub != "install" && sub != "remove" {
		return fmt.Errorf("알 수 없는 keys 명령: %s", sub)
	}
	flags := flag.NewFlagSet("keys "+sub, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	key := flags.String("key", tmux.DefaultPopupKey, "prefix 뒤에 누를 키")
	socket := flags.String("socket", "", "tmux 서버 socket (기본: 지금 tmux)")
	yes := flags.Bool("yes", false, "이미 쓰이는 키를 바꾸는 데 동의")
	persist := flags.Bool("persist", false, "~/.tmux.conf에 자동 로드 한 줄 추가/갱신 (선택)")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("사용법: wmux keys status|install|remove [--key v] [--socket S] [--yes] [--persist]")
	}
	if *persist && sub != "install" {
		return fmt.Errorf("--persist는 keys install에서만 사용할 수 있습니다")
	}
	home, err := store.DefaultHome()
	if err != nil {
		return err
	}
	keyExplicit := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "key" {
			keyExplicit = true
		}
	})
	ks, _, _ := store.LoadKeySettings(home)
	if !keyExplicit && (sub == "status" || sub == "remove") {
		if saved := strings.TrimSpace(ks.Key); saved != "" && tmux.ValidatePopupKey(saved) == nil {
			*key = saved
		}
	}
	if err := tmux.ValidatePopupKey(*key); err != nil {
		return err
	}
	k := keyTool{socket: *socket, home: home, key: *key}
	confPath := tmux.PopupConfPath(home)

	switch sub {
	case "status":
		current, err := k.binding()
		if err != nil {
			return err
		}
		switch {
		case current == "":
			fmt.Fprintf(out, "prefix+%s: 비어 있음\n", *key)
		case ours(current):
			fmt.Fprintf(out, "prefix+%s: wmux 목록 레이어\n", *key)
		default:
			fmt.Fprintf(out, "prefix+%s: 다른 명령이 씀\n  %s\n", *key, strings.TrimSpace(current))
		}
		if ks.AutoBindEnabled() {
			fmt.Fprintf(out, "자동 복구: 켬 (재부팅 시 데몬이 빈 prefix+%s에 자동 등록)\n", ks.EffectiveKey(tmux.DefaultPopupKey))
		} else {
			fmt.Fprintln(out, "자동 복구: 끔 (keys remove로 해제됨 · 다시 켜려면 keys install)")
		}
		return nil

	case "install":
		current, err := k.binding()
		if err != nil {
			return err
		}
		runCmd, err := k.run()
		if err != nil {
			return err
		}
		// A wmux binding that runs another binary (a dev build left over after a Homebrew install) is ours to
		// refresh; one that already runs this binary is left as it is.
		stale := ours(current) && !tmux.PopupBindingRuns(current, runCmd)
		if ours(current) && !stale {
			if *persist {
				if file, line := tmux.FindConfigBinding(*key); file != "" {
					return fmt.Errorf("prefix+%s는 %s에 적혀 있어 영구 등록하지 않습니다.\n  지금 줄: %s\n  wmux를 쓰려면 이 줄을 직접 바꾸거나 다른 키를 --key로 고르세요", *key, file, line)
				}
			}
			if _, err := store.SaveKeySettings(home, store.KeySettings{Key: *key, AutoBind: boolPtr(true)}); err != nil {
				return fmt.Errorf("키 설정 저장 실패: %w", err)
			}
			if *persist {
				conf, err := k.conf()
				if err != nil {
					return err
				}
				if err := store.WritePrivateFile(confPath, []byte(conf)); err != nil {
					return err
				}
				target, changed, err := tmux.PersistConfigLine(confPath)
				if err != nil {
					return err
				}
				if changed {
					fmt.Fprintf(out, "prefix+%s는 이미 wmux 목록 레이어입니다. %s에 자동 로드 줄을 추가했습니다.\n", *key, target)
				} else {
					fmt.Fprintf(out, "prefix+%s는 이미 wmux 목록 레이어이며 %s에도 이미 등록되어 있습니다.\n", *key, target)
				}
				return nil
			}
			fmt.Fprintf(out, "prefix+%s는 이미 wmux 목록 레이어입니다.\n", *key)
			return nil
		}
		if file, line := tmux.FindConfigBinding(*key); file != "" {
			return fmt.Errorf("prefix+%s는 %s에 적혀 있어 실행 중에 바꾸지 않습니다 (설정을 다시 읽으면 돌아옵니다).\n  지금 줄: %s\n  wmux를 쓰려면 이 줄을 직접 바꾸거나 다른 키를 --key로 고르세요", *key, file, line)
		}
		if current != "" && !stale && !*yes {
			return fmt.Errorf("prefix+%s는 지금 다른 명령이 씁니다:\n  %s\n바꾸려면 --yes를 붙이세요", *key, strings.TrimSpace(current))
		}
		conf, err := k.conf()
		if err != nil {
			return err
		}
		if err := store.WritePrivateFile(confPath, []byte(conf)); err != nil {
			return err
		}
		before, err := k.others()
		if err != nil {
			return err
		}
		if outStr, err := k.tmux("source-file", confPath); err != nil {
			return fmt.Errorf("키를 등록하지 못했습니다: %v %s", err, strings.TrimSpace(outStr))
		}
		after, _ := k.binding()
		othersAfter, _ := k.others()
		if !ours(after) {
			return fmt.Errorf("등록 뒤 다시 읽은 prefix+%s가 wmux가 아닙니다(다른 설정이 바꿨을 수 있음). 더 손대지 않습니다:\n  %s", *key, strings.TrimSpace(after))
		}
		if _, err := store.SaveKeySettings(home, store.KeySettings{Key: *key, AutoBind: boolPtr(true)}); err != nil {
			return fmt.Errorf("키는 등록했지만 자동 복구 설정을 저장하지 못했습니다: %w", err)
		}
		if othersAfter != before {
			fmt.Fprintln(out, "주의: 등록하는 동안 다른 키 바인딩도 바뀌었습니다. wmux는 그 변경에 손대지 않았습니다.")
		}
		if stale {
			fmt.Fprintf(out, "prefix+%s의 wmux 바인딩이 다른 실행 파일을 가리켜 지금 실행 파일로 바꿨습니다.\n  이전: %s\n", *key, strings.TrimSpace(current))
		}
		if *persist {
			target, changed, err := tmux.PersistConfigLine(confPath)
			if err != nil {
				return err
			}
			if changed {
				fmt.Fprintf(out, "prefix+%s에 wmux 목록 레이어를 등록하고 %s에 자동 로드 줄을 저장했습니다.\n", *key, target)
			} else {
				fmt.Fprintf(out, "prefix+%s에 wmux 목록 레이어를 등록했습니다(%s에는 이미 등록됨).\n", *key, target)
			}
			return nil
		}
		fmt.Fprintf(out, "prefix+%s에 wmux 목록 레이어를 등록했습니다(데몬이 실행 중이면 재부팅 후에도 빈 키에 자동 복구됩니다).\n"+
			"tmux 시작 시 즉시 로드하려면 --persist 옵션을 쓰거나 tmux 설정에 다음 한 줄을 직접 넣으세요:\n  %s\n", *key, tmux.SourceLine(confPath))
		return nil

	case "remove":
		current, bindErr := k.binding()
		noServer := isNoTmuxServerErr(bindErr)
		if bindErr != nil && !noServer {
			return bindErr
		}
		if !noServer && current != "" {
			if !ours(current) {
				return fmt.Errorf("prefix+%s는 wmux가 등록한 키가 아니라서 지우지 않습니다:\n  %s", *key, strings.TrimSpace(current))
			}
			if outStr, err := k.tmux("unbind-key", "-T", "prefix", *key); err != nil {
				return fmt.Errorf("키를 지우지 못했습니다: %v %s", err, strings.TrimSpace(outStr))
			}
			if after, _ := k.binding(); after != "" {
				return fmt.Errorf("지운 뒤 다시 읽은 prefix+%s에 바인딩이 있습니다(다른 설정이 다시 넣었을 수 있음):\n  %s", *key, strings.TrimSpace(after))
			}
		}
		if _, err := store.SaveKeySettings(home, store.KeySettings{Key: *key, AutoBind: boolPtr(false)}); err != nil {
			return fmt.Errorf("자동 복구 해제 설정을 저장하지 못했습니다: %w", err)
		}
		cleaned, cleanErrs := tmux.RemovePersistedConfigLines()
		for _, ce := range cleanErrs {
			fmt.Fprintf(out, "주의: %v\n", ce)
		}
		switch {
		case noServer && len(cleaned) > 0:
			fmt.Fprintf(out, "실행 중인 tmux 서버가 없어 라이브 키 해제는 건너뛰었고, %s의 자동 로드 줄을 지웠습니다(자동 복구 끔).\n", strings.Join(cleaned, ", "))
		case noServer:
			fmt.Fprintf(out, "실행 중인 tmux 서버가 없어 라이브 키 해제는 건너뛰었습니다(자동 복구 끔).\n")
		case current == "" && len(cleaned) > 0:
			fmt.Fprintf(out, "prefix+%s는 이미 비어 있으며 %s의 자동 로드 줄을 지웠습니다(자동 복구 끔).\n", *key, strings.Join(cleaned, ", "))
		case current == "":
			fmt.Fprintf(out, "prefix+%s는 이미 비어 있습니다(자동 복구 끔).\n", *key)
		case len(cleaned) > 0:
			fmt.Fprintf(out, "prefix+%s의 wmux 바인딩과 %s의 자동 로드 줄을 지웠습니다(자동 복구 끔).\n", *key, strings.Join(cleaned, ", "))
		default:
			fmt.Fprintf(out, "prefix+%s의 wmux 바인딩을 지웠습니다(자동 복구 끔).\n", *key)
		}
		if len(cleanErrs) > 0 {
			return cleanErrs[0]
		}
		return nil
	}
	return fmt.Errorf("알 수 없는 keys 명령: %s", sub)
}
