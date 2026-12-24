package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
)

var usageNow = time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)

// statusInput is a status line input with the fields wmux must leave alone.
func statusInput(folder string, used5 float64, reset5 time.Time, used7 float64, reset7 time.Time) []byte {
	return []byte(fmt.Sprintf(`{"session_id":"secret-session","transcript_path":"/secret/t.jsonl","model":{"display_name":"Opus"},
		"workspace":{"project_dir":%q},"cost":{"total_cost_usd":1.5},
		"rate_limits":{"five_hour":{"used_percentage":%g,"resets_at":%d},"seven_day":{"used_percentage":%g,"resets_at":%d}}}`,
		folder, used5, reset5.Unix(), used7, reset7.Unix()))
}

func reportOf(t *testing.T, input []byte, dir string, now time.Time) ReportedAccount {
	t.Helper()
	r, err := ParseStatusLine(input, dir, now)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// usageAdapterWith writes the report as the status line command does and returns an adapter that reads it.
func usageAdapterWith(t *testing.T, r UsageReport) *Adapter {
	t.Helper()
	a := &Adapter{Root: t.TempDir(), UsageFile: UsageFile(t.TempDir()), Binary: os.Args[0]}
	data, _ := json.Marshal(r)
	if err := os.WriteFile(a.UsageFile, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestStatusLineInputKeepsOnlyTheLimits(t *testing.T) {
	r := reportOf(t, statusInput("/work/wmux", 42.5, usageNow.Add(time.Hour), 7, usageNow.Add(72*time.Hour)), "/c", usageNow)
	data, _ := json.Marshal(UsageReport{}.Merge(r, usageNow))
	for _, secret := range []string{"secret", "Opus", "cost", "/work"} {
		if strings.Contains(string(data), secret) {
			t.Errorf("the report keeps %q: %s", secret, data)
		}
	}
	list, at, err := usageAdapterWith(t, UsageReport{}.Merge(r, usageNow)).LastUsage(usageNow)
	if err != nil || len(list) != 2 || list[0].Window != "5h" || list[0].Remaining != 57.5 || list[1].Remaining != 93 || list[0].Group != "" ||
		!list[0].ResetsAt.Equal(usageNow.Add(time.Hour)) || !at.Equal(usageNow) {
		t.Fatalf("%+v %v %v", list, at, err)
	}
	for _, input := range []string{`{}`, `{"rate_limits":null}`, `{"rate_limits":{"five_hour":{"used_percentage":null}}}`} {
		if r := reportOf(t, []byte(input), "/c", usageNow); len(r.Windows) != 0 {
			t.Errorf("%s gave %+v", input, r)
		}
	}
	if _, err := ParseStatusLine([]byte("not json"), "/c", usageNow); err == nil || strings.Contains(err.Error(), "not json") {
		t.Fatalf("broken input: %v", err)
	}
}

func TestQuietSessionDoesNotPutAnOldNumberBack(t *testing.T) {
	reset5, reset7 := usageNow.Add(time.Hour), usageNow.Add(72*time.Hour)
	used := func(r UsageReport) string {
		var s []string
		for _, a := range r.Accounts {
			for _, w := range a.Windows {
				s = append(s, fmt.Sprint(w.Used))
			}
			s = append(s, "/")
		}
		return strings.Join(s, " ")
	}
	r := UsageReport{}.Merge(reportOf(t, statusInput("/a", 60, reset5, 30, reset7), "/c", usageNow), usageNow)
	later := usageNow.Add(time.Minute)
	r = r.Merge(reportOf(t, statusInput("/old", 20, reset5.Add(time.Second), 10, reset7), "/c", later), later)
	if used(r) != "60 30 /" || r.Accounts[0].Folder != "a" || !r.Accounts[0].at().Equal(usageNow) {
		t.Fatalf("an old session changed the report: %+v", r)
	}
	r = r.Merge(reportOf(t, statusInput("/a", 61, reset5, 30, reset7), "/c", later), later)
	if used(r) != "61 30 /" {
		t.Fatalf("a newer answer was lost: %+v", r)
	}
	// The 5-hour window starts again: a lower number is right.
	next := reset5.Add(time.Minute)
	r = r.Merge(reportOf(t, statusInput("/a", 1, reset5.Add(5*time.Hour), 31, reset7), "/c", next), next)
	if used(r) != "1 31 /" {
		t.Fatalf("the new window: %+v", r)
	}
	// Nobody answered for a while: the limit may have been raised, so the lower number counts.
	idle := next.Add(reportHolds)
	r = r.Merge(reportOf(t, statusInput("/a", 0, reset5.Add(5*time.Hour), 5, reset7), "/c", idle), idle)
	if used(r) != "0 5 /" {
		t.Fatalf("after a quiet time: %+v", r)
	}
}

func TestAccountsAreNotMixed(t *testing.T) {
	first := statusInput("/work/shop", 90, usageNow.Add(time.Hour), 80, usageNow.Add(72*time.Hour))
	second := statusInput("/work/blog", 10, usageNow.Add(3*time.Hour), 5, usageNow.Add(100*time.Hour))
	for name, dirs := range map[string][2]string{"a new login in the same place": {"/c", "/c"}, "a config directory each": {"/c", "/c-work"}} {
		r := UsageReport{}
		for i := 0; i < 3; i++ { // both keep working side by side
			at := usageNow.Add(time.Duration(i) * time.Minute)
			r = r.Merge(reportOf(t, first, dirs[0], at), at)
			r = r.Merge(reportOf(t, second, dirs[1], at.Add(time.Second)), at.Add(time.Second))
		}
		a := usageAdapterWith(t, r)
		list, _, err := a.LastUsage(usageNow.Add(3 * time.Minute))
		if err != nil || len(list) != 4 {
			t.Fatalf("%s: %+v %v", name, list, err)
		}
		if list[0].Group != "계정 1 · 최근 답 blog" || list[0].Remaining != 90 || list[1].Remaining != 95 ||
			list[2].Group != "계정 2 · 최근 답 shop" || list[2].Remaining != 10 || list[3].Remaining != 20 {
			t.Fatalf("%s: %+v", name, list)
		}
		// The account nobody used lately leaves the screen, and the file a day later.
		quiet := usageNow.Add(time.Hour + 30*time.Minute)
		r = r.Merge(reportOf(t, second, dirs[1], quiet), quiet)
		if list, _, _ := usageAdapterWith(t, r).LastUsage(quiet); len(list) != 2 || list[0].Group != "" || list[0].Remaining != 90 {
			t.Fatalf("%s: a quiet account still shows: %+v", name, list)
		}
		day := usageNow.Add(accountKept + time.Hour)
		if r = r.Merge(reportOf(t, second, dirs[1], day), day); len(r.Accounts) != 1 {
			t.Fatalf("%s: kept %+v", name, r.Accounts)
		}
	}
}

func TestUsageSaysHowToTurnItOn(t *testing.T) {
	state := func(a *Adapter) *providers.UsageError {
		t.Helper()
		_, _, err := a.LastUsage(usageNow)
		var known *providers.UsageError
		if !errors.As(err, &known) {
			t.Fatalf("got %v", err)
		}
		return known
	}
	a := &Adapter{Root: t.TempDir(), UsageFile: UsageFile(t.TempDir()), Binary: os.Args[0]}
	if s := state(a); s.State != providers.UsageOff || !strings.Contains(s.Detail, "--apply-claude-statusline") {
		t.Fatalf("not registered: %+v", s)
	}
	settings := filepath.Join(a.Root, "settings.json")
	for text, want := range map[string]providers.UsageState{
		`{"statusLine":{"type":"command","command":"'/opt/homebrew/bin/wmux' claude-statusline"}}`: providers.UsageWaiting,
		`{"statusLine":{"type":"command","command":"~/mine.sh"}}`:                                  providers.UsageOff,
		`{"statusLine":`: providers.UsageOff,
	} {
		os.WriteFile(settings, []byte(text), 0o600)
		if s := state(a); s.State != want || strings.Contains(s.Detail, "--apply") {
			t.Errorf("%s: %+v", text, s)
		}
	}
	a.Binary = filepath.Join(a.Root, "missing")
	if s := state(a); s.State != providers.UsageNotInstalled {
		t.Fatalf("not installed: %+v", s)
	}
	os.WriteFile(a.UsageFile, []byte("{broken"), 0o600)
	var known *providers.UsageError
	if _, _, err := a.LastUsage(usageNow); err == nil || errors.As(err, &known) {
		t.Fatalf("a broken report: %v", err)
	}
}
