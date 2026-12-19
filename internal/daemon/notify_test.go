package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers/fake"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
)

func TestNotifyHandoffReportedAndRPC(t *testing.T) {
	home := shortHome(t)
	var mu sync.Mutex
	var got []Notice
	var gotSettings []NotifySettings
	provider := fake.New()
	r := start(t, home, provider, func(d *Daemon) {
		d.Notices = func(ctx context.Context, n Notice, s NotifySettings, socket string) {
			mu.Lock()
			got = append(got, n)
			gotSettings = append(gotSettings, s)
			mu.Unlock()
		}
	})
	c, _ := dial(t, home)
	w := setup(t, r, c)
	svc := r.d.Service()
	ctx := context.Background()

	// Default settings via RPC include "report".
	var s NotifySettings
	if err := call(t, c, "notify.get", nil, &s); err != nil {
		t.Fatalf("notify.get: %v", err)
	}
	if !s.Enabled || !s.Tmux || s.MacOS || !slices.Contains(s.Events, "report") {
		t.Fatalf("unexpected default settings: %+v", s)
	}

	// Invalid event kind is rejected with coded "invalid" error.
	err := call(t, c, "notify.set", NotifySettings{Enabled: true, Events: []string{"bogus"}}, &s)
	var coded *transport.Error
	if !errors.As(err, &coded) || coded.Code != "invalid" {
		t.Fatalf("expected coded invalid error, got %v", err)
	}

	// Concurrent notify.get / notify.set calls serialize cleanly under -race.
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var out NotifySettings
			if i%2 == 0 {
				_ = call(t, c, "notify.set", NotifySettings{Enabled: true, Tmux: true, MacOS: i%4 == 0, Events: []string{"report"}}, &out)
			} else {
				_ = call(t, c, "notify.get", nil, &out)
			}
		}(i)
	}
	wg.Wait()

	// Enable macOS and keep report enabled via RPC.
	want := NotifySettings{Enabled: true, Tmux: true, MacOS: true, Events: []string{"report"}}
	if err := call(t, c, "notify.set", want, &s); err != nil {
		t.Fatalf("notify.set: %v", err)
	}
	if !s.MacOS || !slices.Equal(s.Events, []string{"report"}) {
		t.Fatalf("saved settings mismatch: %+v", s)
	}

	// Complete a handoff with a final report; notice should fire with kind "report" and never leak report text.
	if _, err := svc.SetSharing(ctx, w.tower, true); err != nil {
		t.Fatal(err)
	}
	sent, err := svc.Handoff(ctx, w.tower, w.a, "B", "secret-handoff-body")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Inbox(ctx, w.tower, w.b); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Advance(ctx, w.tower, w.b, sent.InstructionID, "TOP-SECRET-REPORT-CONTENT", true); err != nil {
		t.Fatal(err)
	}
	eventually(t, "handoff report notice", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 1
	})
	mu.Lock()
	n := got[0]
	ns := gotSettings[0]
	mu.Unlock()
	if n.Kind != "report" || !strings.HasPrefix(n.Text, "B 최종 보고 도착") {
		t.Fatalf("unexpected report notice: %+v", n)
	}
	if strings.Contains(n.Text, "TOP-SECRET-REPORT-CONTENT") || strings.Contains(n.Text, "secret-handoff-body") {
		t.Fatalf("notice leaked private content: %+v", n)
	}
	if !ns.MacOS {
		t.Fatalf("expected updated macOS setting in notifier: %+v", ns)
	}

	// Turning off "report" suppresses further handoff.reported notices.
	if err := call(t, c, "notify.set", NotifySettings{Enabled: true, Tmux: true, Events: []string{"error"}}, &s); err != nil {
		t.Fatalf("notify.set disable report: %v", err)
	}
	sent2, err := svc.Handoff(ctx, w.tower, w.a, "B", "second-handoff")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Inbox(ctx, w.tower, w.b); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Advance(ctx, w.tower, w.b, sent2.InstructionID, "second-report", true); err != nil {
		t.Fatal(err)
	}
	svc.RecordObservation(ctx, w.tower, controller.Observation{Ref: w.a, SourceEventID: "err-after-report", Activity: controller.ActivityError})
	eventually(t, "error notice after suppressed report", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 2
	})
	mu.Lock()
	defer mu.Unlock()
	if got[1].Kind != "error" {
		t.Fatalf("expected second notice to be error (report suppressed), got %+v", got)
	}
}

func TestNoticesNameTheSessionOnceAndFollowTheSettings(t *testing.T) {
	home := shortHome(t)
	var mu sync.Mutex
	var got []Notice
	provider := fake.New()
	r := start(t, home, provider, func(d *Daemon) {
		d.Notices = func(ctx context.Context, n Notice, s NotifySettings, socket string) {
			mu.Lock()
			got = append(got, n)
			mu.Unlock()
		}
	})
	c, _ := dial(t, home)
	w := setup(t, r, c)
	svc := r.d.Service()
	ctx := context.Background()
	svc.RecordObservation(ctx, w.tower, controller.Observation{Ref: w.a, SourceEventID: "perm-1", Activity: "waiting_permission"})
	svc.RecordObservation(ctx, w.tower, controller.Observation{Ref: w.a, SourceEventID: "perm-1", Activity: "waiting_permission"})
	svc.RecordObservation(ctx, w.tower, controller.Observation{Ref: w.b, SourceEventID: "work-1", Activity: controller.ActivityWorking})
	eventually(t, "permission notice", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 1
	})
	mu.Lock()
	if got[0].Kind != "waiting" || !strings.HasPrefix(got[0].Text, "A 권한 대기") {
		t.Fatalf("notice %+v", got[0])
	}
	mu.Unlock()
	store.WritePrivateJSON(filepath.Join(home, "settings.json"), map[string]any{"notifications": NotifySettings{Enabled: true, Events: []string{"error"}}})
	svc.RecordObservation(ctx, w.tower, controller.Observation{Ref: w.b, SourceEventID: "q-1", Activity: "waiting_input"})
	svc.RecordObservation(ctx, w.tower, controller.Observation{Ref: w.b, SourceEventID: "err-1", Activity: controller.ActivityError})
	eventually(t, "error notice", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 2
	})
	mu.Lock()
	defer mu.Unlock()
	if got[1].Kind != "error" || !strings.HasPrefix(got[1].Text, "B 오류") {
		t.Fatalf("filtered notices %+v", got)
	}
	os.Remove(filepath.Join(home, "settings.json"))
}
