package daemon

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
)

var usageAt = time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)

// reading is a weekly limit of a session: read ago, what was left, and when it starts again from now.
func reading(name string, ago time.Duration, remaining float64, resets time.Duration) usageReading {
	at := usageAt.Add(resets)
	return usageReading{UsageReading: providers.UsageReading{Conversation: name, At: usageAt.Add(-ago),
		Windows: []providers.LimitWindow{{Window: providers.WindowWeekly, Remaining: remaining, ResetsAt: &at}}},
		session: &UsageSession{SessionID: name, Alias: name}}
}

func (r usageReading) five(remaining float64, resets time.Duration) usageReading {
	at := usageAt.Add(resets)
	r.Windows = append(slices.Clone(r.Windows), providers.LimitWindow{Window: providers.WindowFiveHours, Remaining: remaining, ResetsAt: &at})
	return r
}

func (r usageReading) login() usageReading          { r.signedIn, r.session = true, nil; return r }
func (r usageReading) in(place string) usageReading { r.Place = place; return r }

// show writes accounts as "A,B weekly/5h", with * for the signed-in one.
func show(accounts []*usageAccount) string {
	var out []string
	for _, a := range accounts {
		var names []string
		for _, r := range a.readings {
			if r.signedIn {
				names = append(names, "*")
			} else {
				names = append(names, r.Conversation)
			}
		}
		slices.Sort(names)
		var left []string
		for _, w := range shortestFirst(a.windows) {
			left = append(left, fmt.Sprint(w.Remaining))
		}
		out = append(out, strings.Join(names, ",")+" "+strings.Join(left, "/"))
	}
	slices.Sort(out)
	return strings.Join(out, " | ")
}

