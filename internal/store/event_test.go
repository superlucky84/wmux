package store

import (
	"path/filepath"
	"testing"
)

func TestEventTeamCompatibility(t *testing.T) {
	home := t.TempDir()
	if err := WritePrivateJSON(filepath.Join(home, "event-towers", "duo-old.json"), map[string]string{"ID": "duo-old", "Name": "existing"}); err != nil {
		t.Fatal(err)
	}
	got := EventTowers(home)
	if len(got) != 1 || got[0].Team.Designer.Provider != "codex" || got[0].Team.Reviewer.Provider != "claude" {
		t.Fatal(got)
	}
	for _, bad := range []EventModel{{Provider: "unknown"}, {Provider: "claude", Model: "--help"}, {Provider: "codex", Model: "a\nb"}, {Provider: "codex", Model: "a b"}} {
		team := got[0].Team
		team.Reviewer = bad
		if _, err := NewEventTower(home, "test", home, false, team); err == nil {
			t.Fatal(bad)
		}
	}
	if len(EventTowers(home)) != 1 {
		t.Fatal("unexpected bookmark")
	}
}

func TestDeveloperModelValidation(t *testing.T) {
	team := EventTeam{}.Defaults()
	if team.Trio() || len(team.Roles()) != 2 {
		t.Fatal(team)
	}
	for _, bad := range []EventModel{{Model: "opus"}, {Provider: "unknown"}, {Provider: "codex", Model: "--help"}} {
		team.Developer = bad
		if team.Validate() == nil {
			t.Fatal(bad)
		}
	}
}
