package providers

import (
	"fmt"
	"testing"
	"time"
)

func TestReportsKeepTheTimeOfTheAnswer(t *testing.T) {
	at := time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)
	reset := at.Add(time.Hour)
	report := func(id, mark string, remaining ...float64) ReportedSession {
		s := ReportedSession{Conversation: id, Mark: mark}
		for i, r := range remaining {
			s.Windows = append(s.Windows, LimitWindow{Window: []string{WindowWeekly, WindowFiveHours}[i], Remaining: r, ResetsAt: &reset})
		}
		return s
	}
	r, _ := UsageReport{}.Merge(report("a", "1", 50, 60), at)
	// The status line runs again without a new answer: the numbers are as old as before.
	for _, same := range []ReportedSession{report("a", "1", 50, 60), report("a", "1", 50)} {
		if next, changed := r.Merge(same, at.Add(time.Hour)); changed || !next.Sessions[0].At.Equal(at) || len(next.Sessions[0].Windows) != 2 {
			t.Fatalf("%+v %v", next, changed)
		}
	}
	// An answer that did not move the numbers, and numbers that moved without one (the CLI asked again).
	for _, news := range []ReportedSession{report("a", "2", 50, 60), report("a", "1", 49, 60)} {
		if next, changed := r.Merge(news, at.Add(time.Hour)); !changed || !next.Sessions[0].At.Equal(at.Add(time.Hour)) {
			t.Fatalf("%+v %v", next, changed)
		}
	}
	for i := 0; i < 2*reportSessions; i++ {
		r, _ = r.Merge(report(fmt.Sprint(i), "1", 50), at.Add(time.Duration(i)*time.Second))
	}
	if len(r.Sessions) != reportSessions || r.Sessions[0].Conversation != fmt.Sprint(2*reportSessions-1) {
		t.Fatalf("%d sessions, first %s", len(r.Sessions), r.Sessions[0].Conversation)
	}
	if r, _ = r.Merge(report("new", "1", 50), at.Add(reportKept+time.Hour)); len(r.Sessions) != 1 {
		t.Fatalf("kept %d old sessions", len(r.Sessions))
	}
}

func TestStatusLineOwnership(t *testing.T) {
	const command = "claude-statusline"
	for value, want := range map[string]StatusLine{
		`{"type":"command","command":"'/opt/homebrew/bin/wmux' claude-statusline"}`:                       {Present: true, Reports: true, Ours: true},
		`{"type":"command","command":"WMUX_HOME='/x y/wmux' '/opt/homebrew/bin/wmux' claude-statusline"}`: {Present: true, Reports: true, Ours: true},
		`{"type":"command","command":"'/opt/homebrew/bin/wmux' claude-statusline; other"}`:                {Present: true, Reports: true},
		`{"type":"command","command":"'/opt/homebrew/bin/wmux' claude-statusline --quiet"}`:               {Present: true, Reports: true},
		`{"type":"command","command":"'/bin/x' claude-statusline"}`:                                       {Present: true, Reports: true},
		`{"type":"command","command":"'/opt/homebrew/bin/wmux' antigravity-statusline"}`:                  {Present: true},
		`{"type":"","command":"","enabled":true}`:                                                         {}, // what Antigravity leaves behind
		`null`: {Present: true},
		`true`: {Present: true},
	} {
		got, err := ParseStatusLine([]byte(`{"a":1,"statusLine":`+value+`}`), command)
		got.Command = ""
		if err != nil || got != want {
			t.Errorf("%s: %+v %v", value, got, err)
		}
	}
}
