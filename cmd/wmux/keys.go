package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/tmux"
)

// The key rules of DESIGN 11.1 and 11.3: the default is prefix+v; a key in use is shown with what
// uses it and taken only with confirmation; a key written in the user's tmux config is never replaced at run time
// (the line to change is shown instead); after every change the table is read again; the user's config files are
// never edited.
const keyMarker = "wmux-popup"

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

// binding returns the prefix-table line of the key, read from the whole table (tmux 3.7.x's single-key listing is
// unreliable).
func (k keyTool) binding() (string, error) {
	out, err := k.tmux("list-keys", "-T", "prefix")
	if err != nil {
		return "", fmt.Errorf("tmux 키 목록을 읽지 못했습니다: %v %s", err, strings.TrimSpace(out))
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		for i := 0; i+2 < len(f); i++ {
			if f[i] == "-T" && f[i+1] == "prefix" && f[i+2] == k.key {
				return line, nil
			}
		}
	}
	return "", nil
}

func (k keyTool) others() (string, error) {
	out, err := k.tmux("list-keys")
	if err != nil {
		return "", err
	}
	var keep []string
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) > 3 && f[1] == "-T" && f[2] == "prefix" && f[3] == k.key {
			continue
		}
		keep = append(keep, line)
	}
	return strings.Join(keep, "\n"), nil
}

// configLine finds a prefix-table binding of the key in the user's tmux config files (read only).
func configLine(key string) (string, string) {
	home, _ := os.UserHomeDir()
	files := []string{filepath.Join(home, ".tmux.conf"), filepath.Join(home, ".tmux.conf.local"), filepath.Join(home, ".config/tmux/tmux.conf")}
	if list, ok := os.LookupEnv("WMUX_TMUX_CONFIG_FILES"); ok {
		files = filepath.SplitList(list) // a server started with its own config (tests use -f /dev/null)
	}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			if bindsPrefixKey(line, key) {
				return path, strings.TrimSpace(line)
			}
		}
	}
	return "", ""
}

// bindsPrefixKey reads a `bind`/`bind-key` line: flags first (-T TABLE and -N NOTE take a value, -n means the root
// table), then the key. Only the prefix table counts.
func bindsPrefixKey(line, key string) bool {
	f := strings.Fields(line)
	if len(f) < 2 || (f[0] != "bind" && f[0] != "bind-key") {
		return false
	}
	table := "prefix"
	i := 1
	for i < len(f) && strings.HasPrefix(f[i], "-") && f[i] != "-" {
		flag := f[i]
		i++
		switch {
		case strings.ContainsRune(flag, 'T') && i < len(f):
			table = f[i]
			i++
		case strings.ContainsRune(flag, 'N') && i < len(f):
			if quote := f[i][0]; quote == '"' || quote == '\'' {
				for i < len(f) && !(len(f[i]) > 1 && f[i][len(f[i])-1] == quote) && !(f[i] == string(quote)) {
					i++
				}
			}
			i++
		case strings.ContainsRune(flag, 'n'):
			table = "root"
		}
	}
	return i < len(f) && f[i] == key && table == "prefix"
}

// run is the command the binding runs: this binary's popup, with the state folder when one is set.
func (k keyTool) run() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	env := ""
	if h := os.Getenv(store.HomeEnv); h != "" {
		env = store.HomeEnv + "=" + shellJoin(h) + " "
	}
	return env + shellJoin(self) + " popup --socket '#{socket_path}' --client '#{client_name}' --caller-pid '#{client_pid}' --pane '#{pane_id}'", nil
}

// runs reports whether a listed binding runs exactly this command (list-keys prints it quoted as tmuxQuote does).
func runs(binding, run string) bool {
	return strings.Contains(binding, "run-shell "+tmuxQuote(run))
}

func (k keyTool) conf() (string, error) {
	run, err := k.run()
	if err != nil {
		return "", err
	}
	route := filepath.Join(k.home, "routes", "route-#{client_pid}.conf")
	return "# " + keyMarker + ": written by wmux keys install\nbind-key -T prefix " + k.key + " {\n run-shell " + tmuxQuote(run) +
		"\n source-file -q -F " + tmuxQuote(route) + "\n}\n", nil
}

