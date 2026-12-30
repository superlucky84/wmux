//go:build duo

package daemon

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/transport"
)

func TestDuoLocked(t *testing.T) {
	for _, m := range []string{"session.join", "session.launch", "session.invite", "session.restart", "session.move", "session.role", "instruction.direct", "instruction.rule", "instruction.relay", "sharing.set", "agent.handoff", "tower.delete"} {
		if _, err := (&Duo{}).Call(t.Context(), m, nil); err == nil {
			t.Fatal(m)
		}
	}
}

func TestDuoProcess(t *testing.T) {
	if os.Getenv("WMUX_DUO_FIXTURE") == "yes" {
		time.Sleep(time.Minute)
		os.Exit(0)
	}
}

func TestDuoLaunch(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip(err)
	}
	root, _ := filepath.EvalSymlinks(t.TempDir())
	home, err := os.MkdirTemp("/tmp", "duo-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	home, _ = filepath.EvalSymlinks(home)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	self, _ := os.Executable()
	bin, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tmux", "ps"} {
		path, e := exec.LookPath(name)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.Symlink(path, filepath.Join(root, name)); e != nil {
			t.Fatal(e)
		}
	}
	if err = os.WriteFile(filepath.Join(root, "codex"), bin, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root)
	d, err := OpenDuo(ctx, home, root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { exec.Command("tmux", "-S", d.Socket(), "kill-server").Run() }()
	d.d.LaunchWait = 500 * time.Millisecond
	d.d.Launch = func(p, id string, _ bool) []string {
		return []string{"/usr/bin/env", "WMUX_DUO_FIXTURE=yes", filepath.Join(root, p), "-test.run=TestDuoProcess"}
	}
	d.d.Adapters = nil
	defer d.Close()
	if err = d.Start(ctx); err == nil {
		t.Fatal("missing reviewer accepted")
	}
	partial, e := d.Status(ctx)
	if e != nil || len(partial) != 2 || partial[0].Pane == "" || partial[1].Pane != "" {
		t.Fatal(partial, e)
	}
	if err = os.WriteFile(filepath.Join(root, "claude"), bin, 0755); err != nil {
		t.Fatal(err)
	}
	if err = d.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err = d.Start(ctx); err != nil {
		t.Fatal(err)
	}
	s, err := d.Status(ctx)
	if err != nil || len(s) != 2 || s[0].Connected || s[1].Connected || s[0].Pane != partial[0].Pane || s[0].Pane == s[1].Pane || s[0].Code == "" {
		t.Fatalf("%+v %v", s, err)
	}
	c, _, err := transport.Dial(ctx, home, 0, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err = c.Call(ctx, "session.join", map[string]string{"code": s[0].Code}, nil); err == nil {
		t.Fatal("join accepted")
	}
	b, _ := json.Marshal(map[string]string{"code": s[0].Code, "thread": newUUID()})
	if _, err = d.Call(ctx, "duo.join", b); err != nil {
		t.Fatal(err)
	}
	if _, err = d.Call(ctx, "duo.join", b); err == nil {
		t.Fatal("replay")
	}
	d.Close()
	again, err := OpenDuo(ctx, home, "")
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if err = again.Start(ctx); err != nil {
		t.Fatal(err)
	}
	next, err := again.Status(ctx)
	if err != nil || len(next) != 2 || next[0].Pane != s[0].Pane || next[1].Pane != s[1].Pane {
		t.Fatal(next, err)
	}

	tm := func(args ...string) {
		t.Helper()
		if b, e := exec.Command("tmux", append([]string{"-S", d.Socket()}, args...)...).CombinedOutput(); e != nil {
			t.Fatal(e, string(b))
		}
	}
	tm("new-window", "-d", "-t", "duo", "-n", "foreign", "/bin/sleep", "60")
	if again.Start(ctx) == nil {
		t.Fatal("started with unmarked pane")
	}
	if again.Stop(ctx) == nil {
		t.Fatal("stopped foreign work")
	}
	tm("kill-window", "-t", "duo:foreign")
	tm("rename-session", "-t", "duo", "original")
	tm("new-session", "-d", "-s", "duo", "/bin/sleep", "60")
	if err = again.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	tm("has-session", "-t", "=duo")
}
