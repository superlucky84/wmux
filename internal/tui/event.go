package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/superlucky84/wmux/internal/store"
)

func unregisterMessage(name string) string {
	return fmt.Sprintf("이벤트 관제탑 %q의 목록 등록만 해제할까요?\n\n실행 중인 세션과 파일은 유지됩니다. 해제하면 이 목록에서 다시 연결할 수 없습니다.\n팀을 종료하려면 협업 화면에서 종료를 선택하세요.", name)
}
func eventChooser(provider string) *mainChooser {
	c := newMainChooser(true)
	c.providers = []mainProviderOption{{"codex", "Codex"}, {"claude", "Claude"}, {"antigravity", "Antigravity"}}
	if provider == "claude" {
		c.providerIdx = 1
	}
	return c
}
func eventRoleLine(c *mainChooser, title string, focus, width int) string {
	provider := c.options()[c.providerIdx].label
	model := c.selectedModel()
	if model == "" {
		model = "기본값"
	}
	p := c.selectedProvider()
	suffix := fmt.Sprintf(" %d/%d", c.modelIdx+1, len(c.modelChoices()))
	if c.loadingProv[p] {
		suffix = " 목록 확인 중…"
	} else if c.modelErr[p] != "" {
		suffix = " 목록 조회 실패"
	} else if _, ok := c.models[p]; !ok {
		suffix = ""
	}
	effort := eventSelection(c).Effort
	if effort == "" {
		effort = "기본값"
	} else if !slices.ContainsFunc(c.models[c.selectedProvider()].Models, func(m modelChoice) bool { return m.ID != "" && m.ID == c.selectedModel() && len(m.Efforts) > 0 }) {
		effort += " (모델 지원 미확인)"
	}
	level := " " + chooserPrefix(focus == 2) + chooserChip("추론 "+effort, true, focus == 2)
	return ansi.Truncate(title+"  "+chooserPrefix(focus == 0)+chooserChip(provider, true, focus == 0)+"  "+chooserPrefix(focus == 1)+chooserChip(model, true, focus == 1)+dim(suffix), max(1, width-ansi.StringWidth(level)), "…") + level
}
func eventLevels(c *mainChooser) []string {
	levels := store.EventEfforts(c.selectedProvider())
	for _, model := range c.models[c.selectedProvider()].Models {
		if model.ID != "" && model.ID == c.selectedModel() && len(model.Efforts) > 0 {
			return slices.DeleteFunc(levels, func(level string) bool { return level != "" && !slices.Contains(model.Efforts, level) })
		}
	}
	return levels
}

func eventSelection(c *mainChooser) store.EventModel {
	return store.EventModel{Provider: c.selectedProvider(), Model: c.selectedModel(), Effort: eventLevels(c)[c.eventEffort]}
}

// Run the companion's isolated checks before persisting an immutable team.
// On failure the picker keeps the entire form editable.
func checkEventTeam(bin string, team store.EventTeam) error {
	data, err := json.Marshal(team)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "check-team")
	cmd.Stdin = bytes.NewReader(data)
	if out, err := cmd.CombinedOutput(); err != nil {
		reason := strings.TrimSpace(string(out))
		if reason == "" {
			reason = err.Error()
		}
		return fmt.Errorf("설정 확인 실패 · %s", reason)
	}
	return nil
}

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
		if t.Team.Trio() {
			mode += " · 3인"
		} else if t.Team.CrossReview {
			mode += " · 교차 리뷰"
		}
		label := "◆ " + t.Name + "  [" + mode + "]"
		if t.Team.CrossReview {
			label += "  A 설계·구현 리뷰 " + t.Team.Designer.String() + "  B 구현·설계 리뷰 " + t.Team.Developer.String() + "  " + shortProject(t.Project)
		} else if !t.Demo {
			label += "  설계 " + t.Team.Designer.String()
			if t.Team.Trio() {
				label += "  개발 " + t.Team.Developer.String()
			}
			label += "  리뷰 " + t.Team.Reviewer.String() + "  " + shortProject(t.Project)
		}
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

func (f *towerCreateForm) eventRoles() []*mainChooser {
	if f.eventMode == store.EventTrio {
		return []*mainChooser{f.roles[0], f.developer, f.roles[1]}
	}
	return f.roles[:]
}

func (p *Picker) eventKey(msg tea.Msg) tea.Cmd {
	f := p.create
	key, ok := msg.(tea.KeyPressMsg)
	if ok {
		switch commandKey(key) {
		case "f3", "ctrl+t", "ctrl+r":
			if f.kind == 1 {
				target := store.EventTrio
				if commandKey(key) == "ctrl+r" {
					target = store.EventCrossReview
				}
				if f.eventMode == target {
					target = store.EventPair
				}
				f.eventMode = target
				f.focus = 0
				f.project.Blur()
				f.err = ""
				return f.name.Focus()
			}
			return nil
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
			if f.kind != 1 {
				return nil
			}
			step := 1
			if commandKey(key) == "up" || commandKey(key) == "shift+tab" {
				step = -1
			}
			fields := 2 + 3*len(f.eventRoles())
			f.focus = (f.focus + step + fields) % fields
			f.name.Blur()
			f.project.Blur()
			switch f.focus {
			case 0:
				return f.name.Focus()
			case 1:
				return f.project.Focus()
			}
			return f.eventRoles()[(f.focus-2)/3].load(p.backend)
		case "enter":
			name := strings.TrimSpace(f.name.Value())
			if name == "" || strings.IndexFunc(name, unicode.IsControl) >= 0 {
				f.err = "관제탑 이름을 입력하세요."
				return nil
			}
			bin := eventBinary(p.cfg.Binary)
			if bin == "" {
				f.err = "이벤트 협업 실행 파일이 없는 빌드입니다."
				return nil
			}
			f.busy = true
			team := store.EventTeam{Designer: eventSelection(f.roles[0]), Reviewer: eventSelection(f.roles[1])}
			if f.eventMode == store.EventTrio {
				team.Developer = eventSelection(f.developer)
			} else if f.eventMode == store.EventCrossReview {
				team.CrossReview = true
				team.Developer = eventSelection(f.roles[1])
				team.Reviewer = store.EventModel{}
			}
			project, demo := strings.TrimSpace(f.project.Value()), f.kind == 2
			return func() tea.Msg {
				if !demo && team.HasEffort() {
					if err := checkEventTeam(bin, team); err != nil {
						return eventCreated{err: err}
					}
				}
				t, e := store.NewEventTower(p.cfg.Home, name, project, demo, team)
				return eventCreated{t, e}
			}
		}
	}
	if f.focus >= 2 {
		if ok {
			c := f.eventRoles()[(f.focus-2)/3]
			switch (f.focus - 2) % 3 {
			case 0:
				if c.providerKey(commandKey(key)) {
					c.eventEffort = 0
					return c.load(p.backend)
				}
			case 1:
				old := c.modelIdx
				c.modelKey(commandKey(key))
				if c.modelIdx != old {
					c.eventEffort = 0
				}
			case 2:
				n := len(eventLevels(c))
				switch commandKey(key) {
				case "left", "h":
					c.eventEffort = (c.eventEffort + n - 1) % n
				case "right", "l", " ", "space":
					c.eventEffort = (c.eventEffort + 1) % n
				}
			}
		}
		return nil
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
