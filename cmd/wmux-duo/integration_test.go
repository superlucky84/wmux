//go:build duo && darwin

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/store"
)

// Only copies installed by this test act as fake provider binaries.
func TestMain(m *testing.M) {
	name := filepath.Base(os.Args[0])
	if os.Getenv("DUO_FIXTURE_ROOT") != "" && (name == "codex" || name == "claude" || name == "agy") {
		fixture(name)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fixture(name string) {
	args := strings.Join(os.Args[1:], " ")
	model := ""
	for i, arg := range os.Args {
		if arg == "--model" && i+1 < len(os.Args) {
			model = os.Args[i+1]
		}
	}
	var team store.EventTeam
	if err := json.Unmarshal([]byte(os.Getenv("DUO_TEST_TEAM")), &team); err != nil {
		panic(err)
	}
	choice := store.EventModel{Provider: name, Model: model}
	if name == "agy" {
		choice.Provider = "antigravity"
	}
	for i, arg := range os.Args {
		if i+1 >= len(os.Args) {
			break
		}
		if arg == "--effort" && name != "codex" {
			choice.Effort = os.Args[i+1]
		}
		if arg == "--config" && name == "codex" && strings.HasPrefix(os.Args[i+1], `model_reasoning_effort="`) {
			choice.Effort = strings.TrimSuffix(strings.TrimPrefix(os.Args[i+1], `model_reasoning_effort="`), `"`)
		}
	}
	switch {
	case strings.Contains(args, "--help"):
		out := os.Stdout
		if name == "agy" {
			out = os.Stderr
		}
		fmt.Fprintln(out, "--effort --config --no-server --settings --disable-slash-commands --input-format --output-format stream-json --model --sandbox --ignore-user-config --ignore-rules --ephemeral --no-subagents --restricted --tools --strict-mcp-config --no-session-persistence dontAsk")
		return
	case args == "login status":
		fmt.Println("fixture")
		return
	case strings.HasPrefix(args, "exec ") || strings.HasPrefix(args, "-p "), strings.Contains(args, "--input-format stream-json"):
		if name == "agy" {
			fmt.Println(`{"event":"init","conversation_id":"sample","init":{"permission_mode":"strict"}}`)
		}
		data, _ := io.ReadAll(os.Stdin)
		if name == "agy" {
			var req struct {
				Event   string
				Message struct{ Content string }
			}
			if json.Unmarshal(data, &req) != nil || req.Event != "user" || !strings.Contains(args, `--settings {"toolPermission":"strict"}`) || !strings.Contains(args, "--no-server --sandbox") || os.Getenv("ANTIGRAVITY_APP_DATA_DIR") != os.Getenv("TMPDIR") {
				os.Exit(4)
			}
			data = []byte(req.Message.Content)
		}
		review := strings.HasPrefix(string(data), "Independently review")
		expected := team.Designer
		implementation := strings.Contains(string(data), `"phase":"implement"`)
		if team.CrossReview {
			if review != implementation {
				expected = team.Developer
			}
			if implementation && !strings.Contains(string(data), "design accepted") {
				os.Exit(5)
			}
		} else if review {
			expected = team.Reviewer
		} else if team.Trio() && strings.HasPrefix(string(data), "Implement only") {
			expected = team.Developer
		}
		if choice != expected {
			os.Exit(2)
		}
		var reply string
		if team.CrossReview && !implementation && review {
			reply = `{"verdict":"approve","feedback":"design accepted"}`
		} else if team.CrossReview && implementation && !strings.Contains(string(data), "fix output") {
			if review {
				reply = `{"verdict":"revise","feedback":"fix output"}`
			} else {
				reply = `{"files":{"result.txt":"draft","second.txt":"second"}}`
			}
		} else if review {
			reply = `{"verdict":"approve","feedback":"ok"}`
		} else if strings.Contains(string(data), `"phase":"implement"`) {
			reply = `{"files":{"result.txt":"verified implementation","second.txt":"second"}}`
		} else {
			reply = `{"body":"## Phase 1 — verified design"}`
		}
		if name == "agy" {
			json.NewEncoder(os.Stdout).Encode(map[string]any{"event": "result", "result": map[string]string{"conversation_id": "sample", "status": "SUCCESS", "response": reply}})
		} else {
			fmt.Println(reply)
		}
		return
	}
	if choice != team.Designer && choice != team.Reviewer && choice != team.Developer {
		os.Exit(3)
	}
	cwd, _ := os.Getwd()
	base := os.Getenv("DUO_FIXTURE_ROOT")
	if name == "codex" {
		thread := fmt.Sprintf("019ab000-0000-7000-8000-%012x", os.Getpid())
		msg := fmt.Sprintf("unique codex screen for the autonomous tower fixture %d", os.Getpid())
		dir := filepath.Join(base, "sessions", "2026", "12", "30")
		os.MkdirAll(dir, 0700)
		meta, _ := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]string{"id": thread, "cwd": cwd}})
		user, _ := json.Marshal(map[string]any{"type": "event_msg", "payload": map[string]string{"type": "user_message", "message": msg}})
		os.WriteFile(filepath.Join(dir, "rollout-2026-12-30T10-00-00-"+thread+".jsonl"), []byte(string(meta)+"\n"+string(user)+"\n"), 0600)
		fmt.Println(msg)
	} else if name == "agy" {
		fmt.Println("Antigravity")
		fmt.Print("> ")
	} else {
		sock := filepath.Join(base, fmt.Sprintf("c%d.sock", os.Getpid()))
		l, e := net.Listen("unix", sock)
		if e != nil {
			panic(e)
		}
		defer l.Close()
		dir := filepath.Join(base, "sessions")
		os.MkdirAll(dir, 0700)
		b, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "sessionId": os.Args[2], "cwd": cwd, "peerProtocol": 1, "messagingSocketPath": sock, "status": "idle"})
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.json", os.Getpid())), b, 0600)
	}
	time.Sleep(2 * time.Minute)
}
func TestDuoCoexistence(t *testing.T) {
	agy := store.EventModel{Provider: "antigravity", Model: "gemini-fixture"}
	for name, team := range map[string]store.EventTeam{
		"effort":      {Designer: store.EventModel{Provider: "codex", Effort: "xhigh"}, Developer: store.EventModel{Provider: "antigravity", Model: "gemini-fixture", Effort: "medium"}, Reviewer: store.EventModel{Provider: "claude", Effort: "low"}},
		"cross":       {CrossReview: true, Designer: store.EventModel{Provider: "codex", Model: "fixture-a"}, Developer: store.EventModel{Provider: "claude", Model: "sonnet"}},
		"trio-codex":  {Designer: store.EventModel{Provider: "codex", Model: "fixture-design"}, Developer: store.EventModel{Provider: "codex", Model: "fixture-dev"}, Reviewer: store.EventModel{Provider: "claude"}},
		"trio":        {Designer: store.EventModel{Provider: "codex"}, Developer: agy, Reviewer: store.EventModel{Provider: "claude", Model: "opus"}},
		"agy-claude":  {Designer: agy, Reviewer: store.EventModel{Provider: "claude", Model: "opus"}},
		"claude-agy":  {Designer: store.EventModel{Provider: "claude"}, Reviewer: agy},
		"agy-codex":   {Designer: agy, Reviewer: store.EventModel{Provider: "codex"}},
		"codex-agy":   {Designer: store.EventModel{Provider: "codex"}, Reviewer: agy},
		"agy-agy":     {Designer: agy, Reviewer: store.EventModel{Provider: "antigravity", Model: "gemini-second"}},
		"default":     store.EventTeam{}.Defaults(),
		"swapped":     {Designer: store.EventModel{Provider: "claude", Model: "opus"}, Reviewer: store.EventModel{Provider: "codex", Model: "fixture-codex"}},
		"both-codex":  {Designer: store.EventModel{Provider: "codex", Model: "fixture-a"}, Reviewer: store.EventModel{Provider: "codex", Model: "fixture-b"}},
		"both-claude": {Designer: store.EventModel{Provider: "claude", Model: "opus"}, Reviewer: store.EventModel{Provider: "claude", Model: "sonnet"}},
	} {
		t.Run(name, func(t *testing.T) { runTeamFixture(t, team) })
	}
}
func runTeamFixture(t *testing.T, team store.EventTeam) {
	data, _ := json.Marshal(team)
	t.Setenv("DUO_TEST_TEAM", string(data))
	if _, e := exec.LookPath("tmux"); e != nil {
		t.Skip(e)
	}
	base, e := os.MkdirTemp("/tmp", "duo-i-")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(base)
	base, _ = filepath.EvalSymlinks(base)
	project := filepath.Join(base, "project")
	if e = os.Mkdir(project, 0700); e != nil {
		t.Fatal(e)
	}
	self, _ := os.Executable()
	bin, e := os.ReadFile(self)
	if e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"claude", "codex", "agy"} {
		if e = os.WriteFile(filepath.Join(base, name), bin, 0755); e != nil {
			t.Fatal(e)
		}
	}
	for _, key := range []string{"CODEX_HOME", "CLAUDE_CONFIG_DIR", "DUO_FIXTURE_ROOT"} {
		t.Setenv(key, base)
	}
	t.Setenv("PATH", base+":"+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(t.Context(), 65*time.Second)
	defer cancel()
	normal := &daemon.Daemon{Home: filepath.Join(base, "normal"), DefaultTower: "ordinary"}
	ready := normal.Ready()
	done := make(chan error, 1)
	go func() { done <- normal.Run(ctx) }()
	select {
	case <-ready:
	case e := <-done:
		t.Fatal(e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	defer func() { cancel(); <-done }()
	before, e := normal.Service().Snapshot(ctx)
	if e != nil {
		t.Fatal(e)
	}
	x, e := daemon.OpenDuoWithTeam(ctx, filepath.Join(base, "experiment"), project, team)
	if e != nil {
		t.Fatal(e)
	}
	defer x.Close()
	defer func() { exec.Command("tmux", "-S", x.Socket(), "kill-server").Run() }()
	if e = x.Start(ctx); e != nil {
		t.Fatal(e)
	}
	roles, e := x.Status(ctx)
	if e != nil || len(roles) != len(team.Roles()) {
		t.Fatalf("%+v %v", roles, e)
	}
	for i, model := range team.Roles() {
		if !roles[i].Connected || roles[i].Role != model.Role || roles[i].Provider != model.Provider || roles[i].Model != model.Model || roles[i].Effort != model.Effort {
			t.Fatal(roles)
		}
		if model.Model != "" {
			cmd, err := exec.Command("tmux", "-S", x.Socket(), "display-message", "-p", "-t", roles[i].Pane, "#{pane_start_command}").Output()
			if err != nil || !strings.Contains(string(cmd), "--model "+model.Model) {
				t.Fatal(string(cmd), err)
			}
		}
	}
	in, send := io.Pipe()
	defer send.Close()
	output, report := io.Pipe()
	defer output.Close()
	finished := make(chan error, 1)
	go func() {
		finished <- console(ctx, x, filepath.Join(base, "experiment"), project, bufio.NewScanner(in), report)
		report.Close()
	}()
	lines := make(chan string, 100)
	go func() {
		sc := bufio.NewScanner(output)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	fmt.Fprintln(send, "design LIVE fixture")
	approvals := 0
	for {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case line, ok := <-lines:
			if !ok {
				t.Fatal("console stopped")
			}
			t.Log(line)
			if strings.Contains(line, "중단") {
				t.Fatal(line)
			}
			if _, code, found := strings.Cut(line, "승인 코드 "); found {
				approvals++
				if approvals == 1 {
					fmt.Fprintln(send, "approve", code, "1 result.txt | second.txt")
				} else {
					fmt.Fprintln(send, "finish", code)
					fmt.Fprintln(send, "exit")
					goto complete
				}
			}
		}
	}
complete:
	if e = <-finished; e != nil {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(filepath.Join(project, "result.txt")); e != nil || string(b) != "verified implementation" {
		t.Fatal(e, string(b))
	}
	if b, e := os.ReadFile(filepath.Join(project, "second.txt")); e != nil || string(b) != "second" {
		t.Fatal(e, string(b))
	}
	x.Close()
	home := filepath.Join(base, "experiment")
	other := team
	if team.Trio() || team.CrossReview {
		other.Developer.Model = "different"
	} else {
		other.Reviewer.Model = "different"
	}
	if mismatch, err := daemon.OpenDuoWithTeam(ctx, home, "", other); err == nil {
		mismatch.Close()
		t.Fatal("changed selection accepted")
	}
	reopened, e := daemon.OpenDuoWithTeam(ctx, home, "", team)
	if e != nil {
		t.Fatal(e)
	}
	defer reopened.Close()
	if reopened.Team() != team {
		t.Fatal(reopened.Team())
	}
	if team.Trio() || team.CrossReview {
		if err := reopened.Start(ctx); err != nil {
			t.Fatal(err)
		}
		after, err := reopened.Status(ctx)
		if err != nil || len(after) != len(roles) {
			t.Fatal(after, err)
		}
		seen := map[string]bool{}
		for i, r := range after {
			if !r.Connected || r.Pane == "" || seen[r.Pane] || r.Pane != roles[i].Pane || r.Role != roles[i].Role || r.Model != roles[i].Model || r.Provider != roles[i].Provider {
				t.Fatalf("before=%+v after=%+v", roles, after)
			}
			seen[r.Pane] = true
		}
	}
	if team.Designer.Provider == "antigravity" && team.Reviewer.Provider == "antigravity" {
		if err := exec.Command("tmux", "-S", x.Socket(), "send-keys", "-t", roles[0].Pane, "-l", "draft").Run(); err != nil {
			t.Fatal(err)
		}
		var checked bool
		for i := 0; i < 10; i++ {
			status, err := reopened.Status(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if !status[0].Connected && strings.Contains(status[0].Reason, "작성 중") && status[1].Connected {
				checked = true
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if !checked {
			t.Fatal("draft in a single Antigravity pane must block only that role")
		}
	}
	if e = reopened.Stop(ctx); e != nil {
		t.Fatal(e)
	}
	after, e := normal.Service().Snapshot(ctx)
	if e != nil || before.Seq != after.Seq || len(after.Towers) != 1 || len(after.Towers[0].Sessions) != 0 {
		t.Fatal("ordinary tower changed", e)
	}
}
