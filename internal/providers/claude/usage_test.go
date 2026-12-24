package claude

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
)

func TestStatusLineInputKeepsOnlyTheLimits(t *testing.T) {
	s, err := ParseStatusLine([]byte(`{"session_id":"sid","transcript_path":"/secret/t.jsonl","model":{"display_name":"Opus"},
		"workspace":{"project_dir":"/work/shop"},"cost":{"total_cost_usd":1.5,"total_api_duration_ms":2300},
		"rate_limits":{"five_hour":{"used_percentage":42.5,"resets_at":1798080000},"seven_day":{"used_percentage":7,"resets_at":1798335240}}}`), "/c/")
	if err != nil || s.Conversation != "sid" || s.Place != "/c" || s.Mark != "2300" || len(s.Windows) != 2 {
		t.Fatalf("%+v %v", s, err)
	}
	if s.Windows[0].Window != "5h" || s.Windows[0].Remaining != 57.5 || s.Windows[1].Remaining != 93 || !s.Windows[0].ResetsAt.Equal(time.Unix(1798080000, 0)) {
		t.Fatalf("%+v", s.Windows)
	}
	data, _ := json.Marshal(s)
	for _, other := range []string{"secret", "Opus", "cost", "work"} {
		if strings.Contains(string(data), other) {
			t.Errorf("the report keeps %q: %s", other, data)
		}
	}
	for _, input := range []string{`{}`, `{"rate_limits":null}`, `{"rate_limits":{"five_hour":{"used_percentage":null}}}`} {
		if s, err := ParseStatusLine([]byte(input), "/c"); err != nil || len(s.Windows) != 0 {
			t.Errorf("%s gave %+v %v", input, s, err)
		}
	}
	if _, err := ParseStatusLine([]byte("not json"), "/c"); err == nil || strings.Contains(err.Error(), "not json") {
		t.Fatalf("broken input: %v", err)
	}
}

func TestSessionUsageSaysHowToTurnItOn(t *testing.T) {
	a := &Adapter{Root: t.TempDir(), UsageFile: UsageFile(t.TempDir()), Binary: os.Args[0]}
	state := func() *providers.UsageError {
		t.Helper()
		_, err := a.SessionUsage(nil, time.Now())
		var known *providers.UsageError
		if !errors.As(err, &known) {
			t.Fatalf("got %v", err)
		}
		return known
	}
	if s := state(); s.State != providers.UsageOff || !strings.Contains(s.Detail, "wmux setup --apply-claude-statusline") {
		t.Fatalf("not registered: %+v", s)
	}
	settings := filepath.Join(a.Root, "settings.json")
	for text, want := range map[string]providers.UsageState{
		`{"statusLine":{"type":"command","command":"'/opt/homebrew/bin/wmux' claude-statusline"}}`: providers.UsageWaiting,
		`{"statusLine":{"type":"command","command":"~/mine.sh"}}`:                                  providers.UsageOff,
		`{"statusLine":`: providers.UsageOff,
	} {
		os.WriteFile(settings, []byte(text), 0o600)
		if s := state(); s.State != want || strings.Contains(s.Detail, "--apply") {
			t.Errorf("%s: %+v", text, s)
		}
	}
	os.WriteFile(a.UsageFile, []byte(`{"sessions":[{"conversation":"sid","place":"/c","windows":[{"window":"5h","remaining_percent":40}],"mark":"1","at":"2026-12-24T01:00:00Z"}]}`), 0o600)
	if list, err := a.SessionUsage(nil, time.Now()); err != nil || len(list) != 1 || list[0].Conversation != "sid" || list[0].Windows[0].Remaining != 40 {
		t.Fatalf("%+v %v", list, err)
	}
	os.WriteFile(a.UsageFile, []byte("{broken"), 0o600)
	var known *providers.UsageError
	if _, err := a.SessionUsage(nil, time.Now()); err == nil || errors.As(err, &known) {
		t.Fatalf("a broken report: %v", err)
	}
	os.Remove(a.UsageFile)
	a.Binary = filepath.Join(a.Root, "missing")
	if s := state(); s.State != providers.UsageNotInstalled {
		t.Fatalf("not installed: %+v", s)
	}
}
