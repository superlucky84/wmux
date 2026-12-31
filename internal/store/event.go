package store

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
)

// EventTower is a picker bookmark. Membership and pending approvals stay out of the normal daemon.
type EventTower struct {
	Team                        EventTeam
	ID, Name, Project, TeamHome string
	Demo                        bool
}

type EventModel struct {
	Provider, Model string
	Effort          string `json:",omitempty"`
}

// EventEfforts lists CLI requests. The selected model may impose further limits.
func EventEfforts(provider string) []string {
	levels := []string{"", "low", "medium", "high", "xhigh"}
	switch provider {
	case "claude":
		return append(levels, "max")
	case "antigravity":
		return append(levels, "max", "none")
	case "codex":
		return levels
	default:
		return []string{""}
	}
}

// EffortArgs is shared by the interactive session and isolated task runner.
// Callers validate the whole team before launching either process.
func (m EventModel) EffortArgs() []string {
	if m.Effort == "" {
		return nil
	}
	if m.Provider == "codex" {
		return []string{"--config", `model_reasoning_effort="` + m.Effort + `"`}
	}
	return []string{"--effort", m.Effort}
}

type EventTeam struct {
	Designer, Developer, Reviewer EventModel
	CrossReview                   bool
}

type EventMode int

const (
	EventPair EventMode = iota
	EventTrio
	EventCrossReview
)

func (t EventTeam) Mode() EventMode {
	if t.CrossReview {
		return EventCrossReview
	}
	if t.Trio() {
		return EventTrio
	}
	return EventPair
}

type EventRole struct {
	Role string
	EventModel
}

func (t EventTeam) Trio() bool { return !t.CrossReview && t.Developer != (EventModel{}) }

func (t EventTeam) Roles() []EventRole {
	roles := []EventRole{{"designer", t.Designer}}
	if t.CrossReview {
		return append(roles, EventRole{"developer", t.Developer})
	}
	if t.Trio() {
		roles = append(roles, EventRole{"developer", t.Developer})
	}
	return append(roles, EventRole{"reviewer", t.Reviewer})
}

func (t EventTeam) HasEffort() bool {
	return t.Designer.Effort != "" || t.Developer.Effort != "" || t.Reviewer.Effort != ""
}

// Older readers reject a single-element array. Do not let them silently
// discard a requested effort when reading a bookmark or team.json.
type wireTeam EventTeam
type effortRecord struct {
	Role string
	Team wireTeam
}

// A legacy reader ignores an extra Developer field on an object. An ordered
// role list instead makes it reject both the bookmark and the console config.
func (t EventTeam) MarshalJSON() ([]byte, error) {
	if t.HasEffort() {
		if err := t.Validate(); err != nil {
			return nil, err
		}
		return json.Marshal([]effortRecord{{"effort-v1", wireTeam(t)}})
	}
	if t.CrossReview {
		if err := t.Validate(); err != nil {
			return nil, err
		}
		return json.Marshal([]EventRole{{"designer-code-reviewer", t.Designer}, {"developer-design-reviewer", t.Developer}})
	}
	if t.Trio() {
		return json.Marshal(t.Roles())
	}
	return json.Marshal(struct{ Designer, Reviewer EventModel }{t.Designer, t.Reviewer})
}

func (t *EventTeam) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '[' {
		var roles []EventRole
		if err := json.Unmarshal(data, &roles); err != nil {
			return err
		}
		if len(roles) == 1 && roles[0].Role == "effort-v1" {
			var records []effortRecord
			if err := json.Unmarshal(data, &records); err != nil {
				return err
			}
			next := EventTeam(records[0].Team)
			if !next.HasEffort() {
				return errors.New("추론 설정이 누락됐습니다")
			}
			if err := next.Validate(); err != nil {
				return err
			}
			*t = next
			return nil
		}
		if len(roles) == 2 && roles[0].Role == "designer-code-reviewer" && roles[1].Role == "developer-design-reviewer" {
			next := EventTeam{CrossReview: true, Designer: roles[0].EventModel, Developer: roles[1].EventModel}
			if err := next.Validate(); err != nil {
				return err
			}
			*t = next
			return nil
		}
		if len(roles) != 3 || roles[0].Role != "designer" || roles[1].Role != "developer" || roles[2].Role != "reviewer" {
			return errors.New("3인 협업 역할 구성이 올바르지 않습니다")
		}
		next := EventTeam{Designer: roles[0].EventModel, Developer: roles[1].EventModel, Reviewer: roles[2].EventModel}
		if !next.Trio() {
			return errors.New("개발자 설정이 누락됐습니다")
		}
		if err := next.Validate(); err != nil {
			return err
		}
		*t = next
		return nil
	}
	// Accept the original duo format and pre-release trio objects.
	type legacy struct{ Designer, Developer, Reviewer EventModel }
	var old legacy
	if err := json.Unmarshal(data, &old); err != nil {
		return err
	}
	*t = EventTeam{Designer: old.Designer, Developer: old.Developer, Reviewer: old.Reviewer}
	return nil
}

