//go:build duo

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOneReview(t *testing.T) {
	f := newFlow(t.TempDir())
	if e := f.begin("goal"); e != nil {
		t.Fatal(e)
	}
	r := f.pending
	wrong := r
	wrong.Role = reviewer
	if e := f.accept(t.Context(), wrong, reply{Body: "x"}); e == nil {
		t.Fatal("role")
	}
	if e := f.accept(t.Context(), r, reply{Body: "design v1"}); e != nil {
		t.Fatal(e)
	}
	if e := f.accept(t.Context(), r, reply{Body: "v2"}); e == nil {
		t.Fatal("duplicate")
	}
	if e := f.accept(t.Context(), f.pending, reply{Verdict: "approve"}); e != nil {
		t.Fatal(e)
	}
	if f.pending.ID != "" || f.state != waiting || f.ticket == "" {
		t.Fatal(f)
	}
	if b, _ := os.ReadFile(filepath.Join(f.root, designFile)); string(b) != "design v1" {
		t.Fatal(string(b))
	}
}
func TestPause(t *testing.T) {
	f := newFlow(t.TempDir())
	if err := f.begin("goal"); err != nil {
		t.Fatal(err)
	}
	r := f.pending
	f.stop("paused")
	if err := f.accept(context.Background(), r, reply{Body: "late"}); err == nil {
		t.Fatal("late")
	}
	if e := f.begin("again"); e != nil {
		t.Fatal(e)
	}
	f.deadline = time.Now().Add(-time.Second)
	if e := f.accept(t.Context(), f.pending, reply{Body: "late"}); e == nil {
		t.Fatal("timeout")
	}
}

func TestReviewLoop(t *testing.T) {
	f := newFlow(t.TempDir())
	ctx := t.Context()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	send := func(a reply) { t.Helper(); must(f.accept(ctx, f.pending, a)) }
	must(f.begin("goal"))
	send(reply{Body: "draft"})
	send(reply{Verdict: "revise", Feedback: "fix"})
	if f.pending.Role != designer || f.revisions != 1 {
		t.Fatal(f)
	}
	send(reply{Body: "final"})
	send(reply{Verdict: "approve"})
	code := f.ticket
	if f.decide("approve", "other", "main.go") == nil {
		t.Fatal("incorrect ticket")
	}
	must(f.decide("approve", code, "main.go"))
	send(reply{Body: "v1"})
	send(reply{Verdict: "approve"})
	if f.decide("finish", code, "") == nil {
		t.Fatal("reused ticket")
	}
	must(f.decide("revise", f.ticket, "fix"))
	send(reply{Body: "v2"})
	send(reply{Verdict: "approve"})
	must(f.decide("finish", f.ticket, ""))
	if f.pending.ID != "" || f.ticket != "" {
		t.Fatal("not finished")
	}
}
func TestBounds(t *testing.T) {
	for _, which := range []string{"stale", "limit", "revoked"} {
		f := newFlow(t.TempDir())
		ctx := t.Context()
		must := func(e error) {
			t.Helper()
			if e != nil {
				t.Fatal(e)
			}
		}
		must(f.begin("goal"))
		send := func(a reply) { t.Helper(); must(f.accept(ctx, f.pending, a)) }
		send(reply{Body: "design"})
		if which == "limit" {
			for i := 0; i < 3; i++ {
				send(reply{Verdict: "revise", Feedback: "fix"})
				send(reply{Body: "updated"})
			}
			if f.accept(ctx, f.pending, reply{Verdict: "revise", Feedback: "again"}) == nil || f.pending.ID != "" {
				t.Fatal("unbounded")
			}
			continue
		}
		send(reply{Verdict: "approve"})
		change := func() { must(os.WriteFile(filepath.Join(f.root, designFile), []byte("changed"), 0600)) }
		if which == "stale" {
			change()
			if f.decide("approve", f.ticket, "main.go") == nil {
				t.Fatal("stale")
			}
		} else {
			must(f.decide("approve", f.ticket, "main.go"))
			change()
			if f.accept(ctx, f.pending, reply{Body: "must not land"}) == nil {
				t.Fatal("revocation")
			}
		}
		if _, e := os.Stat(filepath.Join(f.root, "main.go")); !os.IsNotExist(e) {
			t.Fatal("unexpected code")
		}
	}
}
