package controller

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// Fault points of one delivery (IC-09). A trigger makes one write fail the way a full disk or an I/O error would at
// that commit; the transaction around it must roll back whole.
var claimFaults = map[string]string{
	"attempt row":          "BEFORE INSERT ON dispatch_attempts",
	"instruction state":    "BEFORE UPDATE OF state ON instructions WHEN NEW.state = 'dispatching'",
	"dispatch.started log": "BEFORE INSERT ON events WHEN NEW.kind = 'dispatch.started'",
}

var settleFaults = map[string]string{
	"attempt outcome":      "BEFORE UPDATE OF state ON dispatch_attempts WHEN NEW.state <> 'dispatching'",
	"instruction outcome":  "BEFORE UPDATE OF state ON instructions WHEN OLD.state = 'dispatching'",
	"dispatch.settled log": "BEFORE INSERT ON events WHEN NEW.kind = 'dispatch.settled'",
}

func (f *dispatchFixture) fault(when string) (clear func()) {
	f.t.Helper()
	if _, err := f.db.DB().Exec("CREATE TRIGGER injected_fault " + when + " BEGIN SELECT RAISE(ABORT, 'injected fault'); END"); err != nil {
		f.t.Fatal(err)
	}
	return func() {
		if _, err := f.db.DB().Exec("DROP TRIGGER injected_fault"); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *dispatchFixture) attemptStates() string {
	f.t.Helper()
	rows, err := f.db.DB().Query("SELECT state FROM dispatch_attempts ORDER BY started_at")
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var states []string
	for rows.Next() {
		var s string
		rows.Scan(&s)
		states = append(states, s)
	}
	return strings.Join(states, ",")
}

// A claim that cannot commit sends nothing and leaves no half record; once the fault clears the instruction goes once.
func TestAFailedClaimSendsNothingAndLeavesNoHalfRecord(t *testing.T) {
	for name, when := range claimFaults {
		t.Run(name, func(t *testing.T) {
			f := newDispatchFixture(t)
			id := f.direct("테스트")
			before := f.state(id)
			f.idle()
			clear := f.fault(when)
			if _, err := f.sender.RunOnce(f.ctx); err == nil || !strings.Contains(err.Error(), "injected fault") {
				t.Fatalf("pass error %v", err)
			}
			if len(f.provider.Calls()) != 0 || f.attemptStates() != "" || f.state(id) != before {
				t.Fatalf("calls %d attempts %q state %s", len(f.provider.Calls()), f.attemptStates(), f.state(id))
			}
			clear()
			f.run()
			if f.provider.Received() != 1 || f.state(id) != "accepted" || f.attemptStates() != "accepted" {
				t.Fatalf("after the fault: received %d state %s attempts %q", f.provider.Received(), f.state(id), f.attemptStates())
			}
		})
	}
}

// An outcome that cannot be recorded after the provider took the input leaves the attempt dispatching. No later pass
// sends it again; the restart recovery settles it from the provider's own record, or as unknown without one.
func TestAnOutcomeThatCannotBeRecordedIsNeverResent(t *testing.T) {
	for name, when := range settleFaults {
		for _, lookup := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/lookup=%v", name, lookup), func(t *testing.T) {
				f := newDispatchFixture(t)
				f.provider.Lookup = lookup
				id := f.direct("테스트")
				f.idle()
				clear := f.fault(when)
				if _, err := f.sender.RunOnce(f.ctx); err == nil || !strings.Contains(err.Error(), "injected fault") {
					t.Fatalf("pass error %v", err)
				}
				if f.provider.Received() != 1 || f.state(id) != "dispatching" || f.attemptStates() != "dispatching" {
					t.Fatalf("after the failed record: received %d state %s attempts %q", f.provider.Received(), f.state(id), f.attemptStates())
				}
				clear()
				f.idle()
				f.run() // the same process goes on: still nothing more
				if len(f.provider.Calls()) != 1 {
					t.Fatalf("resent: %d calls", len(f.provider.Calls()))
				}
				report, err := f.svc.Recover(f.ctx, map[string]Adapter{"fake": f.provider})
				if err != nil || len(report.Attempts) != 1 {
					t.Fatalf("recover %+v %v", report, err)
				}
				want := "delivery_unknown"
				if lookup {
					want = "accepted"
				}
				if f.state(id) != want || f.attemptStates() != want {
					t.Fatalf("recovered state %s attempts %q, want %s", f.state(id), f.attemptStates(), want)
				}
				if err := f.svc.SetAutomationPaused(f.ctx, f.auth, false, ""); err != nil {
					t.Fatal(err)
				}
				f.idle()
				f.run()
				if len(f.provider.Calls()) != 1 {
					t.Fatalf("resent after recovery: %d calls", len(f.provider.Calls()))
				}
			})
		}
	}
}

// Phase 5 regression: stored times are compared as text (paused_at against created_at), so text order must be time
// order, including whole seconds and trailing zeros that RFC3339Nano would drop.
func TestStoredTimesSortAsText(t *testing.T) {
	base := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	steps := []time.Duration{0, time.Nanosecond, 100 * time.Millisecond, 120 * time.Millisecond, 123456789, time.Second,
		time.Second + time.Nanosecond, 59*time.Second + 999999999*time.Nanosecond, time.Minute}
	var stamps []string
	for _, d := range steps {
		stamp := base.Add(d).Format(StampFormat)
		if len(stamp) != len(StampFormat) {
			t.Fatalf("%s is not fixed width", stamp)
		}
		if parsed, err := time.Parse(time.RFC3339Nano, stamp); err != nil || !parsed.Equal(base.Add(d)) {
			t.Fatalf("%s does not parse back: %v", stamp, err)
		}
		stamps = append(stamps, stamp)
	}
	if !slices.IsSorted(stamps) {
		t.Fatalf("text order is not time order: %v", stamps)
	}
}
