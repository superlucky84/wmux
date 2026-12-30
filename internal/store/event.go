package store

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// EventTower is a picker bookmark. Membership and pending approvals stay out of the normal daemon.
type EventTower struct {
	ID, Name, Project, TeamHome string
	Demo                        bool
}

func IsEventTower(id string) bool      { return strings.HasPrefix(id, "duo-") && filepath.Base(id) == id }
func eventPath(home, id string) string { return filepath.Join(home, "event-towers", id+".json") }
func (t EventTower) Save(home string) error {
	if !IsEventTower(t.ID) || !filepath.IsAbs(home) {
		return errors.New("invalid tower")
	}
	return WritePrivateJSON(eventPath(home, t.ID), t)
}
func (t EventTower) Forget(home string) error {
	if !IsEventTower(t.ID) || !filepath.IsAbs(home) {
		return errors.New("invalid tower")
	}
	return os.Remove(eventPath(home, t.ID))
}
func NewEventTower(home, name, project string, demo bool) (EventTower, error) {
	t := EventTower{ID: "duo-" + rand.Text(), Name: name, Demo: demo}
	if !demo {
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
			towers = append(towers, t)
		}
	}
	return towers
}
