package codex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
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

func limitsLine(at string, id string, used5, used7 float64) string {
	return fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"token_count","info":{"total":1},"rate_limits":{"limit_id":%q,"primary":{"used_percent":%g,"window_minutes":300,"resets_at":1798080000},"secondary":{"used_percent":%g,"window_minutes":10080,"resets_at":1798335240},"plan_type":"plus"}}}`, at, id, used5, used7)
}

// A session's own rollout says what is left of the account it uses, whichever account is signed in now.
func TestSessionUsageIsTheLastAnswerOfTheThread(t *testing.T) {
	w := newWorld(t)
	read := func() []providers.UsageReading {
		t.Helper()
		list, err := w.adapter.SessionUsage([]string{thread, "00000000-0000-4000-8000-000000000000", "not an id"}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	if list := read(); len(list) != 0 {
		t.Fatalf("no answer yet: %+v", list)
	}
	filler := `{"type":"response_item","payload":{"type":"function_call_output","output":"` + strings.Repeat("token_count x", 90_000) + `"}}`
	w.append(limitsLine("2026-12-23T10:00:00Z", "codex", 10, 20), started("t1", "user"),
		limitsLine("2026-12-23T11:00:00.5Z", "codex", 40.5, 45), limitsLine("2026-12-23T11:30:00Z", "codex_other", 99, 99),
		`{"timestamp":"2026-12-23T11:31:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":null}}`, filler, filler, completed("t1", "ok"))
	list := read()
	if len(list) != 1 || list[0].Conversation != thread || len(list[0].Windows) != 2 || list[0].Windows[0].Remaining != 59.5 ||
		list[0].Windows[1].Remaining != 55 || !list[0].At.Equal(time.Date(2026, 12, 23, 11, 0, 0, 5e8, time.UTC)) {
		t.Fatalf("%+v", list)
	}
	w.append(limitsLine("2026-12-23T12:00:00Z", "", 41, 46))
	if list := read(); len(list) != 1 || list[0].Windows[1].Remaining != 54 {
		t.Fatalf("a newer answer: %+v", list)
	}
	f, _ := os.OpenFile(w.rollout, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(limitsLine("2026-12-23T13:00:00Z", "codex", 90, 90)[:60]) // still being written
	f.Close()
	if list := read(); len(list) != 1 || list[0].Windows[1].Remaining != 54 {
		t.Fatalf("a partial line: %+v", list)
	}
	os.WriteFile(w.rollout, []byte(strings.Repeat("x", usageTailMax+usageTailStep)), 0o600)
	if list := read(); len(list) != 0 {
		t.Fatalf("a record without limits: %+v", list)
	}
}
