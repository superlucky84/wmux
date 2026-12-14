package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// servedAgent is a fake agent CLI in a pane that runs wmux commands as its children.
type servedAgent struct {
	t    *testing.T
	dir  string
	n    int
	pane string
}

func (w *joinWorld) servedAgent(alias string) *servedAgent {
	w.t.Helper()
	dir := filepath.Join(w.dir, "agent-"+alias)
	os.MkdirAll(dir, 0o700)
	a := &servedAgent{t: w.t, dir: dir}
	a.pane = w.agent("codex", "WMUX_FAKE_AGENT=serve", "WMUX_AGENT_DIR="+dir)
	if out, err := w.cli("session", "invite", "--tower", w.tower, "--pane", a.pane, "--alias", alias); err != nil {
		w.t.Fatalf("invite %s: %v %s", alias, err, out)
	}
	return a
}

func (a *servedAgent) run(args ...string) string {
	a.t.Helper()
	a.n++
	os.WriteFile(filepath.Join(a.dir, fmt.Sprintf("cmd-%d", a.n)), []byte(strings.Join(args, "\n")), 0o600)
	path := filepath.Join(a.dir, fmt.Sprintf("out-%d", a.n))
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if data, err := os.ReadFile(path); err == nil {
			return string(data)
		}
	}
	a.t.Fatalf("agent command %v gave no answer", args)
	return ""
}

func TestAgentsTalkThroughWmuxOnlyWhileSharingIsOn(t *testing.T) {
	w := newJoinWorld(t)
	a, b := w.servedAgent("A"), w.servedAgent("B")
	if out := a.run("tell", "B", "질문"); !strings.Contains(out, "공유가 꺼져") {
		t.Fatalf("tell with sharing off: %s", out)
	}
	if out, err := w.cli("sharing", "on", "--tower", w.tower); err != nil || !strings.Contains(out, "공유를 켰습니다") {
		t.Fatalf("sharing on: %v %s", err, out)
	}
	if out := a.run("peers"); !strings.Contains(out, "B  codex") {
		t.Fatalf("peers: %s", out)
	}
	if out := a.run("tell", "B", "API 형식이 뭐야?"); !strings.Contains(out, "B에게 보냈습니다") || !strings.Contains(out, "남은 메시지 9개") {
		t.Fatalf("tell: %s", out)
	}
	if out := b.run("inbox"); !strings.Contains(out, "A에게서") || !strings.Contains(out, "API 형식이 뭐야?") || !strings.Contains(out, "wmux tell A") {
		t.Fatalf("inbox: %s", out)
	}
	if out := b.run("inbox"); !strings.Contains(out, "새 메시지가 없습니다") {
		t.Fatalf("second inbox: %s", out)
	}
	// Outside a member's agent the commands are refused.
	if _, err := w.cli("tell", "B", "밖에서"); err == nil || !strings.Contains(err.Error(), "참여한 에이전트 세션") {
		t.Fatalf("tell from outside: %v", err)
	}
	if out, err := w.cli("sharing", "limit", "1", "--tower", w.tower); err != nil {
		t.Fatalf("limit: %v %s", err, out)
	}
	if out := b.run("tell", "A", "답"); !strings.Contains(out, "멈춥니다") {
		t.Fatalf("reaching the limit: %s", out)
	}
	if out := a.run("tell", "B", "또"); !strings.Contains(out, "한도") {
		t.Fatalf("past the limit: %s", out)
	}
	w.cli("sharing", "reset", "--tower", w.tower)
	w.cli("automation", "pause", "--tower", w.tower)
	if out := a.run("tell", "B", "멈춤 중"); !strings.Contains(out, "일시정지") {
		t.Fatalf("tell while paused: %s", out)
	}
	w.cli("automation", "resume", "--tower", w.tower)
	if out := a.run("tell", "B", "다시"); !strings.Contains(out, "보냈습니다") {
		t.Fatalf("after reset and resume: %s", out)
	}
	// B's "답" to A was never taken, and "다시" waits for B: both are cancelled.
	if out, err := w.cli("sharing", "off", "--tower", w.tower); err != nil || !strings.Contains(out, "2개를 취소했습니다") {
		t.Fatalf("sharing off: %v %s", err, out)
	}
}

func TestHandoffAndReportThroughAgentCLI(t *testing.T) {
	w := newJoinWorld(t)
	a, b := w.servedAgent("A"), w.servedAgent("B")
	if out := a.run("handoff", "B", "검토"); !strings.Contains(out, "공유가 꺼져") {
		t.Fatal(out)
	}
	if out, err := w.cli("sharing", "on", "--tower", w.tower); err != nil {
		t.Fatal(out, err)
	}
	if out := a.run("handoff", "B", "구현 결과를 검토해 주세요"); !strings.Contains(out, "인계를 등록") {
		t.Fatal(out)
	}
	msg := b.run("inbox")
	_, tail, ok := strings.Cut(msg, "wmux report --for ")
	if !ok || !strings.Contains(msg, "구현 결과를 검토") {
		t.Fatal(msg)
	}
	id := strings.Fields(tail)[0]
	if out := b.run("report", "--for", id, "검토 완료"); !strings.Contains(out, "보고했습니다") {
		t.Fatal(out)
	}
	if out, err := w.cli("queue", "--tower", w.tower); err != nil || !strings.Contains(out, "최종 보고 · 검토 완료") {
		t.Fatal(out, err)
	}
}
