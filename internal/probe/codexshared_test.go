package probe

import (
	"context"
	"testing"
)

func TestStatusBindingRequiresOneExplicitSessionField(t *testing.T) {
	a := "01a1a6f4-12b8-7890-967b-a0f8d9e01b6e"
	b := "01a1a6f4-12b8-7890-967b-a0f8d9e01b6f"
	for _, screen := range []string{
		"  Account workspace: " + b + "\n  Session:             " + a + "\n  Context: 3%",
		"Session: " + a + "\n",
	} {
		if got, err := statusThreadID(screen); err != nil || got != a {
			t.Fatalf("explicit session field not read: %q %v", got, err)
		}
	}
	for _, screen := range []string{
		"cwd: /same/project\n" + a,
		"Session: not-a-uuid",
		"User prompt says Session: " + a,
		"Session: " + a + "\nSession: " + b,
		"Session: " + a + " extra-unparsed-data",
	} {
		if got, err := statusThreadID(screen); err == nil || got != "" {
			t.Fatalf("ambiguous or unsupported status bound a thread: %q", screen)
		}
	}
}

func TestSharedProbeMissingProjectCannotReachDaemonOrModel(t *testing.T) {
	report := CodexShared(context.Background(), CodexLiveOptions{Project: t.TempDir() + "/missing"})
	if report.ErrorClass != "project_directory_missing" || report.ModelCalls != 0 || len(report.Bindings) != 0 {
		t.Fatalf("invalid fixture started work: %+v", report)
	}
}

func TestPaneReuseInvalidatesBinding(t *testing.T) {
	original := FixtureBinding{PaneID: "%1", PID: 1234, ProcessStarted: "original"}
	for _, changed := range []FixtureBinding{
		{PaneID: "%2", PID: 1234, ProcessStarted: "original"},
		{PaneID: "%1", PID: 4567, ProcessStarted: "original"},
		{PaneID: "%1", PID: 1234, ProcessStarted: "reused"},
	} {
		if samePane(original, changed) {
			t.Fatal("changed fixture process was treated as the original")
		}
	}
}
