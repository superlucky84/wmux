package controller

import (
	"errors"
	"testing"
)

func aliasesOf(sessions []SessionSummary) []string {
	out := make([]string, len(sessions))
	for i, s := range sessions {
		out[i] = s.Alias
	}
	return out
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSessionSortModesAndManualMove(t *testing.T) {
	f := newFixture(t)
	tower := f.tower("ops")
	a := f.invite(tower, "A")
	b := f.invite(tower, "B")
	c := f.invite(tower, "C")
	d := f.invite(tower, "D")

	// Set tmux session names and project roots.
	if changed, err := f.svc.SetSessionTmuxName(f.ctx, tower, a.SessionID, "beta"); err != nil || !changed {
		t.Fatalf("set tmux A: changed=%v err=%v", changed, err)
	}
	if changed, err := f.svc.SetSessionTmuxName(f.ctx, tower, a.SessionID, "beta"); err != nil || changed {
		t.Fatalf("no-op set tmux A: changed=%v err=%v", changed, err)
	}
	_, _ = f.svc.SetSessionTmuxName(f.ctx, tower, b.SessionID, "alpha")
	_, _ = f.svc.SetSessionTmuxName(f.ctx, tower, c.SessionID, "beta")
	_ = f.svc.SetProjectRoot(f.ctx, a.SessionID, "/work/z-app")
	_ = f.svc.SetProjectRoot(f.ctx, b.SessionID, "/work/a-app")
	_ = f.svc.SetProjectRoot(f.ctx, c.SessionID, "/work/z-app")

	assertOrder := func(wantSort SessionSort, want ...string) {
		t.Helper()
		snap, err := f.svc.Snapshot(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if snap.Towers[0].SessionSort != wantSort {
			t.Fatalf("session_sort = %q, want %q", snap.Towers[0].SessionSort, wantSort)
		}
		got := aliasesOf(snap.Towers[0].Sessions)
		if !sameStrings(got, want) {
			t.Fatalf("sort %s: got %v, want %v", wantSort, got, want)
		}
	}

	// Default created order.
	assertOrder(SessionSortCreated, "A", "B", "C", "D")

	// Invalid mode rejected.
	if err := f.svc.SetSessionSort(f.ctx, tower, SessionSort("invalid")); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid sort accepted: %v", err)
	}

	// Group by tmux session: alpha -> beta (A, C in created order) -> empty (D) last.
	if err := f.svc.SetSessionSort(f.ctx, tower, SessionSortTmux); err != nil {
		t.Fatal(err)
	}
	assertOrder(SessionSortTmux, "B", "A", "C", "D")

	// Group by project root: a-app -> z-app (A, C) -> empty (D) last.
	if err := f.svc.SetSessionSort(f.ctx, tower, SessionSortProject); err != nil {
		t.Fatal(err)
	}
	assertOrder(SessionSortProject, "B", "A", "C", "D")

	// Switching to manual seeds sort_order from the current displayed order without jumping.
	if err := f.svc.SetSessionSort(f.ctx, tower, SessionSortManual); err != nil {
		t.Fatal(err)
	}
	assertOrder(SessionSortManual, "B", "A", "C", "D")

	// MoveSession moves D to index 0.
	alias, idx, err := f.svc.MoveSession(f.ctx, tower, d.SessionID, 0)
	if err != nil || alias != "D" || idx != 0 {
		t.Fatalf("MoveSession D->0: alias=%q idx=%d err=%v", alias, idx, err)
	}
	assertOrder(SessionSortManual, "D", "B", "A", "C")

	// Moving from tmux mode transitions cleanly into manual based on the tmux-grouped order.
	if err := f.svc.SetSessionSort(f.ctx, tower, SessionSortTmux); err != nil {
		t.Fatal(err)
	}
	assertOrder(SessionSortTmux, "B", "A", "C", "D")
	if _, idx, err := f.svc.MoveSession(f.ctx, tower, c.SessionID, -5); err != nil || idx != 0 {
		t.Fatalf("MoveSession C->clamped 0 from tmux mode: idx=%d err=%v", idx, err)
	}
	assertOrder(SessionSortManual, "C", "B", "A", "D")

	// Inviting a new session while temporarily in tmux mode must NOT wipe saved manual order when returning to manual.
	if err := f.svc.SetSessionSort(f.ctx, tower, SessionSortTmux); err != nil {
		t.Fatal(err)
	}
	e := f.invite(tower, "E")
	_, _ = f.svc.SetSessionTmuxName(f.ctx, tower, e.SessionID, "alpha")
	if err := f.svc.SetSessionSort(f.ctx, tower, SessionSortManual); err != nil {
		t.Fatal(err)
	}
	assertOrder(SessionSortManual, "C", "B", "A", "D", "E")

	// Clamping high index and no-op MoveSession in manual mode.
	if _, idx, err := f.svc.MoveSession(f.ctx, tower, c.SessionID, 99); err != nil || idx != 4 {
		t.Fatalf("MoveSession C->clamped end: idx=%d err=%v", idx, err)
	}
	assertOrder(SessionSortManual, "B", "A", "D", "E", "C")
	evBefore := f.count("SELECT count(*) FROM events WHERE kind = 'session.moved'")
	if _, idx, err := f.svc.MoveSession(f.ctx, tower, c.SessionID, 4); err != nil || idx != 4 {
		t.Fatalf("no-op MoveSession: idx=%d err=%v", idx, err)
	}
	if f.count("SELECT count(*) FROM events WHERE kind = 'session.moved'") != evBefore {
		t.Fatal("no-op MoveSession emitted duplicate event")
	}
}

func TestRecentSortPutsWhatWaitsThenNewRepliesThenTheLatestReplyFirst(t *testing.T) {
	f := newFixture(t)
	tower := f.tower("ops")
	refs := map[string]SessionRef{}
	for _, alias := range []string{"A", "B", "C", "D", "E", "F", "G"} {
		refs[alias] = f.invite(tower, alias)
	}
	reply := func(alias, id string, seen bool) {
		t.Helper()
		f.capture(tower, f.start(tower, refs[alias]), id, "답변")
		f.observe(tower, refs[alias], "idle-"+id, ActivityIdle, "", false)
		if seen {
			if err := f.svc.MarkSessionSeen(f.ctx, tower, refs[alias].SessionID, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	reply("A", "r1", true)
	reply("B", "r2", false)
	reply("C", "r3", false)
	reply("F", "r4", true) // the newest reply, but already read
	f.observe(tower, refs["D"], "ask", ActivityWaitingPermission, "", false)
	if _, err := f.svc.Exclude(f.ctx, tower, refs["G"], "test"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetSessionSort(f.ctx, tower, SessionSortRecent); err != nil {
		t.Fatal(err)
	}
	check := func(step string, want ...string) {
		t.Helper()
		towers, err := f.svc.Towers(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got := aliasesOf(towers[0].Sessions); !sameStrings(got, want) {
			t.Fatalf("%s: got %v, want %v", step, got, want)
		}
		// Places change by themselves, so each number stays with its session: `!3` never turns into another one.
		for _, s := range towers[0].Sessions {
			if want := int(s.Alias[0]-'A') + 1; s.Number != want {
				t.Fatalf("%s: %s has number %d, want %d", step, s.Alias, s.Number, want)
			}
		}
	}
	check("order", "D", "C", "B", "F", "A", "E", "G")
	f.observe(tower, refs["D"], "go", ActivityWorking, "", false)
	check("after the permission was answered", "C", "B", "F", "A", "D", "E", "G")
	if err := f.svc.MarkSessionSeen(f.ctx, tower, refs["C"].SessionID, "r3"); err != nil {
		t.Fatal(err)
	}
	check("after C was read", "B", "F", "C", "A", "D", "E", "G")

	// Moving a session by hand starts from the order on screen.
	if _, _, err := f.svc.MoveSession(f.ctx, tower, refs["C"].SessionID, 1); err != nil {
		t.Fatal(err)
	}
	towers, err := f.svc.Towers(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := aliasesOf(towers[0].Sessions); towers[0].SessionSort != SessionSortManual || !sameStrings(got, []string{"B", "C", "F", "A", "D", "E", "G"}) {
		t.Fatalf("manual order from recent: %s %v", towers[0].SessionSort, got)
	}
	if n := towers[0].Sessions[1].Number; n != 2 {
		t.Fatalf("numbers follow the shown order in manual mode: got %d", n)
	}
}
