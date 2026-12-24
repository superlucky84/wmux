package daemon

import (
	"cmp"
	"slices"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
)

// Readings of one service are put together by account (docs/usage-limits/DESIGN.md, section 4). No CLI names the
// account, but a limit that is in use has its own reset time, and that time is the same in every session of the account.

const (
	// Two reset times of one window differ by less than this; two windows of an account are hours apart.
	sameReset = 10 * time.Minute
	// Within this time a lower number is not news: use only grows inside a window. Later it is (a raised limit).
	readingHolds = 30 * time.Minute
)

// usageReading is a reading with the sessions it came from: the signed-in account when signedIn is set.
type usageReading struct {
	providers.UsageReading
	signedIn bool
	session  *UsageSession // nil for the signed-in account and for a conversation outside the towers
}

type usageAccount struct {
	readings []usageReading // newest first
	windows  []providers.LimitWindow
}

type sameness int

const (
	unknownAccount sameness = iota
	sameAccount
	otherAccount
)

// accountsOf groups readings. A reading that fits no account for certain is left out: a number under the wrong account
// is worse than none.
func accountsOf(readings []usageReading, now time.Time) (accounts []*usageAccount) {
	list := slices.Clone(readings)
	slices.SortStableFunc(list, func(a, b usageReading) int { return b.At.Compare(a.At) })
	add := func(r usageReading) {
		a := &usageAccount{readings: []usageReading{r}}
		a.windows = mergeWindows(a.readings, now)
		accounts = append(accounts, a)
	}
	var separateLogin *usageReading
	for _, r := range list {
		// Check before grouping: the ambiguous reading might be the newest,
		// in which case it would otherwise join its two neighbours together.
		if ambiguousReset(r, list, now) {
			if r.signedIn {
				separateLogin = &r
			}
			continue
		}
		var home *usageAccount
		matches := 0
		doubt := !r.running(now)
		for _, a := range accounts {
			switch a.match(r, now) {
			case sameAccount:
				matches++
				home = a
			case unknownAccount:
				doubt = true
			}
		}
		switch {
		case matches > 1:
			// A reset time can be within tolerance of two separate accounts.
			// Keep a direct login reading independent and leave sessions unclear.
			if r.signedIn {
				add(r)
			}
		case matches == 1:
			home.readings = append(home.readings, r)
			home.windows = mergeWindows(home.readings, now)
		case !doubt || r.signedIn: // the signed-in account was asked itself, so its numbers stand
			add(r)
		}
	}
	if separateLogin != nil {
		add(*separateLogin)
	}
	if len(accounts) == 0 && len(list) > 0 && !list[0].running(now) {
		add(list[0])
	}
	return accounts
}

// Near is not transitive. If both ends of a reset's neighbourhood cannot
// belong together, the middle reading cannot identify either account.
func ambiguousReset(r usageReading, list []usageReading, now time.Time) bool {
	for _, weekly := range []bool{true, false} {
		for _, w := range r.Windows {
			if (w.Window == providers.WindowWeekly) != weekly || w.Remaining == 100 || w.ResetsAt == nil || !isRunning(w, now) {
				continue
			}
			first, last := *w.ResetsAt, *w.ResetsAt
			for _, other := range list {
				if r.Place != "" && other.Place != "" && r.Place != other.Place {
					continue
				}
				for _, x := range other.Windows {
					if x.Group != w.Group || x.Window != w.Window || x.Remaining == 100 || x.ResetsAt == nil || !isRunning(x, now) || !near(*w.ResetsAt, *x.ResetsAt) {
						continue
					}
					if x.ResetsAt.Before(first) {
						first = *x.ResetsAt
					}
					if x.ResetsAt.After(last) {
						last = *x.ResetsAt
					}
				}
			}
			return !near(first, last)
		}
	}
	return false
}

func (r usageReading) running(now time.Time) bool {
	return slices.ContainsFunc(r.Windows, func(w providers.LimitWindow) bool { return isRunning(w, now) })
}

func isRunning(w providers.LimitWindow, now time.Time) bool {
	return w.ResetsAt == nil || w.ResetsAt.After(now)
}

