package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/antigravity"
	"github.com/superlucky84/wmux/internal/providers/claude"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/tui"
)

// statusLineHost is a CLI that gives the limits of a session to its status line command.
type statusLineHost struct {
	name      string // of the CLI
	tool      string // its executable
	check     string // line of `wmux setup`
	command   string // wmux command, and the last part of the setup options
	root      func() string
	usageFile func(home string) string
	parse     func(input []byte) (providers.ReportedSession, error)
	// silent registers the command without output and keeps the CLI's own status line, which shows the limits already.
	silent bool
}

var (
	claudeStatusLine = statusLineHost{name: "Claude Code", tool: "claude", check: "claude limits", command: claude.StatusLineCommand, root: claudeHome,
		usageFile: claude.UsageFile,
		parse: func(input []byte) (providers.ReportedSession, error) {
			return claude.ParseStatusLine(input, claudeHome())
		}}
	agyStatusLine = statusLineHost{name: "Antigravity", tool: "agy", check: "agy limits", command: antigravity.StatusLineCommand, root: antigravity.AppDataDir,
		usageFile: antigravity.UsageFile, parse: antigravity.ParseStatusLine, silent: true}
)

// runStatusLine is the command a status line runs: it keeps the limits of the input for the tower and prints them. It
// must not disturb the session, so a problem goes to stderr and the exit stays 0. --quiet prints nothing, for a user's
// own status line script that passes its input on.
func runStatusLine(host statusLineHost, args []string, in io.Reader, out io.Writer) error {
	quiet := len(args) == 1 && args[0] == "--quiet"
	if len(args) > 0 && !quiet {
		return fmt.Errorf("사용법: wmux %s [--quiet] (%s의 상태줄이 실행하는 명령)", host.command, host.name)
	}
	input, err := io.ReadAll(io.LimitReader(in, 1<<20))
	if err != nil {
		fmt.Fprintln(os.Stderr, "wmux:", err)
		return nil
	}
	reported, err := host.parse(input)
	if err == nil && len(reported.Windows) > 0 && reported.Conversation != "" {
		var home string
		if home, err = store.DefaultHome(); err == nil {
			err = keepReport(host.usageFile(home), reported, time.Now())
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "wmux:", err)
	}
	if quiet || host.silent || len(reported.Windows) == 0 {
		return nil
	}
	var parts []string
	for _, w := range reported.Windows {
		mark := ""
		if w.Remaining < 20 {
			mark = "⚠"
		}
		parts = append(parts, fmt.Sprintf("%s %s%d%%", map[string]string{providers.WindowFiveHours: "5h", providers.WindowWeekly: "주"}[w.Window], mark, int(math.Floor(w.Remaining))))
	}
	fmt.Fprintln(out, "남은 한도  "+strings.Join(parts, " · "))
	return nil
}

