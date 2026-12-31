//go:build duo

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/superlucky84/wmux/internal/store"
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
	if e := f.accept(t.Context(), r, reply{Body: "## Phase 1 — design v1"}); e != nil {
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
	if b, _ := os.ReadFile(filepath.Join(f.root, designFile)); string(b) != "## Phase 1 — design v1" {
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
	send(reply{Body: "## Phase 1 — final"})
	send(reply{Verdict: "approve"})
	code := f.ticket
	if f.decide("approve", "other", "1 main.go") == nil {
		t.Fatal("incorrect ticket")
	}
	must(f.decide("approve", code, "1 main.go"))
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
		send(reply{Body: "## Phase 1 — design"})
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
			if f.decide("approve", f.ticket, "1 main.go") == nil {
				t.Fatal("stale")
			}
		} else {
			must(f.decide("approve", f.ticket, "1 main.go"))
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

func TestPhaseWork(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "IMPLEMENT.md")
	if e := os.WriteFile(path, []byte("## Phase 0 — initial\n~~~\n## Phase 1 — fake\n~~~\n## Phase 2 — work\nbody\n## Phase 3 — next"), 0600); e != nil {
		t.Fatal(e)
	}
	f := newFlow(root)
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(f.plan("IMPLEMENT.md"))
	for _, arg := range []string{"1 a", "2 IMPLEMENT.md", "2 a | a", "2 a | ../escape"} {
		if f.decide("approve", f.ticket, arg) == nil {
			t.Fatal(arg)
		}
	}
	must(f.decide("approve", f.ticket, "2 a | b"))
	if !strings.Contains(f.prompt(), "Phase 2") || !strings.Contains(f.prompt(), "body") {
		t.Fatal(f.prompt())
	}
	send := func(a reply) { t.Helper(); must(f.accept(t.Context(), f.pending, a)) }
	files := reply{Files: map[string]string{"a": "one", "b": "two"}}
	for i := 0; i < 3; i++ {
		send(files)
		if f.pending.Role != reviewer || !strings.Contains(f.prompt(), "two") {
			t.Fatal(f.prompt())
		}
		send(reply{Verdict: "revise", Feedback: "again"})
	}
	send(files)
	send(reply{Verdict: "approve"})
	must(f.decide("revise", f.ticket, "manual"))
	if f.revisions != 3 {
		t.Fatal("budget reset")
	}
	send(files)
	send(reply{Verdict: "approve"})
	if f.decide("approve", f.ticket, "2 c") == nil {
		t.Fatal("same phase")
	}
	if f.decide("approve", f.ticket, "3 c") == nil {
		t.Fatal("advanced without testing")
	}
	old := f.ticket
	must(f.decide("tested", old, ""))
	if f.decide("approve", old, "3 c") == nil {
		t.Fatal("old ticket reused")
	}
	must(f.decide("approve", f.ticket, "3 c"))
	if f.revisions != 0 {
		t.Fatal("new phase budget")
	}
	must(os.WriteFile(path, []byte("changed"), 0600))
	if f.accept(t.Context(), f.pending, reply{Body: "no"}) == nil {
		t.Fatal("changed plan")
	}
}
func TestNoPhaseTimeout(t *testing.T) {
	root := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		f := newFlow(root)
		if e := f.begin("goal"); e != nil {
			t.Fatal(e)
		}
		time.Sleep(9 * time.Hour)
		if e := f.accept(t.Context(), f.pending, reply{Body: "## Phase 1 — demo"}); e != nil {
			t.Fatal(e)
		}
		if e := f.accept(t.Context(), f.pending, reply{Verdict: "approve"}); e != nil {
			t.Fatal(e)
		}
		time.Sleep(10 * time.Hour)
		if e := f.decide("approve", f.ticket, "1 test.go"); e != nil {
			t.Fatal(e)
		}
	})
}

func TestPhaseRejectsUnexpectedFilesBeforeWriting(t *testing.T) {
	for _, changed := range []bool{false, true} {
		f := newFlow(t.TempDir())
		must := func(e error) {
			t.Helper()
			if e != nil {
				t.Fatal(e)
			}
		}
		must(os.WriteFile(filepath.Join(f.root, "IMPLEMENT.md"), []byte("## Phase 1 — work"), 0600))
		must(f.plan("IMPLEMENT.md"))
		must(f.decide("approve", f.ticket, "1 a | b"))
		files := map[string]string{"a": "a", "other": "b"}
		if changed {
			files = map[string]string{"a": "a", "b": "b"}
			must(os.WriteFile(filepath.Join(f.root, "b"), []byte("user"), 0600))
		}
		if e := f.accept(t.Context(), f.pending, reply{Files: files}); e == nil {
			t.Fatal("unexpected write")
		}
		if _, err := os.Stat(filepath.Join(f.root, "a")); !os.IsNotExist(err) {
			t.Fatal("partial write")
		}
	}
}

