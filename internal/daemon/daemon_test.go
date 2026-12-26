package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers/fake"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
)

func shortHome(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "wmux-d-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	os.Chmod(dir, 0o700)
	return filepath.Join(dir, "home")
}

type running struct {
	d        *Daemon
	provider *fake.Provider
	stop     func()
}

func start(t *testing.T, home string, provider *fake.Provider, options ...func(*Daemon)) *running {
	t.Helper()
	d := &Daemon{Home: home, Adapters: map[string]controller.Adapter{"fake": provider}, Interval: 20 * time.Millisecond, Version: "test"}
	for _, option := range options {
		option(d)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	select {
	case <-d.Ready():
	case err := <-done:
		t.Fatalf("daemon stopped: %v", err)
	case <-time.After(15 * time.Second):
		t.Fatal("daemon not ready")
	}
	stopped := false
	stop := func() {
		if !stopped {
			stopped = true
			cancel()
			if err := <-done; err != nil {
				t.Errorf("daemon run: %v", err)
			}
		}
	}
	t.Cleanup(stop)
	return &running{d: d, provider: provider, stop: stop}
}

func dial(t *testing.T, home string) (*transport.Client, transport.HelloResult) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, hello, err := transport.Dial(ctx, home, 0, "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c, hello
}

func call(t *testing.T, c *transport.Client, method string, params, out any) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return c.Call(ctx, method, params, out)
}

