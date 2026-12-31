package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInvalidateDesign(t *testing.T) {
	for _, missing := range []bool{false, true} {
		docs := basis{Phases: []phaseChoice{{"8A", "secret"}}}
		c := phaseRun{Phase: "8A", Docs: docs, Stage: approval, Fixes: 1, Mode: "explain", Answer: "secret", Question: "secret", Proposal: "secret", Change: "secret", NeedsConsent: true, ReturnTo: "b"}
		l := ledger{State: "cycle", Cycle: &c}
		docs.Hashes[1][0]++
		a := action{Key: "approve", Basis: &docs}
		if missing {
			a.Basis = nil
		}
		l.step(a)
		l.step(action{Key: "status", Basis: &docs})
		l.step(action{Key: "scope", Basis: &docs})
		l.step(action{Key: "approve", Basis: &docs})
		job := l.dispatch("b")
		if job == nil || !job.Ask || job.Fixes != 1 || job.Answer != "" || job.Question != "" || c.Change != "" || c.ReturnTo != "" || c.Proposal != "" {
			t.Fatal(c)
		}
		if strings.Contains(c.summary(false), "secret") {
			t.Fatal("private text")
		}
	}
}
func TestOrdinaryIntervention(t *testing.T) {
	for _, role := range []string{"b", "c", "d"} {
		c := phaseRun{Stage: role, ticket: "pending"}
		l := ledger{State: "cycle", Cycle: &c}
		l.step(action{Key: "ordinary"})
		if (l.State == paused) != (role == "d") || (c.ticket == "") != (role == "d") {
			t.Fatal(role, l)
		}
	}
}
func TestMissingReceipt(t *testing.T) {
	a, b := net.Pipe()
	b.Close()
	defer a.Close()
	if acknowledged(a) {
		t.Fatal("closed connection accepted")
	}
	p := samplePlan(t)
	d := lab{plan: &p, scratch: t.TempDir(), pendingID: "pending"}
	if err := d.monitor.start(t.Context(), d.scratch, false); err != nil {
		t.Fatal(err)
	}
	defer d.monitor.close()
	for _, key := range []string{"cycle", "approve", "fetch"} {
		if _, err := d.monitor.call(action{Key: key, Basis: d.baseline(), Phase: p.Phase, Role: "b"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(d.scratch, "progress", "failure-pending"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err := d.advance(t.Context(), action{Key: "status"})
		if err != nil || !strings.Contains(s.Text, "전달 불명") || s.Task != nil || s.Target != "" {
			t.Fatal(s, err)
		}
	}
}

func TestGuardAgainstLateResults(t *testing.T) {
	for _, stop := range []string{"pause", "abort", "lost", "note"} {
		t.Run(stop, func(t *testing.T) {
			docs := basis{Phases: []phaseChoice{{"2", "Phase 2"}}}
			l := ledger{State: waiting}
			act := func(key string) status {
				return l.step(action{Key: key, Role: "b", Detail: "", Basis: &docs, Phase: "2"})
			}
			act("cycle")
			act("approve")
			old := act("fetch").Task
			if old == nil {
				t.Fatal("missing job")
			}
			response := old.perform()
			act(stop)
			act("resume")
			next := act("fetch").Task
			if stop == "abort" && next != nil {
				t.Fatal("restarted after abort")
			}
			if stop != "abort" && (next == nil || next.ID == old.ID) {
				t.Fatal("reused request")
			}
			for range 3 {
				l.step(action{Key: "result", Role: "b", Reply: &response, Basis: &docs})
			}
			if l.Cycle.Version != 0 || l.Held != 3 {
				t.Fatal(l)
			}
			if next != nil {
				response = next.perform()
				for range 3 {
					l.step(action{Key: "result", Role: "b", Reply: &response, Basis: &docs})
				}
				if l.Cycle.Version != 1 || l.Held != 5 || l.Cycle.Stage != "c" {
					t.Fatal(l)
				}
			}
		})
	}
}

func TestConsentAcrossMultipleEdits(t *testing.T) {
	docs := basis{Phases: []phaseChoice{{"8H1", "Phase 8H1"}}}
	l := ledger{State: waiting}
	call := func(key string) status { return l.step(action{Key: key, Phase: "8H1", Basis: &docs}) }
	call("cycle")
	docs.Hashes[0][0]++
	call("approve")
	docs.Hashes[2][0]++
	call("scope")
	call("scope")
	if s := call("approve"); s.Target != "" || !strings.Contains(s.Text, "accept") {
		t.Fatal(s)
	}
	call("accept")
	if s := call("approve"); s.Target != "b" {
		t.Fatal(s)
	}
}
