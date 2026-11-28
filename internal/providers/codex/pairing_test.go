package codex

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPairingIsConfirmedOnlyByACommandRunInThePanesThread(t *testing.T) {
	home, pane, other := t.TempDir(), t.TempDir(), t.TempDir()
	thread := "019ab000-0000-7000-8000-00000000c0de"
	path := filepath.Join(home, "sessions", "2026", "11", "28", "rollout-2026-11-28T10-00-00-"+thread+".jsonl")
	os.MkdirAll(filepath.Dir(path), 0o700)
	issued := time.Date(2026, 11, 28, 10, 5, 0, 0, time.UTC)
	at := func(minutes int) string {
		return issued.Add(time.Duration(minutes) * time.Minute).Format(time.RFC3339Nano)
	}
	line := func(ts, kind string, payload any) string {
		data, _ := json.Marshal(map[string]any{"timestamp": ts, "type": kind, "payload": payload})
		return string(data) + "\n"
	}
	shell := func(command, output string) map[string]any {
		return map[string]any{"type": "message", "role": "user", "content": []map[string]string{{"type": "input_text",
			"text": "<user_shell_command>\n<command>\n" + command + "\n</command>\n<result>\n" + output + "\n</result>\n</user_shell_command>"}}}
	}
	write := func(cwd string, lines ...string) {
		content := line(at(-10), "session_meta", map[string]string{"id": thread, "cwd": cwd})
		for _, l := range lines {
			content += l
		}
		os.WriteFile(path, []byte(content), 0o600)
	}
	check := func(name, cwd string, want error, lines ...string) {
		t.Helper()
		write(cwd, lines...)
		err := VerifyPairing(home, thread, "K7QWERTY", pane, issued)
		if (want == nil) != (err == nil) || (want == ErrNotYet && !errors.Is(err, ErrNotYet)) || (want == errAny && errors.Is(err, ErrNotYet)) {
			t.Errorf("%s: %v, want %v", name, err, want)
		}
	}
	check("nothing yet", pane, ErrNotYet)
	check("before the code was issued", pane, ErrNotYet, line(at(-3), "response_item", shell("wmux join --code K7QWERTY", "")))
	check("code only in the output", pane, ErrNotYet, line(at(1), "response_item", shell("echo hi", "K7QWERTY")))
	check("another folder", other, errAny, line(at(1), "response_item", shell("wmux join --code K7QWERTY", "")))
	check("confirmed", pane, nil, line(at(1), "response_item", shell("WMUX_HOME=/x wmux join --code K7QWERTY", "확인 중입니다")))
}

// errAny stands for any error that is not ErrNotYet.
var errAny = errors.New("any error")
