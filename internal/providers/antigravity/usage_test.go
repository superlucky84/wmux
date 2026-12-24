package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/superlucky84/wmux/internal/providers"
)

// The shape `agy usage --json` gave on 1.6.3.
const usageAnswer = `{"conversation_id":"","status":"SUCCESS","response":"text","num_turns":0,"command":{"name":"usage","data":{
"description":"d","groups":[
{"name":"Gemini Models","buckets":[
 {"id":"gemini-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":0.11198,"reset_time":"2026-12-28T04:01:17Z"},
 {"id":"gemini-5h","name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":1,"reset_time":"2026-12-24T06:35:39Z"}]},
{"name":"Claude and GPT\u001b[31m models","buckets":[
 {"id":"3p-weekly","window":"weekly","remaining_fraction":1},
 {"id":"3p-count","window":"weekly","remaining_amount":12},
 {"id":"3p-off","window":"5h","remaining_fraction":0,"disabled":true}]}]}}}`

func usageAdapter(version, answer string, err error, calls *[]string) *Adapter {
	return &Adapter{Command: func(_ context.Context, args ...string) ([]byte, error) {
		*calls = append(*calls, strings.Join(args, " "))
		if args[0] == "--version" {
			return []byte(version), nil
		}
		return []byte(answer), err
	}}
}

func TestUsageReadsEachGroupsShare(t *testing.T) {
	var calls []string
	list, err := usageAdapter("1.6.3\n", usageAnswer, nil, &calls).Usage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("a counted or disabled limit has no share to show, got %+v", list)
	}
	first := list[0]
	if first.Group != "Gemini Models" || first.Window != providers.WindowWeekly || first.Remaining < 11.1 || first.Remaining > 11.3 ||
		first.ResetsAt == nil || first.ResetsAt.Format("2006-01-02 15:04") != "2026-12-28 04:01" {
		t.Fatalf("weekly Gemini window: %+v", first)
	}
	if list[2].ResetsAt != nil {
		t.Fatalf("an unused window has no reset time: %+v", list[2])
	}
	if strings.ContainsRune(list[2].Group, 0x1b) {
		t.Fatalf("control characters reached the screen: %q", list[2].Group)
	}
}

// An older CLI takes `usage` as a prompt and calls a model, so it must never be asked.
func TestUsageIsNotAskedFromAnOlderCLI(t *testing.T) {
	for _, version := range []string{"1.5.21", "1.4.99", "0.9.30", "unknown"} {
		var calls []string
		_, err := usageAdapter(version, usageAnswer, nil, &calls).Usage(context.Background())
		var known *providers.UsageError
		if !errors.As(err, &known) || known.State != providers.UsageUnsupported {
			t.Fatalf("%s: %v", version, err)
		}
		if len(calls) != 1 || calls[0] != "--version" {
			t.Fatalf("%s: ran %q", version, calls)
		}
	}
	for _, version := range []string{"1.5.22", "1.6.0", "2.0.0"} {
		var calls []string
		if _, err := usageAdapter(version, usageAnswer, nil, &calls).Usage(context.Background()); err != nil {
			t.Fatalf("%s: %v", version, err)
		}
	}
}

func TestUsageFailuresAreNotNumbers(t *testing.T) {
	missing := &Adapter{Command: func(context.Context, ...string) ([]byte, error) {
		return nil, &exec.Error{Name: "agy", Err: exec.ErrNotFound}
	}}
	var known *providers.UsageError
	if _, err := missing.Usage(context.Background()); !errors.As(err, &known) || known.State != providers.UsageNotInstalled {
		t.Fatalf("missing CLI: %v", err)
	}
	for name, c := range map[string]struct {
		answer string
		err    error
	}{
		"exit":         {"", errors.New("exit status 1")},
		"not json":     {"please sign in", nil},
		"not success":  {`{"status":"ERROR"}`, nil},
		"no groups":    {`{"status":"SUCCESS","command":{"data":{"groups":[]}}}`, nil},
		"empty answer": {"", nil},
	} {
		var calls []string
		if list, err := usageAdapter("1.6.3", c.answer, c.err, &calls).Usage(context.Background()); err == nil {
			t.Errorf("%s: no error, got %+v", name, list)
		}
	}
}

// The input an idle Antigravity 1.6.3 session gave, with the account and the title filled in.
const statusLineInput = `{"conversation_id":"cid-1","session_id":"cid-1","email":"me@example.com","conversation_title":"secret title","plan_tier":"Pro",
"model":{"display_name":%q},"context_window":{"total_input_tokens":%d,"total_output_tokens":7},"quota":{
"3p-5h":{"remaining_fraction":1},"3p-weekly":{"remaining_fraction":0.5,"reset_time":"2026-12-30T04:01:17Z","reset_in_seconds":1},
"gemini-5h":{"remaining_fraction":1,"reset_time":"2026-12-24T07:20:02Z"},"gemini-weekly":{"remaining_fraction":0.111981034,"reset_time":"2026-12-28T04:01:17Z"},
"other-weekly":{"remaining_amount":3},"off-5h":{"remaining_fraction":0,"disabled":true}}}`

func TestStatusLineInputIsAboutItsOwnSession(t *testing.T) {
	s, err := ParseStatusLine([]byte(fmt.Sprintf(statusLineInput, "Gemini Neon (High)", 100)))
	if err != nil || s.Conversation != "cid-1" || s.Group != "Gemini Models" || len(s.Windows) != 4 {
		t.Fatalf("%+v %v", s, err)
	}
	if w := s.Windows[0]; w.Group != "Gemini Models" || w.Window != providers.WindowWeekly || int(w.Remaining) != 11 || w.ResetsAt == nil {
		t.Fatalf("first window: %+v", w)
	}
	if data, _ := json.Marshal(s); strings.Contains(string(data), "example") || strings.Contains(string(data), "secret") {
		t.Fatalf("the report keeps the account or the title: %s", data)
	}
	// The groups have the names `agy usage` gives them, so both are the same limit.
	login, err := parseUsage([]byte(usageAnswer))
	if err != nil || login[0].Group != s.Windows[0].Group {
		t.Fatalf("%+v %v", login, err)
	}
	other, _ := ParseStatusLine([]byte(fmt.Sprintf(statusLineInput, "Claude Opus 5.5", 101)))
	if other.Group != "Claude and GPT models" || other.Mark == s.Mark {
		t.Fatalf("%+v", other)
	}
	if s, err := ParseStatusLine([]byte(`{"conversation_id":"","quota":null,"model":null}`)); err != nil || len(s.Windows) != 0 {
		t.Fatalf("%+v %v", s, err)
	}
}
