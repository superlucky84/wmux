package proc

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestParseKeepsSpacesInTheExecutablePath(t *testing.T) {
	table, err := Parse(`    1     0 Fri Nov 28 09:00:00 2026     /sbin/launchd
  501     1 Fri Nov 28 09:00:01 2026     /Users/u/Library/Application Support/x/bin/codex
  502   501 Fri Nov 28 09:00:02 2026     -zsh
`)
	if err != nil {
		t.Fatal(err)
	}
	if p := table[501]; p.Exe != "/Users/u/Library/Application Support/x/bin/codex" || p.Name() != "codex" || p.Started != "Fri Nov 28 09:00:01 2026" {
		t.Fatalf("parsed %+v", p)
	}
	if table[502].Name() != "zsh" || table[502].PPID != 501 {
		t.Fatalf("login shell %+v", table[502])
	}
	if _, err := Parse("garbage line\n"); err == nil {
		t.Fatal("malformed line accepted")
	}
}

func TestSnapshotSeesThisProcessAndItsParent(t *testing.T) {
	table, err := Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	self, ok := table[os.Getpid()]
	if !ok || self.PPID != os.Getppid() || self.Started == "" {
		t.Fatalf("self %+v", self)
	}
	parent := table[os.Getppid()]
	if !table.IsDescendant(os.Getpid(), parent) {
		t.Fatal("not a descendant of its parent")
	}
	if table.IsDescendant(os.Getpid(), Process{PID: parent.PID, Started: "another start"}) {
		t.Fatal("a reused PID with another start time counted as the ancestor")
	}
	if Started(context.Background(), os.Getpid()) != self.Started {
		t.Fatal("single lookup differs from the snapshot")
	}
	if Started(context.Background(), 999999) != "" {
		t.Fatal("missing process has a start time")
	}
}

func TestStartTimeTellsAGoneProcessFromAnUnansweredPS(t *testing.T) {
	ctx := context.Background()
	if started, found, err := StartTime(ctx, os.Getpid()); err != nil || !found || started == "" {
		t.Fatalf("this process: %q %v %v", started, found, err)
	}
	cmd := exec.Command("true")
	cmd.Run()
	if started, found, err := StartTime(ctx, cmd.Process.Pid); err != nil || found || started != "" {
		t.Fatalf("an exited process: %q %v %v", started, found, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, found, err := StartTime(cancelled, os.Getpid()); err == nil || found {
		t.Fatalf("ps that never ran was taken as an answer: %v %v", found, err)
	}
	if Started(cancelled, os.Getpid()) != "" {
		t.Fatal("Started without an answer")
	}
}

func TestProcessStartTimeParsesLocaleCLStart(t *testing.T) {
	got, ok := (Process{Started: "Sun Dec 20 00:49:02 2026"}).StartTime()
	if !ok || got.Year() != 2026 || got.Month() != time.December || got.Day() != 20 || got.Hour() != 0 || got.Minute() != 49 || got.Second() != 2 {
		t.Fatalf("double-digit day = (%v, %v)", got, ok)
	}
	got2, ok2 := (Process{Started: "Fri Dec  5 09:00:01 2026"}).StartTime()
	if !ok2 || got2.Day() != 5 || got2.Hour() != 9 || got2.Second() != 1 {
		t.Fatalf("single-digit day (two spaces) = (%v, %v)", got2, ok2)
	}
	got3, ok3 := (Process{Started: "Fri Dec 5 09:00:01 2026"}).StartTime()
	if !ok3 || got3.Day() != 5 || got3.Hour() != 9 || got3.Second() != 1 {
		t.Fatalf("single-digit day (normalized single space) = (%v, %v)", got3, ok3)
	}
	if _, ok := (Process{Started: ""}).StartTime(); ok {
		t.Fatal("empty Started should not parse")
	}
	if _, ok := (Process{Started: "synthetic"}).StartTime(); ok {
		t.Fatal("synthetic Started should not parse")
	}
}
