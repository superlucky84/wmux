//go:build duo

package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/store"
)

func TestGrant(t *testing.T) {
	dir := t.TempDir()
	if _, e := grant(dir, design, "main.go"); e == nil {
		t.Fatal("design granted code")
	}
	for _, path := range []string{"../escape", ".git/config", "DUO_DESIGN.md", "/tmp/foo", "link", "dir/link"} {
		os.Symlink(dir, filepath.Join(dir, "dir"))
		os.Symlink(filepath.Join(dir, "foo"), filepath.Join(dir, "link"))
		if _, e := grant(dir, implement, path); e == nil {
			t.Fatal(path)
		}
	}
	g, e := grant(dir, design, designFile)
	if e != nil {
		t.Fatal(e)
	}
	if e = g.apply(t.Context(), reviewer, "review"); e == nil {
		t.Fatal("reviewer wrote")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if e = g.apply(ctx, designer, "late"); e == nil {
		t.Fatal("revoked")
	}
	if e = g.apply(t.Context(), designer, "approved"); e != nil {
		t.Fatal(e)
	}
	if e = g.apply(t.Context(), designer, "stale"); e == nil {
		t.Fatal("replay")
	}
}
func TestSandbox(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := probe(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestInstalledTools(t *testing.T) {
	if os.Getenv("WMUX_DUO_CHECK_TOOLS") != "1" {
		t.Skip("local CLI check")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if e := checkTools(ctx); e != nil {
		t.Fatal(e)
	}
}

func TestDelayedCommandCanceled(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	dir, e := scratchDir()
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := isolated(ctx, dir, "/bin/sh", "-c", "echo started > marker; sleep 2; echo late > late")
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	for {
		if _, e = os.Stat(filepath.Join(dir, "marker")); e == nil {
			break
		}
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if cmd.Wait() == nil {
		t.Fatal("completed despite cancel")
	}
	if _, e = os.Stat(filepath.Join(dir, "late")); !os.IsNotExist(e) {
		t.Fatal("late write")
	}
}

func TestCrossReviewEffort(t *testing.T) {
	team := store.EventTeam{CrossReview: true, Designer: store.EventModel{Provider: "codex", Effort: "high"}, Developer: store.EventModel{Provider: "codex", Effort: "low"}}
	for stage, level := range map[string]string{design: "low", implement: "high"} {
		args, err := providerArgs(team, request{Stage: stage, Role: reviewer})
		if err != nil || !strings.HasSuffix(strings.Join(args, " "), `--config model_reasoning_effort="`+level+`" -`) {
			t.Fatal(stage, args, err)
		}
	}
}

func TestInstalledEffortFlags(t *testing.T) {
	if os.Getenv("WMUX_DUO_CHECK_TOOLS") != "1" {
		t.Skip("local CLI check")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	team := store.EventTeam{Designer: store.EventModel{Provider: "codex", Effort: "high"}, Developer: store.EventModel{Provider: "antigravity", Effort: "medium"}, Reviewer: store.EventModel{Provider: "claude", Effort: "low"}}
	if err := preflightTeam(ctx, team); err != nil {
		t.Fatal(err)
	}
}

func TestEffortHelpValues(t *testing.T) {
	for _, help := range []string{"  --effort <level>  Effort level\n          (low, medium, high)\n  --other max", "--effort  Reasoning (none|low|medium|high)"} {
		if !effortAllowed(help, "high") || effortAllowed(help, "xhigh") || effortAllowed(help, "max") {
			t.Fatal(help)
		}
	}
}
