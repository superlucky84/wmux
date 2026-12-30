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