func eventually(t *testing.T, what string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

type world struct {
	tower string
	a, b  controller.SessionRef
}

// setup creates a tower through the socket and two sessions in process (real invitations come with Phase 2).
func setup(t *testing.T, r *running, c *transport.Client) world {
	t.Helper()
	var tower controller.Controller
	if err := call(t, c, "tower.create", map[string]string{"name": "auth", "main_provider": "fake"}, &tower); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	svc := r.d.Service()
	a, err := svc.Invite(ctx, tower.ID, "A", "fake", controller.Binding{})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := svc.Invite(ctx, tower.ID, "B", "fake", controller.Binding{})
	return world{tower: tower.ID, a: a, b: b}
}

func idle(t *testing.T, r *running, w world, ref controller.SessionRef, event string) {
	t.Helper()
	if _, err := r.d.Service().RecordObservation(context.Background(), w.tower, controller.Observation{Ref: ref, SourceEventID: event,
		Activity: controller.ActivityIdle}); err != nil {
		t.Fatal(err)
	}
}

func TestDaemonKeepsDispatchingWithoutClientsOrTheMainExecutor(t *testing.T) {
	home := shortHome(t)
	r := start(t, home, fake.New())
	c, hello := dial(t, home)
	if hello.Mode != "snapshot" {
		t.Fatalf("first hello %+v", hello)
	}
	w := setup(t, r, c)
	idle(t, r, w, w.a, "a-idle")
	var registered map[string]string
	if err := call(t, c, "instruction.direct", map[string]any{"controller_id": w.tower, "target": w.a, "body": "테스트"}, &registered); err != nil {
		t.Fatal(err)
	}
	c.Close()
	eventually(t, "dispatch with no client connected", func() bool { return r.provider.Received() == 1 })
	again, _ := dial(t, home)
	var view SnapshotView
	if err := call(t, again, "snapshot", struct{}{}, &view); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(view.Daemon.Main, "관제탑별") { // the main agent is chosen per tower (Phase 4)
		t.Fatalf("main status %q", view.Daemon.Main)
	}
	if len(view.Instructions) != 1 || view.Instructions[0].State != "accepted" || view.Instructions[0].ID != registered["instruction_id"] {
		t.Fatalf("instructions %+v", view.Instructions)
	}
	if level := view.Daemon.Adapters["fake"]["receiptLookup"].Level; level != "unsupported" {
		t.Fatalf("capability report %+v", view.Daemon.Adapters)
	}
}

func TestOriginComesFromTheMethodAndRulesRunWithoutTheMainExecutor(t *testing.T) {
	home := shortHome(t)
	r := start(t, home, fake.New())
	c, _ := dial(t, home)
	w := setup(t, r, c)
	err := call(t, c, "instruction.direct", map[string]any{"controller_id": w.tower, "target": w.a, "body": "x", "origin": "user_direct"}, nil)
	var protoErr *transport.Error
	if !errors.As(err, &protoErr) || protoErr.Code != "invalid" {
		t.Fatalf("origin in the body: %v", err)
	}
	ctx := context.Background()
	svc := r.d.Service()
	task, _ := svc.StartTask(ctx, w.tower, w.a, "turn")
	if err := call(t, c, "instruction.rule", map[string]any{"controller_id": w.tower, "target": w.b, "condition": "after_task_completion",
		"source_task_run_id": task, "body": "검토"}, nil); err != nil {
		t.Fatal(err)
	}
	reply, _ := svc.CaptureReply(ctx, w.tower, task, controller.Reply{Content: "A 결과"})
	idle(t, r, w, w.a, "a-idle")
	if err := svc.Complete(ctx, w.tower, task, controller.Completion{Basis: controller.BasisReport, ReplyID: reply, BackgroundClear: true}); err != nil {
		t.Fatal(err)
	}
	idle(t, r, w, w.b, "b-idle")
	eventually(t, "rule delivery", func() bool { return r.provider.Received() == 1 })
	if calls := r.provider.Calls(); calls[0].Payload != controller.PayloadWithSource("검토", "A 결과", "A") || calls[0].Target.SessionID != w.b.SessionID {
		t.Fatalf("delivered %+v", calls[0])
	}
}

func TestEventsStreamInCommitOrder(t *testing.T) {
	home := shortHome(t)
	r := start(t, home, fake.New())
	c, hello := dial(t, home)
	w := setup(t, r, c)
	idle(t, r, w, w.a, "a-idle")
	r.d.Notify()
	call(t, c, "instruction.direct", map[string]any{"controller_id": w.tower, "target": w.a, "body": "테스트"}, nil)
	want := []string{"controller.created", "session.invited", "session.invited", "session.observed", "instruction.registered",
		"dispatch.started", "dispatch.settled"}
	var kinds []string
	last := hello.Seq
	timeout := time.After(5 * time.Second)
	for len(kinds) < len(want) {
		select {
		case e := <-c.Events:
			if e.Seq != last+1 {
				t.Fatalf("event %d after %d", e.Seq, last)
			}
			last = e.Seq
			var body controller.Event
			json.Unmarshal(e.Body, &body)
			kinds = append(kinds, body.Kind)
		case <-timeout:
			t.Fatalf("events %v", kinds)
		}
	}
	if strings.Join(kinds, ",") != strings.Join(want, ",") {
		t.Fatalf("events %v", kinds)
	}
}

func TestRestartPausesEveryTowerAndSettlesWhatWasInFlight(t *testing.T) {
	home := shortHome(t)
	provider := fake.New()
	r := start(t, home, provider)
	c, _ := dial(t, home)
	w := setup(t, r, c)
	call(t, c, "instruction.direct", map[string]any{"controller_id": w.tower, "target": w.a, "body": "중단 전 지시"}, nil)
	r.stop()
	// Simulate a stop between committing an attempt and recording its outcome.
	db, err := store.Open(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().Exec(`UPDATE instructions SET state = 'dispatching'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().Exec(`INSERT INTO dispatch_attempts (attempt_id, instruction_id, instruction_revision, membership_epoch,
payload_sha256, method, state, started_at) SELECT 'att-crash', instruction_id, 1, 1, '` + strings.Repeat("0", 64) + `', 'submit', 'dispatching', 't' FROM instructions`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	r2 := start(t, home, provider)
	c2, hello := dial(t, home)
	var view SnapshotView
	json.Unmarshal(hello.Snapshot, &view)
	if view.Daemon.Recovery.PausedControllers != 1 || len(view.Daemon.Recovery.Attempts) != 1 ||
		view.Daemon.Recovery.Attempts[0].State != "delivery_unknown" {
		t.Fatalf("recovery %+v", view.Daemon.Recovery)
	}
	if !view.Towers[0].AutomationPaused || view.Towers[0].PausedReason != "restart" {
		t.Fatalf("tower after restart %+v", view.Towers[0])
	}
	idle(t, r2, w, w.a, "a-idle-after")
	call(t, c2, "automation.resume", map[string]any{"controller_id": w.tower}, nil)
	time.Sleep(100 * time.Millisecond)
	if len(provider.Calls()) != 0 {
		t.Fatal("unknown delivery was submitted after restart")
	}
}

func TestDraftsBelongToOneTowerOnly(t *testing.T) {
	home := shortHome(t)
	r := start(t, home, fake.New())
	c, _ := dial(t, home)
	w := setup(t, r, c)
	var other controller.Controller
	call(t, c, "tower.create", map[string]string{"name": "research"}, &other)
	draft := store.Draft{Text: "한글 초안\n둘째 줄", Cursor: 3}
	if err := call(t, c, "draft.save", map[string]any{"controller_id": other.ID, "draft": draft}, nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "drafts", other.ID+".json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	idle(t, r, w, w.a, "a-idle")
	call(t, c, "instruction.direct", map[string]any{"controller_id": w.tower, "target": w.a, "body": "다른 탑 지시"}, nil)
	eventually(t, "dispatch to the other tower", func() bool { return r.provider.Received() == 1 })
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("another tower's instruction changed this tower's draft")
	}
	var loaded struct {
		Draft store.Draft `json:"draft"`
		Found bool        `json:"found"`
	}
	call(t, c, "draft.load", map[string]any{"controller_id": other.ID}, &loaded)
	if !loaded.Found || loaded.Draft != draft {
		t.Fatalf("loaded %+v", loaded)
	}
	var protoErr *transport.Error
	if err := call(t, c, "draft.save", map[string]any{"controller_id": "ctl_missing", "draft": draft}, nil); !errors.As(err, &protoErr) || protoErr.Code != "not_found" {
		t.Fatalf("draft for an unknown tower: %v", err)
	}
	call(t, c, "draft.save", map[string]any{"controller_id": other.ID, "draft": store.Draft{}}, nil)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("cleared draft left a file")
	}
}

func TestHelloCarriesTheDaemonVersion(t *testing.T) {
	home := shortHome(t)
	start(t, home, fake.New())
	_, hello := dial(t, home)
	if hello.Version != "test" {
		t.Fatalf("hello version %q", hello.Version)
	}
}