// keepReport merges a report into its file. The lock is for sessions that report at the same moment.
func keepReport(path string, reported providers.ReportedSession, now time.Time) error {
	if err := store.EnsurePrivateDir(filepath.Dir(path)); err != nil {
		return err
	}
	lock, err := os.OpenFile(path+".lock", os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	var last providers.UsageReport
	if _, err := store.ReadPrivateJSON(path, &last); err != nil {
		last = providers.UsageReport{} // a broken file is replaced by what is known now
	}
	next, changed := last.Merge(reported, now)
	if !changed {
		return nil
	}
	return store.WritePrivateJSON(path, next)
}

// registered is the command wmux puts into the settings. The path is the one on PATH when it is this binary, so an
// upgrade that moves the binary does not break it.
func (host statusLineHost) registered(home string) string {
	bin, err := os.Executable()
	if err != nil {
		bin = "wmux"
	}
	if onPath, err := exec.LookPath("wmux"); err == nil && filepath.IsAbs(onPath) {
		a, errA := os.Stat(bin)
		b, errB := os.Stat(onPath)
		if errA == nil && errB == nil && os.SameFile(a, b) {
			bin = onPath
		}
	}
	command := posixSingleQuote(bin) + " " + host.command
	if std, err := store.ResolveHome("", os.UserConfigDir); err != nil || filepath.Clean(std) != filepath.Clean(home) {
		command = store.HomeEnv + "=" + posixSingleQuote(home) + " " + command
	}
	return command
}

// status reports whether the CLI hands its limits to wmux, and what to do when it does not.
func (host statusLineHost) status() (SetupCheck, string) {
	line, err := providers.ReadStatusLine(host.root(), host.command)
	switch {
	case err != nil:
		return SetupCheck{host.check, "unknown", "settings.json을 읽지 못했습니다: " + err.Error()}, ""
	case line.Reports:
		return SetupCheck{host.check, "ok", "세션별 남은 한도를 받습니다 (끄기: wmux setup --remove-" + host.command + ")"}, ""
	case line.Present:
		return SetupCheck{host.check, "off", "이미 쓰고 계신 상태줄이 있어 등록하지 않습니다 (아래 안내)"},
			host.name + "의 세션별 남은 한도도 보려면 쓰고 계신 상태줄 스크립트에서 받은 입력을 wmux에도 넘겨 주세요. 예:\n" +
				"  input=$(cat)\n  printf '%s' \"$input\" | wmux " + host.command + " --quiet"
	}
	return SetupCheck{host.check, "off", host.name + "의 세션별 남은 한도를 보려면 wmux setup --apply-" + host.command}, ""
}

// A command name alone cannot establish ownership. Record only the object we
// installed, separately for each CLI config directory (including custom profiles).
func (host statusLineHost) registration(root, home string) string {
	key := sha256.Sum256([]byte(filepath.Clean(root)))
	return filepath.Join(home, fmt.Sprintf("%s-%x.json", host.command, key))
}

func (host statusLineHost) owns(root, home string, text []byte) (bool, error) {
	var installed map[string]any
	if ok, err := store.ReadPrivateJSON(host.registration(root, home), &installed); err != nil || !ok {
		return false, err
	}
	var current map[string]any
	if err := json.Unmarshal(text, &current); err != nil {
		return false, err
	}
	return reflect.DeepEqual(installed, current["statusLine"]), nil
}

func (host statusLineHost) apply(root, home, command string) (string, error) {
	if err := store.EnsurePrivateDir(home); err != nil {
		return "", err
	}
	lineToInstall := map[string]any{"type": "command", "command": command}
	if host.silent {
		lineToInstall["stack_with_default"] = true
	}
	changed := false
	path, err := editSettings(root, func(text []byte) ([]byte, error) {
		line, err := providers.ParseStatusLine(text, host.command)
		if err != nil {
			return nil, err
		}
		ours, err := host.owns(root, home, text)
		if err != nil {
			return nil, err
		}
		if line.Present && !ours {
			if line.Reports {
				return text, nil
			}
			return nil, errors.New("이미 다른 상태줄이 있어 바꾸지 않았습니다")
		}
		if line.Command == command {
			return text, nil
		}
		// Ours from another place, or an object without a command.
		if text, err = removeMember(text, "statusLine"); err != nil {
			return nil, err
		}
		changed = true
		return addMember(text, "statusLine", lineToInstall)
	})
	if err != nil || !changed {
		return "", err
	}
	if err := store.WritePrivateJSON(host.registration(root, home), lineToInstall); err != nil {
		return "", fmt.Errorf("%s에 상태줄을 등록했지만 등록 기록을 저장하지 못했습니다. 자동 삭제할 수 없습니다: %w", path, err)
	}
	return host.name + " 상태줄을 " + path + "에 등록했습니다. 세션이 다음 답을 받으면 값이 보입니다. 열려 있던 세션은 다시 열어야 할 수 있습니다.", nil
}

func (host statusLineHost) remove(root, home string) (string, error) {
	if home == "" || !filepath.IsAbs(home) {
		return "", errors.New("wmux 상태 폴더의 경로를 확인할 수 없습니다")
	}
	changed := false
	path, err := editSettings(root, func(text []byte) ([]byte, error) {
		line, err := providers.ParseStatusLine(text, host.command)
		if err != nil || !line.Present {
			return text, err
		}
		ours, err := host.owns(root, home, text)
		if err != nil {
			return nil, err
		}
		if !ours {
			if line.Reports {
				return nil, errors.New("wmux가 등록한 설정과 일치하는지 확인할 수 없어 빼지 않았습니다. settings.json에서 " + host.command + " 부분을 지워 주세요")
			}
			return text, nil
		}
		changed = true
		return removeMember(text, "statusLine")
	})
	if err != nil {
		return "", err
	}
	// The reports are wmux's own files; without new ones they would only grow old.
	for _, f := range []string{host.registration(root, home), host.usageFile(home), host.usageFile(home) + ".lock"} {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	if !changed {
		return "", nil
	}
	return host.name + " 상태줄을 " + path + "에서 뺐습니다.", nil
}

// lineSetting is a status line as the tower's /usage turns it on and off (DC-67).
type lineSetting struct {
	host statusLineHost
	home string
}

func towerStatusLines(home string) map[string]tui.StatusLineSetting {
	return map[string]tui.StatusLineSetting{"claude": lineSetting{claudeStatusLine, home}, "antigravity": lineSetting{agyStatusLine, home}}
}

func (s lineSetting) Look() tui.StatusLine {
	root := s.host.root()
	blocked := func(why string) tui.StatusLine {
		return tui.StatusLine{State: tui.StatusLineBlocked, Path: filepath.Join(root, "settings.json"), Detail: why}
	}
	if !filepath.IsAbs(root) {
		return blocked("CLI 설정 폴더의 경로를 확인할 수 없습니다")
	}
	out := tui.StatusLine{Path: filepath.Join(root, "settings.json")}
	if fi, err := os.Lstat(out.Path); err == nil && !fi.Mode().IsRegular() {
		return blocked("심볼릭 링크이거나 일반 파일이 아니어서 고치지 않습니다")
	}
	line, err := providers.ReadStatusLine(root, s.host.command)
	if err != nil {
		return blocked("settings.json을 읽지 못했습니다: " + err.Error())
	}
	if !line.Present {
		if _, err := exec.LookPath(s.host.tool); err != nil {
			return blocked(s.host.name + "가 설치되어 있지 않습니다")
		}
		out.State = tui.StatusLineOff
		return out
	}
	text, err := readSmallRegularFile(out.Path)
	if err != nil {
		return blocked("settings.json을 읽지 못했습니다: " + err.Error())
	}
	ours, err := s.host.owns(root, s.home, text)
	switch {
	case err != nil:
		return blocked("wmux의 등록 기록을 읽지 못했습니다: " + err.Error())
	case ours:
		out.State = tui.StatusLineOn
	case line.Reports:
		out.State, out.Detail = tui.StatusLineLinked, "끄려면 이 파일에서 "+s.host.command+" 부분을 지워 주세요."
	default:
		out.State = tui.StatusLineTaken
		_, out.Detail = s.host.status()
	}
	return out
}

func (s lineSetting) TurnOn() error {
	_, err := s.host.apply(s.host.root(), s.home, s.host.registered(s.home))
	return err
}

func (s lineSetting) TurnOff() error {
	_, err := s.host.remove(s.host.root(), s.home)
	return err
}

// editSettings changes the text of settings.json and nothing else about it: the rest stays byte for byte, the
// file is replaced at once, and a change made by somebody else in the meantime stops it.
func editSettings(root string, edit func([]byte) ([]byte, error)) (string, error) {
	if root == "" || !filepath.IsAbs(root) {
		return "", errors.New("CLI 설정 폴더의 경로를 확인할 수 없습니다")
	}
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("설정 폴더가 없습니다: %s", root)
	}
	path := filepath.Join(root, "settings.json")
	mode := fs.FileMode(0o600)
	var before []byte
	fi, err := os.Lstat(path)
	exists := err == nil
	switch {
	case exists && !fi.Mode().IsRegular():
		return "", fmt.Errorf("심볼릭 링크이거나 일반 파일이 아니어서 고치지 않았습니다: %s", path)
	case exists:
		mode = fi.Mode().Perm()
		if before, err = readSmallRegularFile(path); err != nil {
			return "", err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return "", err
	}
	text := before
	if len(bytes.TrimSpace(text)) == 0 {
		text = []byte("{}\n")
	}
	after, err := edit(text)
	if err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			return "", fmt.Errorf("%s의 JSON을 해석하지 못해 고치지 않았습니다: %w", path, err)
		}
		return "", err
	}
	if bytes.Equal(after, text) {
		return path, nil
	}
	if err := sameExceptStatusLine(text, after); err != nil {
		return "", err
	}
	temp, err := os.CreateTemp(root, ".settings.json.wmux-*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name())
	if err := errors.Join(temp.Chmod(mode), writeAll(temp, after), temp.Sync(), temp.Close()); err != nil {
		return "", err
	}
	now, err := readSmallRegularFile(path)
	if exists && (err != nil || !bytes.Equal(now, before)) || !exists && !errors.Is(err, fs.ErrNotExist) {
		return "", errors.New("그사이 settings.json이 바뀌어 고치지 않았습니다. 다시 실행해 주세요")
	}
	return path, os.Rename(temp.Name(), path)
}

func writeAll(w io.Writer, data []byte) error {
	_, err := w.Write(data)
	return err
}

// sameExceptStatusLine is the last check before a user's file is replaced.
func sameExceptStatusLine(a, b []byte) error {
	var x, y map[string]any
	if err := errors.Join(json.Unmarshal(a, &x), json.Unmarshal(b, &y)); err != nil {
		return err
	}
	delete(x, "statusLine")
	delete(y, "statusLine")
	if !reflect.DeepEqual(x, y) {
		return errors.New("다른 설정이 함께 바뀌게 되어 고치지 않았습니다")
	}
	return nil
}

// member is where one member of a JSON object stands in the text.
type member struct {
	key        string
	start, end int // from the quote of the key to the end of the value
}

// topMembers finds the members of the top-level object, and the place right after its opening brace.
func topMembers(text []byte) (list []member, open int, err error) {
	dec := json.NewDecoder(bytes.NewReader(text))
	tok, err := dec.Token()
	if err != nil {
		return nil, 0, err
	}
	if tok != json.Delim('{') {
		return nil, 0, errors.New("설정 파일이 JSON 객체가 아닙니다")
	}
	open = int(dec.InputOffset())
	at := open
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, 0, err
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, 0, err
		}
		m := member{key: tok.(string), start: at + bytes.IndexByte(text[at:], '"'), end: int(dec.InputOffset())}
		list = append(list, m)
		at = m.end
	}
	return list, open, nil
}

