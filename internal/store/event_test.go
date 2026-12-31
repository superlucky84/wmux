package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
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

func TestTrioStorageCompatibility(t *testing.T) {
	home := t.TempDir()
	type oldTeam struct{ Designer, Reviewer EventModel }
	duo := EventTeam{}.Defaults()
	trio := duo
	trio.Developer = EventModel{Provider: "codex", Model: "dev"}
	for _, team := range []EventTeam{duo, trio} {
		tower, err := NewEventTower(home, "team", home, false, team)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(tower.ID, "trio-") != team.Trio() {
			t.Fatal(tower.ID)
		}
		var bookmark struct{ Team oldTeam }
		_, err = ReadPrivateJSON(eventPath(home, tower.ID), &bookmark)
		if (err != nil) != team.Trio() {
			t.Fatal("legacy bookmark", bookmark, err)
		}
		data, err := json.Marshal(team)
		if err != nil {
			t.Fatal(err)
		}
		var old oldTeam
		if err = json.Unmarshal(data, &old); (err != nil) != team.Trio() {
			t.Fatal("legacy console", old, err)
		}
		if !team.Trio() && old != (oldTeam{duo.Designer, duo.Reviewer}) {
			t.Fatal(old)
		}
	}
	got := EventTowers(home)
	if len(got) != 2 || got[0].Team != duo || got[1].Team != trio {
		t.Fatal(got)
	}
	var restored EventTeam
	if err := json.Unmarshal([]byte(`{"Designer":{"Provider":"codex"},"Developer":{"Provider":"codex","Model":"dev"},"Reviewer":{"Provider":"claude"}}`), &restored); err != nil || restored != trio {
		t.Fatal(restored, err)
	}
	broken := got[1]
	broken.Team = duo
	if broken.Save(home) == nil {
		t.Fatal("trio downgrade accepted")
	}
	if err := WritePrivateJSON(eventPath(home, broken.ID), broken); err != nil {
		t.Fatal(err)
	}
	if len(EventTowers(home)) != 1 {
		t.Fatal("malformed trio loaded")
	}
	for _, raw := range []string{`[]`, `[{"Role":"designer","Provider":"codex"},{"Role":"developer"},{"Role":"reviewer","Provider":"claude"}]`} {
		if json.Unmarshal([]byte(raw), &restored) == nil {
			t.Fatal(raw)
		}
	}
}

func TestCrossReviewStorage(t *testing.T) {
	home := t.TempDir()
	m := EventModel{Provider: "codex"}
	team := EventTeam{Designer: m, Developer: m, CrossReview: true}
	tower, e := NewEventTower(home, "cross", home, false, team)
	if e != nil || !strings.HasPrefix(tower.ID, "cross-") || len(team.Roles()) != 2 {
		t.Fatal(tower, e)
	}
	got := EventTowers(home)
	if len(got) != 1 || got[0] != tower {
		t.Fatal(got)
	}
	tower.Team = EventTeam{}.Defaults()
	if tower.Save(home) == nil {
		t.Fatal("mode changed")
	}
	team.Reviewer = m
	if team.Validate() == nil {
		t.Fatal("extra reviewer")
	}
	team.Reviewer = EventModel{}
	team.Developer = EventModel{}
	if team.Validate() == nil {
		t.Fatal("missing B")
	}
}

func TestEventEffort(t *testing.T) {
	team := EventTeam{}.Defaults()
	data, _ := json.Marshal(team)
	if strings.Contains(string(data), "Effort") {
		t.Fatal(string(data))
	}
	for _, tc := range []struct{ provider, level, args string }{
		{"codex", "xhigh", `--config model_reasoning_effort="xhigh"`},
		{"claude", "high", "--effort high"},
		{"antigravity", "none", "--effort none"},
	} {
		team.Designer = EventModel{Provider: tc.provider, Effort: tc.level}
		if err := team.Validate(); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(team.Designer.EffortArgs(), " "); got != tc.args {
			t.Fatal(got)
		}
		data, err := json.Marshal(team)
		var saved EventTeam
		if err != nil || json.Unmarshal(data, &saved) != nil || saved != team {
			t.Fatal(string(data), err)
		}
	}
	for _, bad := range []EventModel{{Provider: "codex", Effort: "max"}, {Provider: "claude", Effort: "none"}, {Provider: "antigravity", Effort: "--help"}} {
		team.Designer = bad
		if team.Validate() == nil {
			t.Fatal(bad)
		}
	}
}

func TestEffortRequiresNewReader(t *testing.T) {
	pair := EventTeam{}.Defaults()
	pair.Designer.Effort = "high"
	trio := pair
	trio.Developer = pair.Reviewer
	cross := EventTeam{Designer: pair.Designer, Developer: pair.Reviewer, CrossReview: true}
	for _, team := range []EventTeam{pair, trio, cross} {
		data, err := json.Marshal(team)
		var roles []EventRole
		if err != nil || json.Unmarshal(data, &roles) != nil || len(roles) != 1 || roles[0].Role != "effort-v1" {
			t.Fatal(string(data))
		}
		var got EventTeam
		if json.Unmarshal(data, &got) != nil || got != team {
			t.Fatal(got)
		}
	}
}
