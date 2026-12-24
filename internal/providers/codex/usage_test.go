package codex

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
)

func TestUsageTurnsUsedIntoRemaining(t *testing.T) {
	w := newWorld(t)
	list, err := w.adapter.Usage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Window != providers.WindowFiveHours || list[0].Remaining != 60 ||
		list[1].Window != providers.WindowWeekly || list[1].Remaining != 84 {
		t.Fatalf("windows: %+v", list)
	}
	if list[0].ResetsAt == nil || !list[0].ResetsAt.Equal(time.Unix(1795864896, 0)) {
		t.Fatalf("reset time: %+v", list[0])
	}
}

// An exhausted account is exactly when the numbers matter.
func TestUsageIsReadWhenTheLimitIsGone(t *testing.T) {
	t.Setenv("WMUX_FAKE_LIMITED", "1")
	w := newWorld(t)
	w.adapter.login.Check = func(context.Context) (providers.LoginState, string) { return providers.UsageLimited, "gone" }
	list, err := w.adapter.Usage(context.Background())
	if err != nil || len(list) != 2 || list[0].Remaining != 0 {
		t.Fatalf("%+v %v", list, err)
	}
}

func TestUsageNamesWhyItCannotRead(t *testing.T) {
	for login, want := range map[providers.LoginState]providers.UsageState{
		providers.NotInstalled: providers.UsageNotInstalled, providers.NotLoggedIn: providers.UsageLoggedOut,
	} {
		w := newWorld(t)
		w.adapter.login.Check = func(context.Context) (providers.LoginState, string) { return login, "why" }
		var known *providers.UsageError
		if _, err := w.adapter.Usage(context.Background()); !errors.As(err, &known) || known.State != want {
			t.Errorf("%s: %v", login, err)
		}
	}
}

// A running app-server keeps the login it started with, so the limits come from a new one.
func TestUsageDoesNotUseTheSharedServer(t *testing.T) {
	w := newWorld(t)
	shared, err := w.adapter.server(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("WMUX_FAKE_LIMITED", "1") // what a newly started server sees
	list, err := w.adapter.Usage(context.Background())
	if err != nil || len(list) != 2 || list[0].Remaining != 0 {
		t.Fatalf("%+v %v", list, err)
	}
	if !shared.Alive() {
		t.Fatal("the shared server was closed")
	}
}
