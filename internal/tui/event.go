package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/superlucky84/wmux/internal/store"
)

func eventBinary(binary string) string {
	if !filepath.IsAbs(binary) {
		return ""
	}
	dir := filepath.Dir(binary)
	for _, path := range []string{filepath.Join(dir, "wmux-duo"), filepath.Join(dir, "..", "libexec", "wmux-duo")} {
		if st, e := os.Stat(path); e == nil && st.Mode().IsRegular() && st.Mode()&0111 != 0 {
			return path
		}
	}
	return ""
}
func eventRows(events []store.EventTower, query string) []pickerRow {
	var rows []pickerRow
	for _, t := range events {
		mode := "이벤트 협업"
		if t.Demo {
			mode += " · 데모"
		}
		label := "◆ " + t.Name + "  [" + mode + "]  Codex + Claude  " + shortProject(t.Project)
		if strings.Contains(strings.ToLower(label), query) {
			rows = append(rows, pickerRow{id: "tower:" + t.ID, towerID: t.ID, header: true, label: label})
		}
	}
	return rows
}

type eventCreated struct {
	tower store.EventTower
	err   error
}

func (p *Picker) eventKey(msg tea.Msg) tea.Cmd {
	f := p.create
	if key, ok := msg.(tea.KeyPressMsg); ok {
		switch commandKey(key) {
		case "f2", "ctrl+e":
			f.kind = (f.kind + 1) % 3
			f.focus = 0
			f.err = ""
			f.project.Blur()
			if f.kind == 1 && f.project.Value() == "" {
				path, _ := os.Getwd()
				if p.cfg.CallerPane != "" {
					ctx, cancel := context.WithTimeout(context.Background(), time.Second)
					defer cancel()
					if cwd, e := p.mover.Run(ctx, "display-message", "-p", "-t", p.cfg.CallerPane, "#{pane_current_path}"); e == nil && strings.TrimSpace(cwd) != "" {
						path = strings.TrimSuffix(cwd, "\n")
					}
				}
				f.project.SetValue(path)
			}
			return f.name.Focus()
		case "esc":
			p.create = nil
			return nil
		case "up", "down", "tab", "shift+tab":
			if f.kind == 1 && f.focus == 0 {
				f.focus = 1
				f.name.Blur()
				return f.project.Focus()
			}
			f.focus = 0
			f.project.Blur()
			return f.name.Focus()
		case "enter":
			name := strings.TrimSpace(f.name.Value())
			if name == "" || strings.IndexFunc(name, unicode.IsControl) >= 0 {
				f.err = "관제탑 이름을 입력하세요."
				return nil
			}
			if eventBinary(p.cfg.Binary) == "" {
				f.err = "이벤트 협업 실행 파일이 없는 빌드입니다."
				return nil
			}
			f.busy = true
			project, demo := strings.TrimSpace(f.project.Value()), f.kind == 2
			return func() tea.Msg {
				t, e := store.NewEventTower(p.cfg.Home, name, project, demo)
				return eventCreated{t, e}
			}
		}
	}
	var cmd tea.Cmd
	if f.focus == 1 {
		f.project, cmd = f.project.Update(msg)
	} else {
		f.name, cmd = f.name.Update(msg)
	}
	return cmd
}
func (p *Picker) eventArgs(id string) ([]string, error) {
	bin := eventBinary(p.cfg.Binary)
	if bin == "" {
		return nil, errors.New("이벤트 협업 실행 파일이 없습니다")
	}
	return []string{bin, "ui", p.cfg.Home, id}, nil
}
