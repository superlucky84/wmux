package daemon

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
)

// Account usage limits (docs/usage-limits/DESIGN.md). They are read only when somebody asks and the last read is old,
// off the request path and off the dispatch loop, and kept in memory only.

const (
	usageMaxAge      = 5 * time.Minute  // the header's poll
	usageFreshMaxAge = 30 * time.Second // a user looking at /usage or `wmux usage`
	usageTimeout     = 45 * time.Second
)

// UsageStatus is a provider's limits as last read. A failed read keeps the last windows with their own read time.
type UsageStatus struct {
	Provider string                  `json:"provider"`
	State    providers.UsageState    `json:"state"`
	Detail   string                  `json:"detail,omitempty"`
	Windows  []providers.LimitWindow `json:"windows,omitempty"`
	ReadAt   *time.Time              `json:"read_at,omitempty"`
	// Refreshing is true while a new read is running.
	Refreshing bool `json:"refreshing,omitempty"`
}

type usageParams struct {
	Fresh bool `json:"fresh"` // accept only a recent read
	Wait  bool `json:"wait"`  // answer after the reads started by this request
}

type usageEntry struct {
	status UsageStatus
	tried  time.Time     // when the last read started
	done   chan struct{} // closed when the running read ends; nil when none runs
}

type usageCache struct {
	mu      sync.Mutex
	entries map[string]*usageEntry
	closed  bool
	wg      sync.WaitGroup
}

// open lets reads start (each Run), and close stops new ones and waits for those running; their context is mainCtx.
func (c *usageCache) open() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = false
}

func (c *usageCache) close() {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	c.wg.Wait()
}

func (d *Daemon) usage(ctx context.Context, p usageParams) []UsageStatus {
	maxAge := usageMaxAge
	if p.Fresh {
		maxAge = usageFreshMaxAge
	}
	var names []string
	var running []chan struct{}
	c := &d.usages
	c.mu.Lock()
	if c.entries == nil {
		c.entries = map[string]*usageEntry{}
	}
	for _, name := range []string{"claude", "codex", "antigravity"} {
		adapter, ok := d.Adapters[name]
		if !ok {
			continue
		}
		names = append(names, name)
		e := c.entries[name]
		if e == nil {
			e = &usageEntry{status: UsageStatus{Provider: name, State: providers.UsagePending}}
			c.entries[name] = e
		}
		if last, ok := adapter.(providers.LastUsageReader); ok {
			e.status = lastUsage(name, last, d.now()) // one small file: always current, nothing to wait for
			continue
		}
		reader, ok := adapter.(providers.UsageReader)
		if !ok {
			e.status.State, e.status.Detail = providers.UsageUnsupported, "아직 가져오지 못합니다 · CLI의 /usage에서 확인해 주세요"
			continue
		}
		if e.done == nil && !c.closed && e.due(d.now(), maxAge) {
			e.tried, e.done = d.now(), make(chan struct{})
			c.wg.Add(1)
			go d.readUsage(e, reader)
		}
		if e.done != nil {
			running = append(running, e.done)
		}
	}
	c.mu.Unlock()
	if p.Wait {
		for _, done := range running {
			select {
			case <-done:
			case <-ctx.Done():
			}
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	list := make([]UsageStatus, 0, len(names))
	for _, name := range names {
		e := c.entries[name]
		s := e.status // Windows and ReadAt are replaced, never changed in place
		s.Refreshing = e.done != nil
		list = append(list, s)
	}
	return list
}

func lastUsage(name string, reader providers.LastUsageReader, now time.Time) UsageStatus {
	windows, at, err := reader.LastUsage(now)
	var known *providers.UsageError
	switch {
	case err == nil:
		return UsageStatus{Provider: name, State: providers.UsageOK, Windows: shortestFirst(windows), ReadAt: &at}
	case errors.As(err, &known):
		return UsageStatus{Provider: name, State: known.State, Detail: known.Detail}
	}
	return UsageStatus{Provider: name, State: providers.UsageFailed, Detail: oneLine(err.Error(), 160)}
}

// due reports whether the entry needs a new read: it is old, or one of its windows has started again since.
func (e *usageEntry) due(now time.Time, maxAge time.Duration) bool {
	age := now.Sub(e.tried)
	if e.tried.IsZero() || age >= maxAge || age < 0 {
		return true
	}
	if age < usageFreshMaxAge {
		return false
	}
	for _, w := range e.status.Windows {
		if w.ResetsAt != nil && w.ResetsAt.After(e.tried) && !w.ResetsAt.After(now) {
			return true
		}
	}
	return false
}

func (d *Daemon) readUsage(e *usageEntry, reader providers.UsageReader) {
	defer d.usages.wg.Done()
	ctx, cancel := context.WithTimeout(d.mainCtx, usageTimeout)
	defer cancel()
	windows, err := reader.Usage(ctx)
	d.usages.mu.Lock()
	defer d.usages.mu.Unlock()
	defer func() {
		close(e.done)
		e.done = nil
	}()
	if err == nil {
		at := d.now()
		windows = shortestFirst(windows)
		e.status.State, e.status.Detail, e.status.Windows, e.status.ReadAt = providers.UsageOK, "", windows, &at
		return
	}
	var known *providers.UsageError
	switch {
	case errors.As(err, &known):
		// The account or the CLI changed: the old numbers are not about it any more.
		e.status.State, e.status.Detail, e.status.Windows, e.status.ReadAt = known.State, known.Detail, nil, nil
	case ctx.Err() != nil:
		e.status.State, e.status.Detail = providers.UsageFailed, "시간 안에 답하지 않았습니다"
	default:
		e.status.State, e.status.Detail = providers.UsageFailed, oneLine(err.Error(), 160)
	}
}

// shortestFirst orders the windows of each group the same way for every provider: 5 hours, weekly, then the rest.
// The groups keep the order the CLI gave.
func shortestFirst(windows []providers.LimitWindow) []providers.LimitWindow {
	groups := map[string]int{}
	for _, w := range windows {
		if _, ok := groups[w.Group]; !ok {
			groups[w.Group] = len(groups)
		}
	}
	rank := func(w providers.LimitWindow) int {
		switch w.Window {
		case providers.WindowFiveHours:
			return 0
		case providers.WindowWeekly:
			return 1
		}
		return 2
	}
	out := slices.Clone(windows)
	slices.SortStableFunc(out, func(a, b providers.LimitWindow) int {
		if a.Group != b.Group {
			return groups[a.Group] - groups[b.Group]
		}
		return rank(a) - rank(b)
	})
	return out
}

func oneLine(s string, limit int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > limit {
		return string(r[:limit-1]) + "…"
	}
	return s
}
