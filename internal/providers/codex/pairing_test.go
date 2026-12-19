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

func TestMatchScreenThreadUniquelyMatchesAndFallsBackWhenAmbiguous(t *testing.T) {
	home, paneA, paneOther := t.TempDir(), t.TempDir(), t.TempDir()
	thread1 := "019ab000-0000-7000-8000-000000000001"
	thread2 := "019ab000-0000-7000-8000-000000000002"
	thread3 := "019ab000-0000-7000-8000-000000000003"
	dir := filepath.Join(home, "sessions", "2026", "12", "01")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeRollout := func(id, cwd, userMsg, reply string) {
		p := filepath.Join(dir, "rollout-2026-12-01T10-00-00-"+id+".jsonl")
		meta, _ := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]string{"id": id, "cwd": cwd}})
		u, _ := json.Marshal(map[string]any{"type": "event_msg", "payload": map[string]string{"type": "user_message", "message": userMsg}})
		r, _ := json.Marshal(map[string]any{"type": "event_msg", "payload": map[string]any{"type": "task_complete", "turn_id": "t1", "last_agent_message": reply}})
		if err := os.WriteFile(p, []byte(string(meta)+"\n"+string(u)+"\n"+string(r)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeRollout(thread1, paneA, "로그인 API 리팩토링 해줘", "AuthHandler와 테스트를 모두 수정했습니다.")
	writeRollout(thread2, paneA, "결제 모듈 검증해줘", "PaymentService 테스트 12개 통과했습니다.")
	writeRollout(thread3, paneOther, "로그인 API 리팩토링 해줘", "AuthHandler와 테스트를 모두 수정했습니다.")

	// 1) Unique match in paneA (thread3 has same text but different CWD -> ignored).
	got, ok := MatchScreenThread(home, paneA, "› 로그인 API 리팩토링 해줘\nAuthHandler와 테스트를 모두 수정했습니다.\n› ", nil)
	if !ok || got != thread1 {
		t.Fatalf("expected unique match %s, got %q ok=%v", thread1, got, ok)
	}

	// 2) Already-bound thread is excluded.
	if got, ok := MatchScreenThread(home, paneA, "AuthHandler와 테스트를 모두 수정했습니다.", map[string]bool{thread1: true}); ok {
		t.Fatalf("excluded thread should not match: %q", got)
	}

	// 3) Ambiguous screen showing text from two rollouts in same CWD -> refuses to guess.
	if got, ok := MatchScreenThread(home, paneA, "AuthHandler와 테스트를 모두 수정했습니다.\nPaymentService 테스트 12개 통과했습니다.", nil); ok {
		t.Fatalf("ambiguous screen matched %q", got)
	}

	// 4) Empty / brand-new Codex welcome screen -> no match (falls back to pairing code).
	if got, ok := MatchScreenThread(home, paneA, "OpenAI Codex\n› ", nil); ok {
		t.Fatalf("empty screen matched %q", got)
	}
}

func TestMatchScreenThreadIgnoresStaleSessionAboveBannerAndOlderRollouts(t *testing.T) {
	home, paneDir := t.TempDir(), t.TempDir()
	oldThread := "01a28efb-60b3-7522-9d88-75e0c734a863"
	newThread := "01a28efe-096d-7de2-93f8-90c3c4952fb0"
	dir := filepath.Join(home, "sessions", "2026", "12", "20")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeRollout := func(name, id, userMsg, reply string, mod time.Time) {
		p := filepath.Join(dir, name)
		meta, _ := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]string{"id": id, "cwd": paneDir}})
		u, _ := json.Marshal(map[string]any{"type": "event_msg", "payload": map[string]string{"type": "user_message", "message": userMsg}})
		r, _ := json.Marshal(map[string]any{"type": "event_msg", "payload": map[string]any{"type": "task_complete", "turn_id": "t1", "last_agent_message": reply}})
		if err := os.WriteFile(p, []byte(string(meta)+"\n"+string(u)+"\n"+string(r)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Truncate(time.Second)
	oldTime := now.Add(-3 * time.Minute)
	procStart := now.Add(-30 * time.Second)

	writeRollout("rollout-2026-12-20T00-46-08-"+oldThread+".jsonl", oldThread,
		"wmux 연결되나?",
		"wmux 도구는 응답하지만 현재 세션이 미참여예요.\n\n`wmux join` 또는 TUI의 `Ctrl+N`으로 이 세션을 초대해 주세요.",
		oldTime)

	// 1) alternate_screen = "never": old exited session sits above a brand-new empty Codex banner.
	// Must NOT match the dead oldThread!
	altOffFresh := `• wmux 도구는 응답하지만 현재 세션이 미참여예요.

  wmux join 또는 TUI의 Ctrl+N으로 이 세션을 초대해 주세요.

  Worked for 14s • 12:46 AM
Disconnected. No turn is running.
To reconnect, run:
  codex resume ` + oldThread + `
Token usage: total=17,162
❯ codex

  >_ OpenAI Codex (v0.179.0)
     ~/project/wmux

  Tip: Codex supports key chords.

› Ask Codex to do anything
`
	if got, ok := MatchScreenThread(home, paneDir, altOffFresh, nil); ok {
		t.Fatalf("stale session above OpenAI Codex banner falsely matched %q", got)
	}

	// 2) Same with boxed banner format (`│ >_ OpenAI Codex ... │`) and exit footer only.
	boxedFresh := "• wmux join 또는 TUI의 Ctrl+N으로 이 세션을 초대해 주세요.\n│ >_ OpenAI Codex (v0.172.0) │\n› Ask Codex to do anything\n"
	if got, ok := MatchScreenThread(home, paneDir, boxedFresh, nil); ok {
		t.Fatalf("stale session above boxed banner falsely matched %q", got)
	}
	exitFooterOnly := "• wmux join 또는 TUI의 Ctrl+N으로 이 세션을 초대해 주세요.\nTo reconnect, run:\n  codex resume " + oldThread + "\n› Ask Codex to do anything\n"
	if got, ok := MatchScreenThread(home, paneDir, exitFooterOnly, nil); ok {
		t.Fatalf("stale session above exit footer falsely matched %q", got)
	}
	singleLineExitFooter := "• wmux join 또는 TUI의 Ctrl+N으로 이 세션을 초대해 주세요.\nTo continue this session, run codex resume " + oldThread + "\n› Ask Codex to do anything\n"
	if got, ok := MatchScreenThread(home, paneDir, singleLineExitFooter, nil); ok {
		t.Fatalf("stale session above single-line exit footer falsely matched %q", got)
	}

	// 3) Once the new Codex session writes its own rollout sharing the same closing line,
	// MatchScreenThreadSince filters out the older rollout (modTime < procStart) and uniquely matches newThread!
	writeRollout("rollout-2026-12-20T00-49-02-"+newThread+".jsonl", newThread,
		"wmux 되나?",
		"wmux 도구 호출은 됩니다.\n\n`wmux join` 또는 TUI의 `Ctrl+N`으로 이 세션을 초대해 주세요.",
		now)
	altOffActive := altOffFresh + "\n› wmux 되나?\n• wmux 도구 호출은 됩니다.\n  wmux join 또는 TUI의 Ctrl+N으로 이 세션을 초대해 주세요.\n› Ask Codex to do anything\n"
	got, ok := MatchScreenThreadSince(home, paneDir, altOffActive, nil, procStart.Add(-2*time.Second))
	if !ok || got != newThread {
		t.Fatalf("expected unique match for newThread %s, got (%q, %v)", newThread, got, ok)
	}

	// 4) Even if the old text somehow remained without a banner, MatchScreenThreadSince ignores rollouts older than procStart.
	if got, ok := MatchScreenThreadSince(home, paneDir, "• wmux 도구는 응답하지만 현재 세션이 미참여예요.\n› ", nil, procStart.Add(-2*time.Second)); ok {
		t.Fatalf("rollout older than process start matched %q", got)
	}
}
