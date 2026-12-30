package store

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

// EventTower is a picker bookmark. Membership and pending approvals stay out of the normal daemon.
type EventTower struct {
	Team                        EventTeam
	ID, Name, Project, TeamHome string
	Demo                        bool
}

type EventModel struct{ Provider, Model string }
type EventTeam struct{ Designer, Developer, Reviewer EventModel }

type EventRole struct {
	Role string
	EventModel
}

func (t EventTeam) Trio() bool { return t.Developer != (EventModel{}) }

func (t EventTeam) Roles() []EventRole {
	roles := []EventRole{{"designer", t.Designer}}
	if t.Trio() {
		roles = append(roles, EventRole{"developer", t.Developer})
	}
	return append(roles, EventRole{"reviewer", t.Reviewer})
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
	for _, m := range t.Roles() {
		if m.Executable() == "" || (m.Model != "" && !eventModelID.MatchString(m.Model)) {
			return errors.New("지원하지 않는 협업 서비스 또는 모델입니다")
		}
	}
	return nil
}
func (m EventModel) String() string {
	if m.Model == "" {
		return m.Provider + " (기본값)"
	}
	return m.Provider + " / " + m.Model
}

func IsEventTower(id string) bool      { return strings.HasPrefix(id, "duo-") && filepath.Base(id) == id }
func eventPath(home, id string) string { return filepath.Join(home, "event-towers", id+".json") }
func (t EventTower) Save(home string) error {
	if !IsEventTower(t.ID) || !filepath.IsAbs(home) {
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
	t := EventTower{ID: "duo-" + rand.Text(), Name: name, Demo: demo}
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
			if !t.Demo {
				t.Team = t.Team.Defaults()
			}
			towers = append(towers, t)
		}
	}
	return towers
}