func TestReadingsAreGroupedByAccount(t *testing.T) {
	day := 24 * time.Hour
	for name, c := range map[string]struct {
		readings []usageReading
		want     string
	}{
		"one account, the quiet session follows": {[]usageReading{
			reading("A", time.Minute, 50, 3*day), reading("B", 5*time.Hour, 80, 3*day+time.Minute)}, "A,B 50"},
		"a late report of an old number": {[]usageReading{
			reading("A", 5*time.Minute, 50, 3*day), reading("B", 0, 80, 3*day)}, "A,B 50"},
		"a raised limit counts after a while": {[]usageReading{
			reading("A", time.Hour, 50, 3*day), reading("B", 0, 80, 3*day)}, "A,B 80"},
		"two accounts side by side": {[]usageReading{
			reading("A", time.Minute, 50, 3*day), reading("B", 2*time.Minute, 10, 5*day), reading("C", 3*time.Hour, 60, 3*day)}, "A,C 50 | B 10"},
		"the login is one of them": {[]usageReading{
			reading("", 0, 50, 3*day).login(), reading("A", time.Hour, 55, 3*day), reading("B", time.Hour, 10, 5*day)}, "*,A 50 | B 10"},
		// The window running now started after B's answer: it may be B's own account, started early by the service.
		"an early reset is not a second account": {[]usageReading{
			reading("A", 0, 55, 7*day-time.Hour), reading("B", 5*day, 99, day)}, "A 55"},
		"an old session of another account": {[]usageReading{
			reading("A", 0, 55, 2*day), reading("B", 3*day, 40, day)}, "A 55 | B 40"},
		"an ended window says nothing": {[]usageReading{
			reading("A", 0, 55, 2*day), reading("B", 3*day, 40, -time.Hour)}, "A 55"},
		"only ended windows": {[]usageReading{
			reading("A", 2*day, 55, -time.Hour), reading("B", 3*day, 40, -day)}, "A 55"},
		"nothing used on either": {[]usageReading{
			reading("A", 0, 100, 7*day), reading("B", time.Hour, 100, 7*day-time.Hour)}, "A,B 100"},
		"the first use came in between": {[]usageReading{
			reading("A", 0, 99, 7*day-time.Minute), reading("", 4*time.Minute, 100, 7*day-4*time.Minute).login()}, "*,A 99"},
		"an unused account beside a used one": {[]usageReading{
			reading("A", 0, 30, 2*day), reading("", 4*time.Minute, 100, 7*day).login()}, "* 100 | A 30"},
		"unused long ago, used now": {[]usageReading{
			reading("A", 0, 30, 2*day), reading("B", 3*time.Hour, 100, 7*day)}, "A 30"},
		"the weekly time decides, not the 5 hours": {[]usageReading{
			reading("A", 0, 50, 3*day).five(90, 4*time.Hour), reading("B", 2*time.Hour, 60, 3*day).five(20, -time.Minute)}, "A,B 90/50"},
		"the later 5-hour window": {[]usageReading{
			reading("A", 0, 50, 3*day), reading("B", 2*time.Minute, 60, 3*day).five(20, time.Hour)}, "A,B 20/50"},
		"two config directories": {[]usageReading{
			reading("A", 0, 50, 3*day).in("/c"), reading("B", 0, 50, 3*day).in("/work")}, "A 50 | B 50"},
		"nothing": {nil, ""},
	} {
		if got := show(accountsOf(c.readings, usageAt)); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// Whatever order the readings come in: no session in two accounts, and no two different running weekly limits in one.
func TestGroupingNeverMixesAccounts(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	for round := 0; round < 3000; round++ {
		// Two accounts with their own week; sessions answer at random times, and use only grows.
		resets := []time.Duration{time.Duration(1+random.Intn(100)) * time.Hour, time.Duration(110+random.Intn(50)) * time.Hour}
		owner := map[string]int{}
		var list []usageReading
		for i := 0; i < 1+random.Intn(6); i++ {
			name, account := fmt.Sprint("s", i), random.Intn(2)
			ago := time.Duration(random.Intn(int((7*24*time.Hour-resets[account])/time.Minute))) * time.Minute
			started := 7*24*time.Hour - resets[account]
			left := 100 - 90*float64(started-ago)/float64(started)
			owner[name] = account
			list = append(list, reading(name, ago, left, resets[account]))
		}
		accounts := accountsOf(list, usageAt)
		seen := map[string]bool{}
		for _, a := range accounts {
			for _, r := range a.readings {
				if seen[r.Conversation] {
					t.Fatalf("round %d: %s twice in %s", round, r.Conversation, show(accounts))
				}
				seen[r.Conversation] = true
				if owner[r.Conversation] != owner[a.readings[0].Conversation] {
					t.Fatalf("round %d: mixed %s", round, show(accounts))
				}
			}
		}
		if len(accounts) == 0 || len(accounts) > 2 {
			t.Fatalf("round %d: %d accounts: %s", round, len(accounts), show(accounts))
		}
	}
}

func TestAccountsKeepTheirPlace(t *testing.T) {
	order := func(accounts []UsageAccount) string {
		var out []string
		for _, a := range accounts {
			name := "*"
			if !a.SignedIn {
				name = "outside"
				if len(a.Sessions) > 0 {
					name = a.Sessions[0].Alias
				}
			}
			out = append(out, name)
		}
		return strings.Join(out, " ")
	}
	day := 24 * time.Hour
	a, b, login := reading("A", 0, 50, 3*day), reading("B", time.Minute, 50, 5*day), reading("", 2*time.Minute, 50, 6*day).login()
	a.session.order, b.session.order = 1, 2
	outside := reading("x", 3*time.Minute, 50, 4*day)
	outside.session = nil
	if got := order(usageAccounts(accountsOf([]usageReading{a, b, login, outside}, usageAt), usageAt)); got != "* A B outside" {
		t.Fatal(got)
	}
	b.At, a.At = a.At, b.At // the other one answered last
	outside.At = usageAt.Add(-readingHolds)
	if got := order(usageAccounts(accountsOf([]usageReading{a, b, login, outside}, usageAt), usageAt)); got != "* A B" {
		t.Fatal(got)
	}
	if got := order(usageAccounts(accountsOf([]usageReading{outside}, usageAt), usageAt)); got != "outside" {
		t.Fatal(got)
	}
}

func TestAmbiguousUsageDoesNotChangeEitherAccount(t *testing.T) {
	day := 24 * time.Hour
	a := reading("A", 0, 80, day)
	b := reading("B", 0, 10, day+16*time.Minute)
	c := reading("C", 0, 12, day+8*time.Minute)
	for _, list := range [][]usageReading{{a, b, c}, {b, a, c}, {c, a, b}, {a, c, b}, {b, c, a}, {c, b, a}} {
		if got := show(accountsOf(list, usageAt)); got != "A 80 | B 10" {
			t.Errorf("ambiguous session assigned: %s", got)
		}
	}
	if got := show(accountsOf([]usageReading{a, b, c.login()}, usageAt)); got != "* 12 | A 80 | B 10" {
		t.Errorf("lost independent login reading: %s", got)
	}
}

func TestUsageKeepsEachWindowReadTime(t *testing.T) {
	day := 24 * time.Hour
	a := reading("A", 0, 80, day)
	b := reading("B", time.Hour, 90, day).five(5, time.Hour)
	for _, old := range []usageReading{b, reading("B", time.Minute, 60, day).five(5, time.Hour)} {
		accounts := usageAccounts(accountsOf([]usageReading{a, old}, usageAt), usageAt)
		if len(accounts) != 1 || len(accounts[0].Windows) != 2 {
			t.Fatalf("%+v", accounts)
		}
		five, week := accounts[0].Windows[0], accounts[0].Windows[1]
		if !five.ReadAt.Equal(old.At) || five.Remaining != 5 || (week.Remaining == 80 && !week.ReadAt.Equal(a.At)) || (week.Remaining == 60 && !week.ReadAt.Equal(old.At)) {
			t.Fatalf("wrong time on merged windows: %+v", accounts)
		}
	}
	if !a.Windows[0].ReadAt.IsZero() {
		t.Fatal("mutated cached provider data")
	}
}
