package controller

import (
	"context"
	"errors"
	"testing"
)

func TestSetMainOnlyFillsATowerWithoutOne(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	tower, err := f.svc.CreateController(ctx, Controller{Name: "기본"})
	if err != nil {
		t.Fatal(err)
	}
	find := func() TowerSummary {
		t.Helper()
		towers, err := f.svc.Towers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, tw := range towers {
			if tw.ID == tower.ID {
				return tw
			}
		}
		t.Fatal("tower missing")
		return TowerSummary{}
	}
	if err := f.svc.SetMain(ctx, tower.ID, "", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty provider: %v", err)
	}
	if err := f.svc.SetMain(ctx, "ctl_none", "claude", "opus"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown tower: %v", err)
	}
	for i := 0; i < 2; i++ { // the same choice again changes nothing
		if err := f.svc.SetMain(ctx, tower.ID, "claude", "opus"); err != nil {
			t.Fatal(err)
		}
	}
	if tw := find(); tw.MainProvider != "claude" || tw.MainModel != "opus" {
		t.Fatalf("tower %+v", tw.Controller)
	}
	events, err := f.svc.TowerEvents(ctx, tower.ID, 20)
	if err != nil {
		t.Fatal(err)
	}
	set := 0
	for _, e := range events {
		if e.Kind == "controller.main_set" {
			set++
		}
	}
	if set != 1 {
		t.Fatalf("main_set events: %d", set)
	}
	if err := f.svc.SetMain(ctx, tower.ID, "claude", "sonnet"); err != nil {
		t.Fatalf("another model of the same service: %v", err)
	}
	if err := f.svc.SetMain(ctx, tower.ID, "codex", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("replacing the service: %v", err)
	}
	if tw := find(); tw.MainProvider != "claude" || tw.MainModel != "sonnet" {
		t.Fatalf("main replaced: %+v", tw.Controller)
	}
}
