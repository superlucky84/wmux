package tmux

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/proc"
)

// isolated starts a private tmux server; the user's servers are never touched.
func isolated(t *testing.T) (Client, string) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "wmux-x-")
	if err != nil {
		t.Fatal(err)
	}
	c := Client{Socket: filepath.Join(dir, "s")}
	t.Cleanup(func() {
		exec.Command("tmux", "-S", c.Socket, "kill-server").Run()
		os.RemoveAll(dir)
	})
	if out, err := exec.Command("tmux", "-S", c.Socket, "-f", "/dev/null", "new-session", "-d", "-s", "w", "/bin/sleep", "120").CombinedOutput(); err != nil {
		t.Fatalf("start tmux: %v %s", err, out)
	}
	return c, dir
}

// TestMain lets a copy of the test binary stand in for an agent CLI: with WMUX_FAKE_AGENT=1 it only sleeps. (A copy
// of a system binary such as /bin/sleep is killed by macOS code signing.)
func TestMain(m *testing.M) {
	if os.Getenv("WMUX_FAKE_AGENT") == "1" {
		time.Sleep(2 * time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeAgent copies the test binary under an agent CLI name so the process table shows that executable. The returned
// command runs it.
func fakeAgent(t *testing.T, dir, name string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o755); err != nil {
		t.Fatal(err)
	}
	return "WMUX_FAKE_AGENT=1 " + path
}

func newPane(t *testing.T, c Client, command string) string {
	t.Helper()
	out, err := c.run(context.Background(), "new-window", "-d", "-P", "-F", "#{pane_id}", "/bin/sh", "-c", command)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

func snapshot(t *testing.T) proc.Table {
	t.Helper()
	table, err := proc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return table
}

func TestServerIdentityChangesWithTheServerProcess(t *testing.T) {
	c, _ := isolated(t)
	ctx := context.Background()
	first, err := c.Server(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if first.PID <= 1 || first.Started == "" || first.Inode == 0 || !strings.HasPrefix(first.Version, "3.") {
		t.Fatalf("server %+v", first)
	}
	again, _ := c.Server(ctx)
	if again.Key() != first.Key() {
		t.Fatal("same server reported two identities")
	}
	exec.Command("tmux", "-S", c.Socket, "kill-server").Run()
	time.Sleep(100 * time.Millisecond)
	exec.Command("tmux", "-S", c.Socket, "-f", "/dev/null", "new-session", "-d", "/bin/sleep", "120").Run()
	replaced, err := c.Server(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if replaced.Key() == first.Key() {
		t.Fatal("a new server on the same socket path kept the old identity")
	}
	if _, err := (Client{Socket: "relative/sock"}).Server(ctx); err == nil {
		t.Fatal("relative socket accepted")
	}
}

func TestPaneReadsMetadataExactlyAndNoticesReuse(t *testing.T) {
	c, _ := isolated(t)
	ctx := context.Background()
	id := newPane(t, c, "exec /bin/sleep 120")
	pane, err := c.Pane(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if pane.ID != id || pane.PID <= 1 || pane.Started == "" || pane.CWD == "" || pane.Dead {
		t.Fatalf("pane %+v", pane)
	}
	panes, err := c.Panes(ctx, snapshot(t))
	if err != nil || len(panes) != 2 {
		t.Fatalf("panes %+v %v", panes, err)
	}
	if _, err := c.run(ctx, "respawn-pane", "-k", "-t", id, "/bin/sleep", "120"); err != nil {
		t.Fatal(err)
	}
	respawned, _ := c.Pane(ctx, id)
	if respawned.PID == pane.PID {
		t.Fatal("respawned pane kept its process")
	}
	c.run(ctx, "kill-pane", "-t", id)
	if _, err := c.Pane(ctx, id); !errors.Is(err, ErrPaneGone) {
		t.Fatalf("killed pane: %v", err)
	}
	for _, bad := range []string{"1", "%1; kill-server", ""} {
		if _, err := c.Pane(ctx, bad); err == nil {
			t.Errorf("pane id %q accepted", bad)
		}
	}
}

func TestMetadataWithoutAUTF8Locale(t *testing.T) {
	c, _ := isolated(t)
	for _, variable := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		t.Setenv(variable, "")
	}
	ctx := context.Background()
	if server, err := c.Server(ctx); err != nil || server.Version == "" {
		t.Fatalf("server identity: %+v, %v", server, err)
	}
	panes, err := c.Panes(ctx, snapshot(t))
	if err != nil || len(panes) != 1 {
		t.Fatalf("pane list: %+v, %v", panes, err)
	}
	if pane, err := c.Pane(ctx, panes[0].ID); err != nil || pane != panes[0] {
		t.Fatalf("pane lookup: %+v, %v", pane, err)
	}
}

func TestDetectFindsTheAgentCLIInAPane(t *testing.T) {
	c, dir := isolated(t)
	ctx := context.Background()
	claude := fakeAgent(t, dir, "claude")
	codex := fakeAgent(t, dir, "codex")
	agent := newPane(t, c, claude+"; true")
	plain := newPane(t, c, "/bin/sleep 120; true")
	mixed := newPane(t, c, claude+" & "+codex+"; wait")
	time.Sleep(300 * time.Millisecond)
	table := snapshot(t)
	panes, _ := c.Panes(ctx, table)
	byID := map[string]Pane{}
	for _, p := range panes {
		byID[p.ID] = p
	}
	found, ok, err := Detect(table, byID[agent])
	if err != nil || !ok || found.Provider != Claude || found.Process.PPID != byID[agent].PID {
		t.Fatalf("agent pane: %+v %v %v", found, ok, err)
	}
	if _, ok, err := Detect(table, byID[plain]); ok || err != nil {
		t.Fatalf("plain pane detected as an agent: %v", err)
	}
	if _, _, err := Detect(table, byID[mixed]); err == nil {
		t.Fatal("two agent CLIs in one pane were not reported as ambiguous")
	}
	if _, _, err := Detect(table, Pane{ID: "%99", PID: 0}); !errors.Is(err, ErrPaneGone) {
		t.Fatalf("pane without a process: %v", err)
	}
}

func TestDetectIgnoresAgentsSpawnedByWmuxDaemon(t *testing.T) {
	// Simulate a shell pane running `wmux daemon run`, which spawns `codex app-server` underneath itself.
	table := proc.Table{
		100: {PID: 100, PPID: 1, Started: "t0", Exe: "-zsh"},
		200: {PID: 200, PPID: 100, Started: "t1", Exe: "/Users/me/project/wmux/bin/wmux"},
		300: {PID: 300, PPID: 200, Started: "t2", Exe: "/opt/homebrew/bin/codex"},
		// Also verify a direct codex pane is still detected.
		400: {PID: 400, PPID: 1, Started: "t0", Exe: "-zsh"},
		500: {PID: 500, PPID: 400, Started: "t3", Exe: "/opt/homebrew/bin/codex"},
	}
	if agent, ok, err := Detect(table, Pane{ID: "%87", PID: 100}); err != nil || ok {
		t.Fatalf("wmux daemon pane misdetected as agent: agent=%+v ok=%v err=%v", agent, ok, err)
	}
	if agent, ok, err := Detect(table, Pane{ID: "%88", PID: 400}); err != nil || !ok || agent.Provider != Codex || agent.Process.PID != 500 {
		t.Fatalf("real codex pane not detected: agent=%+v ok=%v err=%v", agent, ok, err)
	}
}
