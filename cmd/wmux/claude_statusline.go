package main

import (
	"bytes"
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
	"github.com/superlucky84/wmux/internal/providers/claude"
	"github.com/superlucky84/wmux/internal/store"
)

// runClaudeStatusLine is the status line command of Claude Code: it keeps the limits of the input for the tower and
// prints them. It must not disturb the session, so a problem goes to stderr (`claude --debug` shows it) and the exit
// stays 0. --quiet prints nothing, for a user's own status line script that passes its input on.
func runClaudeStatusLine(args []string, in io.Reader, out io.Writer) error {
	quiet := len(args) == 1 && args[0] == "--quiet"
	if len(args) > 0 && !quiet {
		return errors.New("사용법: wmux claude-statusline [--quiet] (Claude Code의 상태줄이 실행하는 명령)")
	}
	input, err := io.ReadAll(io.LimitReader(in, 1<<20))
	if err != nil {
		fmt.Fprintln(os.Stderr, "wmux:", err)
		return nil
	}
	now := time.Now()
	reported, err := claude.ParseStatusLine(input, claudeHome(), now)
	if err == nil && len(reported.Windows) > 0 {
		var home string
		if home, err = store.DefaultHome(); err == nil {
			err = keepClaudeUsage(home, reported, now)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "wmux:", err)
	}
	if quiet || len(reported.Windows) == 0 {
		return nil
	}
	var parts []string
	for _, w := range reported.Windows {
		left := 100 - w.Used
		mark := ""
		if left < 20 {
			mark = "⚠"
		}
		parts = append(parts, fmt.Sprintf("%s %s%d%%", map[string]string{providers.WindowFiveHours: "5h", providers.WindowWeekly: "주"}[w.Window], mark, int(math.Floor(left))))
	}
	fmt.Fprintln(out, "남은 한도  "+strings.Join(parts, " · "))
	return nil
}

// keepClaudeUsage merges a report into the state folder. The lock is for sessions that report at the same moment.
func keepClaudeUsage(home string, reported claude.ReportedAccount, now time.Time) error {
	if err := store.EnsurePrivateDir(home); err != nil {
		return err
	}
	path := claude.UsageFile(home)
	lock, err := os.OpenFile(path+".lock", os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	var last claude.UsageReport
	if _, err := store.ReadPrivateJSON(path, &last); err != nil {
		last = claude.UsageReport{} // a broken file is replaced by what is known now
	}
	next := last.Merge(reported, now)
	if reflect.DeepEqual(next, last) {
		return nil
	}
	return store.WritePrivateJSON(path, next)
}

// statusLineCommand is what wmux registers. The path is the one on PATH when it is this binary, so an upgrade that
// moves the binary does not break it.
func statusLineCommand(home string) string {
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
	command := posixSingleQuote(bin) + " " + claude.StatusLineCommand
	if std, err := store.ResolveHome("", os.UserConfigDir); err != nil || filepath.Clean(std) != filepath.Clean(home) {
		command = store.HomeEnv + "=" + posixSingleQuote(home) + " " + command
	}
	return command
}

// claudeStatusLineCheck reports whether Claude Code hands its limits to wmux, and what to do when it does not.
func claudeStatusLineCheck(root string) (SetupCheck, string) {
	const name = "claude limits"
	line, err := claude.ReadStatusLine(root)
	switch {
	case err != nil:
		return SetupCheck{name, "unknown", "settings.json을 읽지 못했습니다: " + err.Error()}, ""
	case line.Reports:
		return SetupCheck{name, "ok", "상태줄로 남은 한도를 받습니다 (끄기: wmux setup --remove-claude-statusline)"}, ""
	case line.Present:
		return SetupCheck{name, "off", "이미 쓰고 계신 상태줄이 있어 등록하지 않습니다 (아래 안내)"},
			"Claude Code의 남은 한도도 보려면 쓰고 계신 상태줄 스크립트에서 받은 입력을 wmux에도 넘겨 주세요. 예:\n" +
				"  input=$(cat)\n  printf '%s' \"$input\" | wmux claude-statusline --quiet"
	}
	return SetupCheck{name, "off", "Claude Code의 남은 한도를 보려면 wmux setup --apply-claude-statusline"}, ""
}

func applyClaudeStatusLine(root, command string) (string, error) {
	changed := false
	path, err := editClaudeSettings(root, func(text []byte) ([]byte, error) {
		line, err := claude.ParseStatusLineSetting(text)
		if err != nil {
			return nil, err
		}
		if line.Present && !line.Ours {
			if line.Reports {
				return text, nil
			}
			return nil, errors.New("이미 다른 상태줄이 있어 바꾸지 않았습니다")
		}
		if line.Command == command {
			return text, nil
		}
		if line.Present { // ours, from another place
			if text, err = removeMember(text, "statusLine"); err != nil {
				return nil, err
			}
		}
		changed = true
		return addMember(text, "statusLine", struct {
			Type    string `json:"type"`
			Command string `json:"command"`
		}{"command", command})
	})
	if err != nil || !changed {
		return "", err
	}
	return "Claude Code 상태줄을 " + path + "에 등록했습니다. 열려 있는 세션에도 바로 적용되고, 다음 답을 받으면 값이 보입니다.", nil
}

func removeClaudeStatusLine(root, home string) (string, error) {
	changed := false
	path, err := editClaudeSettings(root, func(text []byte) ([]byte, error) {
		line, err := claude.ParseStatusLineSetting(text)
		if err != nil || !line.Present {
			return text, err
		}
		if !line.Ours {
			if line.Reports {
				return nil, errors.New("직접 고친 상태줄이라 빼지 않았습니다. settings.json에서 claude-statusline 부분을 지워 주세요")
			}
			return text, nil
		}
		changed = true
		return removeMember(text, "statusLine")
	})
	if err != nil {
		return "", err
	}
	// The last values are wmux's own files; without reports they would only grow old.
	for _, f := range []string{claude.UsageFile(home), claude.UsageFile(home) + ".lock"} {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	if !changed {
		return "", nil
	}
	return "Claude Code 상태줄을 " + path + "에서 뺐습니다.", nil
}

// editClaudeSettings changes the text of settings.json and nothing else about it: the rest stays byte for byte, the
// file is replaced at once, and a change made by somebody else in the meantime stops it.
func editClaudeSettings(root string, edit func([]byte) ([]byte, error)) (string, error) {
	if root == "" || !filepath.IsAbs(root) {
		return "", errors.New("CLAUDE_CONFIG_DIR 또는 HOME 경로를 확인할 수 없습니다")
	}
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("Claude 설정 폴더가 없습니다: %s", root)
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