func TestTrioRevisions(t *testing.T) {
	f := newFlow(t.TempDir())
	f.mode = store.EventTrio
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	submit := func(role string, a reply) {
		t.Helper()
		if f.pending.Role != role {
			t.Fatalf("expected %s, got %+v", role, f.pending)
		}
		check(f.accept(t.Context(), f.pending, a))
	}
	check(f.begin("goal"))
	for _, role := range []string{designer, developer} {
		a := reply{Body: "## Phase 1 — first"}
		if role == developer {
			check(f.decide("approve", f.ticket, "1 out.txt"))
			a = reply{Files: map[string]string{"out.txt": "implementation"}}
		}
		submit(role, a)
		submit(reviewer, reply{Verdict: "revise", Feedback: "fix"})
		submit(role, a)
		submit(reviewer, reply{Verdict: "approve", Feedback: "ok"})
		check(f.decide("revise", f.ticket, "change"))
		submit(role, a)
		submit(reviewer, reply{Verdict: "approve", Feedback: "ok"})
	}
}

func TestTrioExistingPlan(t *testing.T) {
	f := newFlow(t.TempDir())
	f.mode = store.EventTrio
	if err := os.WriteFile(filepath.Join(f.root, "IMPLEMENT.md"), []byte("## Phase 1 — first"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.plan("IMPLEMENT.md"); err != nil {
		t.Fatal(err)
	}
	if err := f.decide("approve", f.ticket, "1 out.txt"); err != nil {
		t.Fatal(err)
	}
	if f.pending.Role != developer {
		t.Fatal(f.pending)
	}
	wrong := f.pending
	wrong.Role = designer
	if f.accept(t.Context(), wrong, reply{Body: "wrong"}) == nil || f.pending.Role != developer {
		t.Fatal("wrong author accepted")
	}
}

// Simulate an incorrectly issued request. The answer matches the pending
// event exactly, so the stage author check must reject it independently.
func TestTrioWrongPendingAuthor(t *testing.T) {
	for _, stage := range []string{design, implement} {
		t.Run(stage, func(t *testing.T) {
			f := newFlow(t.TempDir())
			f.mode = store.EventTrio
			if err := f.begin("goal"); err != nil {
				t.Fatal(err)
			}
			wrong := developer
			if stage == implement {
				if err := f.accept(t.Context(), f.pending, reply{Body: "## Phase 1 — first"}); err != nil {
					t.Fatal(err)
				}
				if err := f.accept(t.Context(), f.pending, reply{Verdict: "approve", Feedback: "ok"}); err != nil {
					t.Fatal(err)
				}
				if err := f.decide("approve", f.ticket, "1 out.txt"); err != nil {
					t.Fatal(err)
				}
				wrong = designer
			}
			target := f.files[0]
			f.pending.Role = wrong
			err := f.accept(t.Context(), f.pending, reply{Body: "unauthorized"})
			if err == nil || err.Error() != "현재 단계 작성자가 아닙니다" {
				t.Fatalf("unexpected response: %v", err)
			}
			if f.pending.ID != "" || f.ticket != "" || target.check() != nil {
				t.Fatal("file changed or workflow advanced")
			}
		})
	}
}

func TestCrossReviewCycle(t *testing.T) {
	f := newFlow(t.TempDir())
	f.mode = store.EventCrossReview
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	submit := func(role, worker string, a reply) {
		t.Helper()
		r := f.pending
		if r.Role != role || r.worker(f.mode) != worker {
			t.Fatalf("wrong worker %+v", r)
		}
		check(f.accept(t.Context(), r, a))
	}
	check(f.begin("test"))
	doc := reply{Body: "## Phase 1 — code\n## Phase 2 — tests"}
	submit(designer, designer, doc)
	submit(reviewer, developer, reply{Verdict: "revise", Feedback: "design-note"})
	submit(designer, designer, doc)
	submit(reviewer, developer, reply{Verdict: "approve", Feedback: "design-final"})
	if f.pending.ID != "" || f.ticket == "" {
		t.Fatal("implementation started without approval")
	}
	check(f.decide("approve", f.ticket, "1 code.txt"))
	if !strings.Contains(f.prompt(), "design-note") || !strings.Contains(f.prompt(), "design-final") {
		t.Fatal(f.prompt())
	}
	submit(developer, developer, reply{Body: "v1"})
	submit(reviewer, designer, reply{Verdict: "revise", Feedback: "code-note"})
	submit(developer, developer, reply{Body: "v2"})
	submit(reviewer, designer, reply{Verdict: "approve", Feedback: "code-final"})
	if f.decide("approve", f.ticket, "2 test.txt") == nil {
		t.Fatal("skipped test gate")
	}
	check(f.decide("revise", f.ticket, "user-note"))
	if !strings.Contains(f.prompt(), "code-note") || !strings.Contains(f.prompt(), "user-note") {
		t.Fatal(f.prompt())
	}
	submit(developer, developer, reply{Body: "v3"})
	submit(reviewer, designer, reply{Verdict: "approve", Feedback: "ok"})
	check(f.decide("tested", f.ticket, ""))
	check(f.decide("approve", f.ticket, "2 test.txt"))
	if f.pending.Role != developer || f.revisions != 0 || strings.Contains(f.prompt(), "code-note") || strings.Contains(f.prompt(), "user-note") || !strings.Contains(f.prompt(), "design-final") {
		t.Fatal(f.prompt())
	}
	submit(developer, developer, reply{Body: "test"})
	if f.accept(t.Context(), f.pending, reply{Verdict: "approve", Body: "overwrite"}) == nil {
		t.Fatal("reviewer wrote")
	}
	if data, e := os.ReadFile(filepath.Join(f.root, "test.txt")); e != nil || string(data) != "test" {
		t.Fatal(string(data), e)
	}
}

func TestCrossReviewExistingPlan(t *testing.T) {
	f := newFlow(t.TempDir())
	f.mode = store.EventCrossReview
	if err := os.WriteFile(filepath.Join(f.root, "IMPLEMENT.md"), []byte("## Phase 1 — run"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.plan("IMPLEMENT.md"); err != nil {
		t.Fatal(err)
	}
	if err := f.decide("approve", f.ticket, "1 output.txt"); err != nil {
		t.Fatal(err)
	}
	if f.pending.Role != developer {
		t.Fatal(f.pending)
	}
	if err := f.accept(t.Context(), f.pending, reply{Body: "done"}); err != nil {
		t.Fatal(err)
	}
	if f.pending.Role != reviewer || f.pending.worker(f.mode) != designer {
		t.Fatal(f.pending)
	}
}

func TestCrossReviewHistoryBounds(t *testing.T) {
	f := newFlow(t.TempDir())
	f.mode = store.EventCrossReview
	if err := f.begin("first"); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 11; i++ {
		f.remember("user", "revise", strings.Repeat("x", i))
	}
	if len(f.designReviews) != 10 || f.designReviews[0].Feedback != "xx" || f.designReviews[9].Feedback != "xxxxxxxxxxx" {
		t.Fatal(f.designReviews)
	}
	exact := strings.Repeat("가", 1365) + "a"
	f.remember(developer, "approve", exact)
	if f.designReviews[9].Feedback != exact {
		t.Fatal("exact fit truncated")
	}
	if err := f.accept(t.Context(), f.pending, reply{Body: "## Phase 1 — first"}); err != nil {
		t.Fatal(err)
	}
	full := strings.Repeat("한", 1400) + "마지막의견"
	if err := f.accept(t.Context(), f.pending, reply{Verdict: "revise", Feedback: full}); err != nil {
		t.Fatal(err)
	}
	short := f.designReviews[9].Feedback
	if short != strings.Repeat("한", 1364)+"…" || len(short) > 4096 || f.feedback != full || !strings.Contains(f.prompt(), full) {
		t.Fatal("history truncation or latest feedback failure")
	}
	f.stop("stop")
	if err := f.begin("second"); err != nil {
		t.Fatal(err)
	}
	if len(f.designReviews) != 0 || len(f.phaseReviews) != 0 || f.feedback != "" || strings.Contains(f.prompt(), "마지막의견") {
		t.Fatal("previous history retained")
	}
}
