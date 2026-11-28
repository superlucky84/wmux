package daemon

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers/fake"
	"github.com/superlucky84/wmux/internal/store"
)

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
