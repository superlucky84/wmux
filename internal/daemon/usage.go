package daemon

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers"
)

// Account usage limits (docs/usage-limits/DESIGN.md). They are read only when somebody asks and the last read is old,
// off the request path and off the dispatch loop, and kept in memory only.

const (
	usageMaxAge      = 5 * time.Minute  // the header's poll
	usageFreshMaxAge = 30 * time.Second // a user looking at /usage or `wmux usage`
	usageTimeout     = 45 * time.Second
)

// UsageStatus is what is known about a provider's limits, by account. State and Detail are about the way the limits are
// read; a failed read keeps the accounts as last read.
type UsageStatus struct {
	Provider string               `json:"provider"`
	State    providers.UsageState `json:"state"`
	Detail   string               `json:"detail,omitempty"`
	Accounts []UsageAccount       `json:"accounts,omitempty"`
	// Unclear are sessions whose account is not known yet: no answer so far, or only an old one.
	Unclear []UsageSession `json:"unclear_sessions,omitempty"`
	// SessionHint says how to turn on the limits of each session when they are off.
	SessionHint string `json:"session_hint,omitempty"`
	// Refreshing is true while a new read is running.
	Refreshing bool `json:"refreshing,omitempty"`
}

// UsageAccount is one account of a service. The CLIs do not name it, so it is known by its sessions.
type UsageAccount struct {
	SignedIn bool                    `json:"signed_in,omitempty"` // the CLI's login now
	Sessions []UsageSession          `json:"sessions,omitempty"`
	Windows  []providers.LimitWindow `json:"windows"`
	ReadAt   time.Time               `json:"read_at"`
}

// UsageSession is a tower session with the model group it uses.
type UsageSession struct {
	ControllerID string `json:"controller_id"`
	Tower        string `json:"tower"`
	SessionID    string `json:"session_id"`
	Alias        string `json:"alias"`
	Group        string `json:"group,omitempty"`
	order        int
}

type usageParams struct {
	Fresh bool `json:"fresh"` // accept only a recent read
	Wait  bool `json:"wait"`  // answer after the reads started by this request
}

type usageEntry struct {
	state   providers.UsageState
	detail  string
	windows []providers.LimitWindow // of the signed-in account
	readAt  time.Time
	tried   time.Time     // when the last read started
	done    chan struct{} // closed when the running read ends; nil when none runs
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

func (d *Daemon) usage(ctx context.Context, p usageParams) ([]UsageStatus, error) {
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
		reader, ok := adapter.(providers.UsageReader)
		if !ok {
			continue
		}
		e := c.entries[name]
		if e == nil {
			e = &usageEntry{state: providers.UsagePending}
			c.entries[name] = e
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
	members, err := d.svc.ActiveMembers(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]UsageStatus, 0, len(names))
	for _, name := range names {
		list = append(list, d.usageOf(name, members))
	}
	return list, nil
}

// usageOf puts the signed-in account and the sessions of a provider together. What sessions left behind is in small
// local reads, so it is looked at on every request.
func (d *Daemon) usageOf(name string, members []controller.Member) UsageStatus {
	now := d.now()
	s := UsageStatus{Provider: name, State: providers.UsageUnsupported, Detail: "CLI의 /usage에서 확인해 주세요"}
	var readings []usageReading
	d.usages.mu.Lock()
	e := d.usages.entries[name]
	if e != nil {
		s.State, s.Detail, s.Refreshing = e.state, e.detail, e.done != nil
		if len(e.windows) > 0 { // replaced by a read, never changed in place
			readings = append(readings, usageReading{UsageReading: providers.UsageReading{Windows: e.windows, At: e.readAt}, signedIn: true})
		}
	}
	d.usages.mu.Unlock()
	sessions := map[string]*UsageSession{}
	var conversations []string
	var all []UsageSession
	for i, m := range members {
		if m.Provider != name {
			continue
		}
		u := UsageSession{ControllerID: m.ControllerID, Tower: m.Tower, SessionID: m.Ref.SessionID, Alias: m.Alias, order: i}
		all = append(all, u)
		if id := m.Binding.NativeConversationID; id != "" {
			sessions[id] = &u
			conversations = append(conversations, id)
		}
	}
	if reader, ok := d.Adapters[name].(providers.SessionUsageReader); ok {
		found, err := reader.SessionUsage(conversations, now)
		var known *providers.UsageError
		switch {
		case err == nil && e == nil:
			s.State, s.Detail = providers.UsageOK, ""
		case err == nil:
		case e != nil: // the signed-in account is known without the sessions
			if errors.As(err, &known) && known.State == providers.UsageOff {
				s.SessionHint = known.Detail
			}
		case errors.As(err, &known):
			s.State, s.Detail = known.State, known.Detail
		default:
			s.State, s.Detail = providers.UsageFailed, oneLine(err.Error(), 160)
		}
		for _, r := range found {
			if r.At.After(now) {
				r.At = now
			}
			u := sessions[r.Conversation]
			if u != nil {
				u.Group = r.Group
			}
			readings = append(readings, usageReading{UsageReading: r, session: u})
		}
	}
	s.Accounts = usageAccounts(accountsOf(readings, now), now)
	for _, u := range all {
		if !slices.ContainsFunc(s.Accounts, func(a UsageAccount) bool {
			return slices.ContainsFunc(a.Sessions, func(x UsageSession) bool { return x.SessionID == u.SessionID })
		}) {
			s.Unclear = append(s.Unclear, u)
		}
	}
	return s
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
	for _, w := range e.windows {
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
		e.state, e.detail, e.windows, e.readAt = providers.UsageOK, "", windows, d.now()
		return
	}
	var known *providers.UsageError
	switch {
	case errors.As(err, &known):
		// The account or the CLI changed: the old numbers are not about it any more.
		e.state, e.detail, e.windows = known.State, known.Detail, nil
	case ctx.Err() != nil:
		e.state, e.detail = providers.UsageFailed, "시간 안에 답하지 않았습니다"
	default:
		e.state, e.detail = providers.UsageFailed, oneLine(err.Error(), 160)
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
