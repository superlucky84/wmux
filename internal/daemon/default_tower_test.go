package daemon

import (
	"context"
	"testing"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers/fake"
)

// A first start with no tower makes one ordinary tower (sharing off, no main, no tmux server); later starts and
// state folders that already have towers make none (RQ-53).
func TestDefaultTowerIsMadeOnlyWhenThereIsNone(t *testing.T) {
	ctx := context.Background()
	home := shortHome(t)
	withDefault := func(d *Daemon) { d.DefaultTower = "기본" }
	r := start(t, home, fake.New(), withDefault)
	towers, err := r.d.Service().Towers(ctx)
	if err != nil || len(towers) != 1 {
		t.Fatalf("towers after the first start: %d %v", len(towers), err)
	}
	tw := towers[0]
	if tw.Name != "기본" || tw.SharingEnabled || tw.MainProvider != "" || tw.TmuxServer != "" {
		t.Fatalf("default tower %+v", tw.Controller)
	}
	r.stop()

	r = start(t, home, fake.New(), withDefault)
	if towers, _ := r.d.Service().Towers(ctx); len(towers) != 1 || towers[0].ID != tw.ID {
		t.Fatalf("a restart made another tower: %+v", towers)
	}
	r.stop()

	// An existing user's towers are left as they are.
	other := shortHome(t)
	r = start(t, other, fake.New())
	mine, err := r.d.Service().CreateController(ctx, controller.Controller{Name: "모든 에이전트"})
	if err != nil {
		t.Fatal(err)
	}
	r.stop()
	r = start(t, other, fake.New(), withDefault)
	if towers, _ := r.d.Service().Towers(ctx); len(towers) != 1 || towers[0].ID != mine.ID {
		t.Fatalf("default tower made next to an existing one: %+v", towers)
	}

	// Without the option (tests, embedders) no tower is made.
	r = start(t, shortHome(t), fake.New())
	if towers, _ := r.d.Service().Towers(ctx); len(towers) != 0 {
		t.Fatalf("tower made without DefaultTower: %+v", towers)
	}
}