// match compares an older reading with the account's windows, the weekly ones first: they stay the same for days.
func (a *usageAccount) match(r usageReading, now time.Time) sameness {
	newest := a.readings[0]
	if r.Place != newest.Place && r.Place != "" && newest.Place != "" {
		return otherAccount
	}
	gap := newest.At.Sub(r.At)
	result, compared := sameAccount, false
	for _, weekly := range []bool{true, false} {
		for _, x := range r.Windows {
			if (x.Window == providers.WindowWeekly) != weekly || !isRunning(x, now) {
				continue
			}
			i := slices.IndexFunc(a.windows, func(y providers.LimitWindow) bool { return y.Group == x.Group && y.Window == x.Window })
			if i < 0 || !isRunning(a.windows[i], now) {
				continue
			}
			y := a.windows[i]
			compared = true
			switch xUsed, yUsed := x.Remaining < 100, y.Remaining < 100; {
			case !xUsed && !yUsed: // an unused window moves with the clock and tells nothing
			case xUsed && yUsed && x.ResetsAt != nil && y.ResetsAt != nil && near(*x.ResetsAt, *y.ResetsAt):
				return sameAccount
			case xUsed && gap < readingHolds:
				return otherAccount
			case xUsed && yUsed && y.ResetsAt != nil && windowStart(y).Before(r.At):
				return otherAccount // both windows were running at the same time
			case !xUsed && gap < readingHolds && y.Remaining >= 95: // its first use came in between
			case !xUsed && gap < readingHolds:
				return otherAccount
			default:
				// The newer window may be the older one started early by the service, or another account.
				result = unknownAccount
			}
		}
	}
	if !compared {
		return unknownAccount
	}
	return result
}

func near(a, b time.Time) bool { d := a.Sub(b); return d < sameReset && d > -sameReset }

func windowStart(w providers.LimitWindow) time.Time {
	length := 7 * 24 * time.Hour
	if w.Window == providers.WindowFiveHours {
		length = 5 * time.Hour
	}
	return w.ResetsAt.Add(-length)
}

// mergeWindows takes each window from the reading that knows best. Every session tells what its own last answer said,
// so the newest one can still be behind another: the later window, then the higher use, wins among recent readings.
func mergeWindows(readings []usageReading, now time.Time) []providers.LimitWindow {
	var out []providers.LimitWindow
	for _, r := range readings {
		recent := readings[0].At.Sub(r.At) < readingHolds
		for _, w := range r.Windows {
			w.ReadAt = r.At
			i := slices.IndexFunc(out, func(o providers.LimitWindow) bool { return o.Group == w.Group && o.Window == w.Window })
			switch {
			case i < 0:
				if isRunning(w, now) || len(readings) == 1 {
					out = append(out, w)
				}
			case !recent || !isRunning(w, now):
			case w.Remaining < 100 && w.ResetsAt != nil && out[i].ResetsAt != nil && !near(*w.ResetsAt, *out[i].ResetsAt):
				if out[i].Remaining < 100 && w.ResetsAt.After(*out[i].ResetsAt) {
					out[i] = w
				}
			case w.Remaining < out[i].Remaining:
				out[i] = w
			}
		}
	}
	return out
}

// usageAccounts turns the accounts into what is shown. Accounts keep their place while readings come in: the signed-in one
// first, then by their first session.
func usageAccounts(accounts []*usageAccount, now time.Time) []UsageAccount {
	type placed struct {
		UsageAccount
		first int
	}
	var list []placed
	for _, a := range accounts {
		p := placed{UsageAccount{Windows: shortestFirst(a.windows), ReadAt: a.readings[0].At}, 1 << 30}
		for _, r := range a.readings {
			p.SignedIn = p.SignedIn || r.signedIn
			if r.session != nil {
				p.Sessions = append(p.Sessions, *r.session)
				p.first = min(p.first, r.session.order)
			}
		}
		slices.SortFunc(p.Sessions, func(a, b UsageSession) int { return cmp.Compare(a.order, b.order) })
		list = append(list, p)
	}
	slices.SortStableFunc(list, func(a, b placed) int {
		if a.SignedIn != b.SignedIn {
			if a.SignedIn {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.first, b.first)
	})
	var out []UsageAccount
	for i, p := range list {
		// Sessions outside the towers matter only while they are in use, or when there is nothing else.
		if !p.SignedIn && len(p.Sessions) == 0 && now.Sub(p.ReadAt) >= readingHolds && (len(list) > 1 || i > 0) {
			continue
		}
		out = append(out, p.UsageAccount)
	}
	return out
}
