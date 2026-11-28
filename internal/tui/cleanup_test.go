package tui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/tmux"
)

func TestCleanupRemovesOnlyEmptyViewsThatAreStillOurs(t *testing.T) {
	dir, _ := os.MkdirTemp("/tmp", "wmux-cl-")
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "s")
	run := func(args ...string) string {
		out, err := exec.Command("tmux", append([]string{"-S", socket}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	defer exec.Command("tmux", "-S", socket, "kill-server").Run()
	run("-f", "/dev/null", "new-session", "-d", "-s", "A", "/bin/sleep", "600")
	original := run("display-message", "-p", "-t", "A", "#{session_id}")
	view := func(name, marker string) tmux.View {
		id := run("new-session", "-d", "-t", "A", "-s", name, "-P", "-F", "#{session_id}")
		run("set-option", "-t", id, "@wmux_view_owner", marker)
		group := run("display-message", "-p", "-t", id, "#{session_group}")
		members := strings.Fields(run("list-sessions", "-F", "#{session_id}"))
		var mine []string
		for _, m := range members {
			if run("display-message", "-p", "-t", m, "#{session_group}") == group {
				mine = append(mine, m)
			}
		}
		sort.Strings(mine)
		return tmux.View{Original: original, View: id, Marker: marker, Group: group, Members: mine}
	}
	ours := view("wmux-view-a", strings.Repeat("a", 32))
	home := filepath.Join(dir, "home")
	os.Mkdir(home, 0o700)
	changed := ours
	changed.Marker = strings.Repeat("b", 32) // the session's marker is not this one
	store.WritePrivateJSON(filepath.Join(home, "tmux-views.json"), map[string]StoredView{
		"caller|1|" + original: {Socket: socket, View: changed}})
	if n := CleanupViews(context.Background(), home); n != 0 {
		t.Fatal("a view whose owner marker differs was removed")
	}
	store.WritePrivateJSON(filepath.Join(home, "tmux-views.json"), map[string]StoredView{
		"caller|1|" + original: {Socket: socket, View: ours}})
	if n := CleanupViews(context.Background(), home); n != 1 {
		t.Fatalf("removed %d", n)
	}
	if strings.Contains(run("list-sessions", "-F", "#{session_id}"), ours.View) {
		t.Fatal("view still exists")
	}
	var left map[string]StoredView
	store.ReadPrivateJSON(filepath.Join(home, "tmux-views.json"), &left)
	if len(left) != 0 {
		t.Fatalf("record kept: %+v", left)
	}
}
