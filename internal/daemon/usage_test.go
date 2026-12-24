package daemon

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/fake"
)

// usageStub is an adapter whose reads the test answers one by one.
type usageStub struct {
	*fake.Provider
	mu    sync.Mutex
	reads int
	read  func(ctx context.Context, n int) ([]providers.LimitWindow, error)
}

func (s *usageStub) Usage(ctx context.Context) ([]providers.LimitWindow, error) {
	s.mu.Lock()
	s.reads++
	n, read := s.reads, s.read
	s.mu.Unlock()
	return read(ctx, n)
}

func (s *usageStub) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads
}

type testClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *testClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.at }
func (c *testClock) add(d time.Duration) {
	c.mu.Lock()
	c.at = c.at.Add(d)
	c.mu.Unlock()
}

func startUsage(t *testing.T, stub *usageStub) (*running, *testClock, func(fresh, wait bool) UsageStatus) {
	t.Helper()
	clock := &testClock{at: time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)}
	r := start(t, shortHome(t), fake.New(), func(d *Daemon) {
		d.Adapters["codex"] = stub
		d.Now = clock.now
	})
	client, _ := dial(t, r.d.Home)
	return r, clock, func(fresh, wait bool) UsageStatus {
		t.Helper()
		var list []UsageStatus
		if err := call(t, client, "usage.get", map[string]any{"fresh": fresh, "wait": wait}, &list); err != nil {
			t.Fatal(err)
		}
		if len(list) != 1 || list[0].Provider != "codex" {
			t.Fatalf("providers: %+v", list)
		}
		return list[0]
	}
}

func fiveHours(remaining float64, resets time.Time) []providers.LimitWindow {
	return []providers.LimitWindow{{Window: providers.WindowWeekly, Remaining: 90},
		{Window: providers.WindowFiveHours, Remaining: remaining, ResetsAt: &resets}}
}

func TestUsageIsReadOnlyWhenAskedAndOld(t *testing.T) {
	reset := time.Date(2026, 12, 24, 1, 3, 0, 0, time.UTC)
	stub := &usageStub{Provider: fake.New(), read: func(_ context.Context, n int) ([]providers.LimitWindow, error) {
		if n == 1 {
			return fiveHours(40, reset), nil
		}
		return fiveHours(100, reset.Add(5*time.Hour)), nil
	}}
	_, clock, get := startUsage(t, stub)
	time.Sleep(100 * time.Millisecond) // several daemon passes
	if n := stub.count(); n != 0 {
		t.Fatalf("read %d times though nobody asked", n)
	}
	s := get(false, true)
	if s.State != providers.UsageOK || len(s.Windows) != 2 || s.Windows[0].Window != providers.WindowFiveHours || s.Windows[0].Remaining != 40 || s.ReadAt == nil {
		t.Fatalf("first read: %+v", s)
	}
	get(false, true)
	clock.add(time.Minute)
	get(false, true)
	if n := stub.count(); n != 1 {
		t.Fatalf("read %d times within the cache time", n)
	}
	clock.add(3 * time.Minute) // 01:04: the 5-hour window started again at 01:03
	if s := get(false, true); s.Windows[0].Remaining != 100 || stub.count() != 2 {
		t.Fatalf("a window that started again was not read again: %+v (%d reads)", s, stub.count())
	}
	clock.add(time.Minute)
	get(true, true) // the user looks: a minute is too old
	if n := stub.count(); n != 3 {
		t.Fatalf("a fresh request made %d reads", n)
	}
	get(true, true)
	if n := stub.count(); n != 3 {
		t.Fatalf("asking again at once made another read (%d)", n)
	}
	clock.add(usageMaxAge)
	get(false, true)
	if n := stub.count(); n != 4 {
		t.Fatalf("an old reading was not refreshed (%d)", n)
	}
}

func TestUsageKeepsTheLastNumbersWhenAReadFails(t *testing.T) {
	far := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	stub := &usageStub{Provider: fake.New(), read: func(_ context.Context, n int) ([]providers.LimitWindow, error) {
		switch n {
		case 1:
			return fiveHours(40, far), nil
		case 2:
			return nil, errors.New("network\ndown")
		}
		return nil, &providers.UsageError{State: providers.UsageLoggedOut, Detail: "log in"}
	}}
	_, clock, get := startUsage(t, stub)
	first := get(false, true)
	clock.add(usageMaxAge)
	s := get(false, true)
	if s.State != providers.UsageFailed || s.Detail != "network down" || len(s.Windows) != 2 || !s.ReadAt.Equal(*first.ReadAt) {
		t.Fatalf("failed read: %+v", s)
	}
	clock.add(usageMaxAge)
	if s := get(false, true); s.State != providers.UsageLoggedOut || s.Windows != nil || s.ReadAt != nil {
		t.Fatalf("numbers of an account that is gone: %+v", s)
	}
}

// A CLI that hangs must not hold the request, other requests, or the daemon's shutdown.
func TestSlowUsageReadHoldsNothing(t *testing.T) {
	started := make(chan struct{}, 1)
	stub := &usageStub{Provider: fake.New(), read: func(ctx context.Context, _ int) ([]providers.LimitWindow, error) {
		started <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	r, _, get := startUsage(t, stub)
	at := time.Now()
	s := get(false, false)
	if s.State != providers.UsagePending || !s.Refreshing || time.Since(at) > 2*time.Second {
		t.Fatalf("status %+v after %s", s, time.Since(at))
	}
	<-started
	if get(true, false); stub.count() != 1 {
		t.Fatalf("a second read started while one runs (%d)", stub.count())
	}
	client, _ := dial(t, r.d.Home)
	if err := call(t, client, "snapshot", struct{}{}, nil); err != nil {
		t.Fatal(err)
	}
	at = time.Now()
	r.stop()
	if d := time.Since(at); d > 3*time.Second {
		t.Fatalf("shutdown took %s", d)
	}
}

type lastStub struct {
	*fake.Provider
	windows []providers.LimitWindow
	err     error
}

func (s *lastStub) LastUsage(now time.Time) ([]providers.LimitWindow, time.Time, error) {
	return s.windows, now.Add(-time.Minute), s.err
}

// What a CLI hands over by itself is always the current file, with the time it was handed over.
func TestLastUsageIsNotCached(t *testing.T) {
	stub := &lastStub{Provider: fake.New(), err: &providers.UsageError{State: providers.UsageOff, Detail: "how"}}
	clock := &testClock{at: time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)}
	r := start(t, shortHome(t), fake.New(), func(d *Daemon) {
		d.Adapters["claude"] = stub
		d.Now = clock.now
	})
	get := func() UsageStatus { return r.d.usage(context.Background(), usageParams{})[0] }
	if s := get(); s.Provider != "claude" || s.State != providers.UsageOff || s.Detail != "how" || s.ReadAt != nil {
		t.Fatalf("off: %+v", s)
	}
	stub.err, stub.windows = nil, fiveHours(40, clock.now().Add(time.Hour))
	if s := get(); s.State != providers.UsageOK || s.Refreshing || s.Windows[0].Remaining != 40 || !s.ReadAt.Equal(clock.now().Add(-time.Minute)) {
		t.Fatalf("handed over: %+v", s)
	}
	stub.err = errors.New("broken\nfile")
	if s := get(); s.State != providers.UsageFailed || s.Detail != "broken file" || s.Windows != nil {
		t.Fatalf("broken: %+v", s)
	}
}
