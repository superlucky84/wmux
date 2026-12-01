package main

import (
	"strings"
	"testing"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/fake"
)

// DC-48: what the user sends to a session nothing can be delivered to is refused with the way to go there, and
// nothing waits in its queue; an instruction to a deliverable session is still registered.
func TestSendToAnUndeliverableSessionIsRefusedWithTheWayThere(t *testing.T) {
	w := newJoinWorldWith(t, func(d *daemon.Daemon) {
		undeliverable := fake.New()
		undeliverable.SubmitLevel = providers.Unknown
		d.Adapters = map[string]controller.Adapter{"antigravity": undeliverable, "codex": fake.New()}
	})
	paneG := w.agent("agy", "WMUX_FAKE_AGENT=idle")
	if out, err := w.cli("session", "invite", "--tower", w.tower, "--pane", paneG, "--alias", "G"); err != nil {
		t.Fatalf("invite G: %v %s", err, out)
	}
	_, err := w.cli("send", "--tower", w.tower, "--to", "G", "보내지면 안 됩니다")
	if err == nil || !strings.Contains(err.Error(), "wmux goto --tower "+w.tower+" --to G") || !strings.Contains(err.Error(), "antigravity") {
		t.Fatalf("send to G: %v", err)
	}
	if q, _ := w.cli("queue", "--tower", w.tower, "--to", "G"); !strings.Contains(q, "대기열이 비어 있습니다") {
		t.Fatalf("something waits for G: %s", q)
	}
	if _, err := w.cli("goto", "--tower", w.tower, "--to", "G"); err == nil || !strings.Contains(err.Error(), "tmux 안에서") {
		t.Fatalf("goto outside tmux: %v", err)
	}
}
