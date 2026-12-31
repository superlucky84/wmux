package main

import (
	"sync"
	"testing"

	"github.com/superlucky84/wmux/internal/controller"
)

func fixtureIdentity() identity {
	return identity{owner: "normal", project: "/project", ref: controller.SessionRef{SessionID: "A", Epoch: 1}, binding: controller.Binding{TmuxServer: "server", PaneID: "%3", PanePID: 100, PaneStarted: "start", NativeConversationID: "thread"}}
}

func TestExclusive(t *testing.T) {
	var l link
	who := fixtureIdentity()
	if l.connect("other", "/another", who) {
		t.Fatal("different project")
	}
	var wg sync.WaitGroup
	results := make(chan bool, 2)
	for _, id := range []string{"event1", "event2"} {
		wg.Go(func() { results <- l.connect(id, who.project, who) })
	}
	wg.Wait()
	if <-results == <-results {
		t.Fatal("expected one winner")
	}
}

func TestHoldAndCorrelate(t *testing.T) {
	who := fixtureIdentity()
	var l link
	if !l.connect("v2", who.project, who) {
		t.Fatal("connect")
	}
	if !l.queue("v2") || l.queue("v2") || l.queue("other") {
		t.Fatal("request collision")
	}
	ready := observation{who: who, sharing: true, activity: controller.ActivityIdle}
	for _, change := range []func(*observation){
		func(o *observation) { o.sharing = false }, func(o *observation) { o.paused = true },
		func(o *observation) { o.draft = true }, func(o *observation) { o.normalPending = true },
		func(o *observation) { o.activity = controller.ActivityWorking },
		func(o *observation) { o.activity = controller.ActivityUnknown },
		func(o *observation) { o.activity = controller.ActivityWaitingPermission },
		func(o *observation) { o.activity = controller.ActivityWaitingInput },
	} {
		o := ready
		change(&o)
		if _, ok := l.start(o); ok || l.status(o) == "" {
			t.Fatal("unsafe start", o)
		}
	}
	ticket, ok := l.start(ready)
	if !ok || ticket.request == "" {
		t.Fatal("ready request lost")
	}
	if _, ok = l.start(ready); ok {
		t.Fatal("sent twice")
	}
	if l.accept(ready, ticket, false) {
		t.Fatal("ordinary answer counted")
	}
	for _, change := range []func(*receipt){
		func(r *receipt) { r.who.ref.Epoch++ }, func(r *receipt) { r.who.binding.NativeConversationID = "another" },
		func(r *receipt) { r.who.binding.PanePID++ }, func(r *receipt) { r.generation++ },
		func(r *receipt) { r.request = "copy" }, func(r *receipt) { r.event = "another" },
	} {
		wrong := ticket
		change(&wrong)
		if l.accept(ready, wrong, true) {
			t.Fatal("wrong response accepted")
		}
	}
	if !l.accept(ready, ticket, true) || l.accept(ready, ticket, true) {
		t.Fatal("expected exactly one answer")
	}
	if !l.queue("v2") {
		t.Fatal("follow-up")
	}
	old, _ := l.start(ready)
	if l.disconnect("another") || !l.disconnect("v2") || !l.connect("v2", who.project, who) || !l.queue("v2") {
		t.Fatal("reconnect")
	}
	next, _ := l.start(ready)
	if old.generation == next.generation || l.accept(ready, old, true) {
		t.Fatal("stale answer")
	}
	changed := ready
	changed.who.binding.NativeConversationID = "replaced"
	if l.accept(changed, next, true) || l.accept(ready, next, true) {
		t.Fatal("ambiguous binding resumed")
	}
}

func TestConcurrentOrdinaryInput(t *testing.T) {
	who := fixtureIdentity()
	var l link
	l.connect("v2", who.project, who)
	l.queue("v2")
	ready := observation{who: who, sharing: true, activity: controller.ActivityIdle}
	var wg sync.WaitGroup
	var sent receipt
	wg.Go(func() { sent, _ = l.start(ready) })
	wg.Go(func() { l.intervene() })
	wg.Wait()
	if _, ok := l.start(ready); ok || l.accept(ready, sent, true) {
		t.Fatal("input must block or invalidate the pending dispatch")
	}
}

func TestChangedPolicyRequiresRecheck(t *testing.T) {
	who := fixtureIdentity()
	var l link
	l.connect("v2", who.project, who)
	l.queue("v2")
	ready := observation{who: who, sharing: true, activity: controller.ActivityIdle, policy: 1}
	r, ok := l.start(ready)
	if !ok {
		t.Fatal("start")
	}
	ready.policy += 2
	if l.accept(ready, r, true) || l.queue("v2") {
		t.Fatal("policy off and on must invalidate delivery")
	}
}
