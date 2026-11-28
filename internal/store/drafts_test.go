//go:build unix

package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDraftsArePrivateAtomicAndPerTower(t *testing.T) {
	home := filepath.Join(t.TempDir(), "state")
	drafts := Drafts(home)
	first := Draft{Text: "한글 초안", Cursor: 2}
	if err := drafts.Save("ctl_a", first); err != nil {
		t.Fatal(err)
	}
	drafts.Save("ctl_b", Draft{Text: "다른 탑", Cursor: 0})
	if got := mode(t, filepath.Join(home, "drafts")); got != 0o700 {
		t.Fatalf("drafts directory mode %04o", got)
	}
	if got := mode(t, filepath.Join(home, "drafts", "ctl_a.json")); got != 0o600 {
		t.Fatalf("draft mode %04o", got)
	}
	entries, _ := os.ReadDir(filepath.Join(home, "drafts"))
	if len(entries) != 2 {
		t.Fatalf("leftover files: %v", entries)
	}
	if err := drafts.Save("ctl_a", Draft{Text: "수정", Cursor: 2}); err != nil {
		t.Fatal(err)
	}
	if b, ok, _ := drafts.Load("ctl_b"); !ok || b.Text != "다른 탑" {
		t.Fatal("saving one tower changed another")
	}
	if err := drafts.Delete("ctl_a"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := drafts.Load("ctl_a"); ok {
		t.Fatal("deleted draft loaded")
	}
	if err := drafts.Delete("ctl_a"); err != nil {
		t.Fatalf("deleting a missing draft: %v", err)
	}
}

func TestDraftInputIsChecked(t *testing.T) {
	drafts := Drafts(filepath.Join(t.TempDir(), "state"))
	for _, id := range []string{"../escape", "a/b", "", "ctl a"} {
		if err := drafts.Save(id, Draft{Text: "x"}); err == nil {
			t.Errorf("id %q accepted", id)
		}
	}
	if err := drafts.Save("ctl_a", Draft{Text: "한글", Cursor: 3}); err == nil {
		t.Error("cursor beyond the text accepted")
	}
	if err := drafts.Save("ctl_a", Draft{Text: "한글", Cursor: 2}); err != nil {
		t.Errorf("cursor at the end refused: %v", err)
	}
}