// addMember puts a member at the end of the top-level object, indented like the first one.
func addMember(text []byte, key string, value any) ([]byte, error) {
	list, open, err := topMembers(text)
	if err != nil {
		return nil, err
	}
	at, lead, tail, indent := open, "\n", "\n", "  "
	if len(list) > 0 {
		at, tail = list[len(list)-1].end, ""
		gap := string(text[open:list[0].start])
		if i := strings.LastIndexByte(gap, '\n'); i >= 0 {
			lead, indent = ",\n", gap[i+1:]
		} else {
			lead, indent = ", ", ""
		}
	}
	name, err := json.Marshal(key)
	if err != nil {
		return nil, err
	}
	var body []byte
	if indent == "" {
		body, err = json.Marshal(value)
	} else {
		body, err = json.MarshalIndent(value, indent, indent)
	}
	if err != nil {
		return nil, err
	}
	insert := lead + indent + string(name) + ": " + string(body) + tail
	return append(append(append([]byte(nil), text[:at]...), insert...), text[at:]...), nil
}

// removeMember takes a member out with the comma and the space that came with it.
func removeMember(text []byte, key string) ([]byte, error) {
	list, open, err := topMembers(text)
	if err != nil {
		return nil, err
	}
	for i, m := range list {
		if m.key != key {
			continue
		}
		from, to := open, m.end
		switch {
		case i > 0:
			from = list[i-1].end
		case len(list) > 1:
			from, to = m.start, list[1].start
		}
		return append(append([]byte(nil), text[:from]...), text[to:]...), nil
	}
	return text, nil
}