func tmuxQuote(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

func ours(line string) bool { return tmux.IsPopupBinding(line) }

func runKeys(args []string, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("keys status, keys install 또는 keys remove를 지정해 주세요")
	}
	flags := flag.NewFlagSet("keys "+args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	key := flags.String("key", tmux.DefaultPopupKey, "prefix 뒤에 누를 키")
	socket := flags.String("socket", "", "tmux 서버 socket (기본: 지금 tmux)")
	yes := flags.Bool("yes", false, "이미 쓰이는 키를 바꾸는 데 동의")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	home, err := store.DefaultHome()
	if err != nil {
		return err
	}
	k := keyTool{socket: *socket, home: home, key: *key}
	current, err := k.binding()
	if err != nil {
		return err
	}
	confPath := filepath.Join(home, "tmux-keys.conf")
	switch args[0] {
	case "status":
		switch {
		case current == "":
			fmt.Fprintf(out, "prefix+%s: 비어 있음\n", *key)
		case ours(current):
			fmt.Fprintf(out, "prefix+%s: wmux 목록 레이어\n", *key)
		default:
			fmt.Fprintf(out, "prefix+%s: 다른 명령이 씀\n  %s\n", *key, strings.TrimSpace(current))
		}
		return nil
	case "install":
		run, err := k.run()
		if err != nil {
			return err
		}
		// A wmux binding that runs another binary (a dev build left over after a Homebrew install) is ours to
		// refresh; one that already runs this binary is left as it is.
		stale := ours(current) && !runs(current, run)
		if ours(current) && !stale {
			fmt.Fprintf(out, "prefix+%s는 이미 wmux 목록 레이어입니다.\n", *key)
			return nil
		}
		if file, line := configLine(*key); file != "" {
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
		if out, err := k.tmux("source-file", confPath); err != nil {
			return fmt.Errorf("키를 등록하지 못했습니다: %v %s", err, strings.TrimSpace(out))
		}
		after, _ := k.binding()
		othersAfter, _ := k.others()
		if !ours(after) {
			return fmt.Errorf("등록 뒤 다시 읽은 prefix+%s가 wmux가 아닙니다(다른 설정이 바꿨을 수 있음). 더 손대지 않습니다:\n  %s", *key, strings.TrimSpace(after))
		}
		if othersAfter != before {
			fmt.Fprintln(out, "주의: 등록하는 동안 다른 키 바인딩도 바뀌었습니다. wmux는 그 변경에 손대지 않았습니다.")
		}
		if stale {
			fmt.Fprintf(out, "prefix+%s의 wmux 바인딩이 다른 실행 파일을 가리켜 지금 실행 파일로 바꿨습니다.\n  이전: %s\n", *key, strings.TrimSpace(current))
		}
		fmt.Fprintf(out, "prefix+%s에 wmux 목록 레이어를 등록했습니다(이 tmux 서버가 실행되는 동안).\n항상 쓰려면 tmux 설정에 다음 한 줄을 직접 넣으세요:\n  source-file %s\n", *key, confPath)
		return nil
	case "remove":
		if current == "" {
			fmt.Fprintf(out, "prefix+%s는 이미 비어 있습니다.\n", *key)
			return nil
		}
		if !ours(current) {
			return fmt.Errorf("prefix+%s는 wmux가 등록한 키가 아니라서 지우지 않습니다:\n  %s", *key, strings.TrimSpace(current))
		}
		if out, err := k.tmux("unbind-key", "-T", "prefix", *key); err != nil {
			return fmt.Errorf("키를 지우지 못했습니다: %v %s", err, strings.TrimSpace(out))
		}
		if after, _ := k.binding(); after != "" {
			return fmt.Errorf("지운 뒤 다시 읽은 prefix+%s에 바인딩이 있습니다(다른 설정이 다시 넣었을 수 있음):\n  %s", *key, strings.TrimSpace(after))
		}
		fmt.Fprintf(out, "prefix+%s의 wmux 바인딩을 지웠습니다.\n", *key)
		return nil
	}
	return fmt.Errorf("알 수 없는 keys 명령: %s", args[0])
}