func (t EventTeam) Defaults() EventTeam {
	if t == (EventTeam{}) {
		return EventTeam{Designer: EventModel{Provider: "codex"}, Reviewer: EventModel{Provider: "claude"}}
	}
	return t
}

var eventModelID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,159}$`)

func (m EventModel) Executable() string {
	switch m.Provider {
	case "codex", "claude":
		return m.Provider
	case "antigravity":
		return "agy"
	}
	return ""
}
func (t EventTeam) Validate() error {
	if t.CrossReview && t.Reviewer != (EventModel{}) {
		return errors.New("교차 리뷰에는 별도 리뷰어를 지정할 수 없습니다")
	}
	for _, m := range t.Roles() {
		if !slices.Contains(EventEfforts(m.Provider), m.Effort) {
			return errors.New("지원하지 않는 추론 수준입니다")
		}
		if m.Executable() == "" || (m.Model != "" && !eventModelID.MatchString(m.Model)) {
			return errors.New("지원하지 않는 협업 서비스 또는 모델입니다")
		}
	}
	return nil
}
func (m EventModel) String() string {
	label := m.Provider + " (기본값)"
	if m.Model != "" {
		label = m.Provider + " / " + m.Model
	}
	if m.Effort != "" {
		label += " · 추론 요청 " + m.Effort
	}
	return label
}

func IsEventTower(id string) bool {
	return (strings.HasPrefix(id, "duo-") || strings.HasPrefix(id, "trio-") || strings.HasPrefix(id, "cross-")) && filepath.Base(id) == id
}
func eventPath(home, id string) string { return filepath.Join(home, "event-towers", id+".json") }
func (t EventTower) matchesMode() bool {
	if strings.HasPrefix(t.ID, "cross-") || t.Team.CrossReview {
		return strings.HasPrefix(t.ID, "cross-") && t.Team.CrossReview && !t.Demo
	}
	return !strings.HasPrefix(t.ID, "trio-") || (!t.Demo && t.Team.Trio())
}
func (t EventTower) Save(home string) error {
	if !IsEventTower(t.ID) || !filepath.IsAbs(home) || !t.matchesMode() {
		return errors.New("invalid tower")
	}
	return WritePrivateJSON(eventPath(home, t.ID), t)
}

// LockEventTower serializes a live screen and a list-only unregister operation.
// Keep the lock file in place so every caller locks the same inode.
func LockEventTower(home, id string) (*os.File, error) {
	if !IsEventTower(id) || !filepath.IsAbs(home) {
		return nil, errors.New("invalid tower")
	}
	dir := filepath.Join(home, "event-towers")
	if err := checkPrivate(dir, true); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, id+".lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, errors.New("열린 협업 화면에서 종료하거나 먼저 화면을 닫으세요")
	}
	return lock, nil
}

func UnregisterEventTower(home, id string) error {
	lock, err := LockEventTower(home, id)
	if err != nil {
		return err
	}
	defer lock.Close()
	return (EventTower{ID: id}).Forget(home)
}

// Forget is called while holding LockEventTower. It never terminates a team.
func (t EventTower) Forget(home string) error {
	if !IsEventTower(t.ID) || !filepath.IsAbs(home) {
		return errors.New("invalid tower")
	}
	return os.Remove(eventPath(home, t.ID))
}
func NewEventTower(home, name, project string, demo bool, team EventTeam) (EventTower, error) {
	prefix := "duo-"
	if !demo && team.CrossReview {
		prefix = "cross-"
	} else if !demo && team.Trio() {
		prefix = "trio-"
	}
	t := EventTower{ID: prefix + rand.Text(), Name: name, Demo: demo}
	if !demo {
		t.Team = team.Defaults()
		if err := t.Team.Validate(); err != nil {
			return t, err
		}
		if !filepath.IsAbs(project) {
			return t, errors.New("프로젝트 절대 경로를 입력하세요")
		}
		path, e := filepath.EvalSymlinks(project)
		if e != nil {
			return t, e
		}
		info, e := os.Stat(path)
		if e != nil || !info.IsDir() {
			return t, errors.New("프로젝트 폴더를 확인하세요")
		}
		t.Project = path
	}
	return t, t.Save(home)
}
func EventTowers(home string) []EventTower {
	if !filepath.IsAbs(home) {
		return nil
	}
	dir := filepath.Join(home, "event-towers")
	if checkPrivate(dir, true) != nil {
		return nil
	}
	files, _ := os.ReadDir(dir)
	var towers []EventTower
	for _, file := range files {
		id, ok := strings.CutSuffix(file.Name(), ".json")
		if !ok || !IsEventTower(id) {
			continue
		}
		var t EventTower
		if found, e := ReadPrivateJSON(eventPath(home, id), &t); found && e == nil && t.ID == id {
			if !t.matchesMode() {
				continue
			}
			if !t.Demo {
				t.Team = t.Team.Defaults()
			}
			towers = append(towers, t)
		}
	}
	return towers
}
