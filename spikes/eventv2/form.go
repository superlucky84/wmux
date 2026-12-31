package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/superlucky84/wmux/internal/store"
)

type setupForm struct {
	path          string
	p             plan
	docs          preview
	editor        textinput.Model
	focus, width  int
	notice        string
	ready, legacy bool
}

const (
	projectField = iota
	folderField
	phaseField
	sourceField
	firstAgent
	createField = firstAgent + 9
)

func newSetup(path, project string) *setupForm {
	f := &setupForm{path: path, width: 88, p: plan{Version: 1, Project: project, Folder: filepath.Join(project, "docs", "autonomous-tower"), External: true, Builder: store.EventModel{Provider: "codex"}, Reviewer: store.EventModel{Provider: "claude"}}}
	f.editor = textinput.New()
	f.editor.CharLimit = 2048
	f.refresh()
	f.edit()
	return f
}

func (f *setupForm) Init() tea.Cmd { return nil }
func (f *setupForm) agent(i int) *store.EventModel {
	return []*store.EventModel{&f.p.Designer, &f.p.Builder, &f.p.Reviewer}[(i-firstAgent)/3]
}
func (f *setupForm) field() *string {
	switch f.focus {
	case projectField:
		return &f.p.Project
	case folderField:
		return &f.p.Folder
	}
	if f.focus >= firstAgent && f.focus < createField && (f.focus-firstAgent)%3 == 1 {
		return &f.agent(f.focus).Model
	}
	return nil
}
func (f *setupForm) refresh() {
	v, err := inspectPlan(f.p)
	f.docs = v
	f.notice = ""
	if err != nil {
		f.notice = err.Error()
		return
	}
	if f.p.Phase == "" {
		f.p.Phase = v.Phases[0].Number
	}
}
func (f *setupForm) edit() {
	f.editor.Blur()
	if field := f.field(); field != nil {
		f.editor.SetWidth(max(12, f.width-22))
		f.editor.SetValue(*field)
		f.editor.CursorEnd()
		f.editor.Focus()
	}
}
func (f *setupForm) move(delta int) {
	f.focus = (f.focus + delta + createField + 1) % (createField + 1)
	if f.p.External && f.focus >= firstAgent && f.focus < firstAgent+3 {
		if delta < 0 {
			f.focus = sourceField
		} else {
			f.focus = firstAgent + 3
		}
	}
	f.edit()
}
func cycle(options []string, current string, delta int) string {
	idx := slices.Index(options, current)
	if idx < 0 {
		return options[0]
	}
	return options[(idx+delta+len(options))%len(options)]
}
func (f *setupForm) choose(delta int) {
	switch f.focus {
	case phaseField:
		var numbers []string
		for _, v := range f.docs.Phases {
			numbers = append(numbers, v.Number)
		}
		if len(numbers) > 0 {
			f.p.Phase = cycle(numbers, f.p.Phase, delta)
		}
	case sourceField:
		f.p.External = !f.p.External
		f.p.Designer = store.EventModel{}
		if !f.p.External {
			f.p.Designer.Provider = "codex"
		}
	default:
		if f.focus < firstAgent || f.focus >= createField {
			return
		}
		m := f.agent(f.focus)
		switch (f.focus - firstAgent) % 3 {
		case 0:
			*m = store.EventModel{Provider: cycle([]string{"codex", "claude", "antigravity"}, m.Provider, delta)}
		case 2:
			m.Effort = cycle(store.EventEfforts(m.Provider), m.Effort, delta)
		}
	}
}
func (f *setupForm) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		f.width = max(32, size.Width)
		f.editor.SetWidth(max(12, f.width-22))
		return f, nil
	}
	if k, ok := msg.(tea.KeyPressMsg); ok {
		key := k.String()
		switch key {
		case "ctrl+c", "esc":
			return f, tea.Quit
		case "f2":
			f.legacy = true
			return f, tea.Quit
		case "f3":
			p, err := readPlan(f.path)
			if err != nil {
				f.notice = "저장된 구성 없음 · " + err.Error()
				return f, nil
			}
			f.p = p
			f.focus = phaseField
			f.refresh()
			f.edit()
			return f, nil
		case "enter", "tab", "down", "shift+tab", "up":
			if f.focus == projectField || f.focus == folderField {
				f.refresh()
			}
			if key == "enter" && f.focus == createField {
				if err := savePlan(f.path, f.p, f.docs); err != nil {
					f.refresh()
					f.notice = err.Error()
					f.focus = phaseField
					f.edit()
					return f, nil
				}
				f.ready = true
				return f, tea.Quit
			}
			if key == "up" || key == "shift+tab" {
				f.move(-1)
			} else {
				f.move(1)
			}
			return f, nil
		case "left", "right":
			if f.field() == nil {
				if key == "left" {
					f.choose(-1)
				} else {
					f.choose(1)
				}
				return f, nil
			}
		}
	}
	if field := f.field(); field != nil {
		var cmd tea.Cmd
		f.editor, cmd = f.editor.Update(msg)
		next := f.editor.Value()
		if next != *field {
			if f.focus >= firstAgent {
				f.agent(f.focus).Effort = ""
			} else {
				f.docs = preview{}
				f.p.Phase = ""
			}
			*field = next
		}
		return f, cmd
	}
	return f, nil
}
func (f *setupForm) View() tea.View {
	accent := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#53DDC8"))
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94A3B8"))
	field := func(i int, s string) string {
		if f.focus == i {
			if f.field() != nil {
				return f.editor.View()
			}
			return accent.Render("‹ " + printable(s) + " ›")
		}
		if s == "" {
			s = "기본값"
		}
		return printable(s)
	}
	phase := "단계 선택 필요"
	for i, v := range f.docs.Phases {
		if v.Number == f.p.Phase {
			phase = fmt.Sprintf("%d/%d  %s", i+1, len(f.docs.Phases), v.Title)
		}
	}
	source := "새 설계자 D"
	if f.p.External {
		source = "일반 관제탑 A 연결 · 이번 실험의 모의 세션"
	}
	lines := []string{accent.Render("wmux   /   이벤트 V2     문서로 시작"), muted.Render("격리 미리보기 · 실제 모델 호출 없음 · 구현 잠금"), "",
		"프로젝트   " + field(projectField, f.p.Project), "문서 폴더  " + field(folderField, f.p.Folder)}
	for _, s := range f.docs.Files {
		lines = append(lines, "  "+muted.Render(s))
	}
	lines = append(lines, "Phase      "+field(phaseField, phase), "설계자     "+field(sourceField, source), "", muted.Render("역할       서비스    /    모델 ID (직접 입력)    /    추론 요청"))
	for idx, title := range []string{"설계자 D", "구현자 B", "리뷰어 C"} {
		if idx == 0 && f.p.External {
			lines = append(lines, "설계자 A   기존 설정 유지")
			continue
		}
		i := firstAgent + 3*idx
		m := f.agent(i)
		label := m.Effort
		if label == "" {
			label = "기본값"
		}
		if f.focus == i+1 {
			lines = append(lines, title+"   "+field(i+1, m.Model))
			continue
		}
		lines = append(lines, title+"   "+field(i, m.Provider)+"  /  "+field(i+1, m.Model)+"  /  "+field(i+2, label))
	}
	lines = append(lines, "", field(createField, "구성 저장 후 모의 팀 열기")+"    ·    실제 적용값 미확인", printable(f.notice), muted.Render("Tab ↑↓ 이동 · ←→ 선택 · Enter 다음/생성 · Esc 취소"), muted.Render("F3 최근 구성 불러오기 · F2 이전 연결 실험"))
	for i, s := range lines {
		lines[i] = ansi.Truncate(s, f.width-1, "…")
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	return v
}

func choosePlan() (*plan, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	f := newSetup(filepath.Join(dir, "wmux-event-v2-preview", "last.json"), cwd)
	if _, err = tea.NewProgram(f).Run(); err != nil {
		return nil, err
	}
	if f.legacy {
		return nil, nil
	}
	if !f.ready {
		return nil, errCancelled
	}
	f.p.reports = filepath.Join(dir, "wmux-event-v2-preview", "reports")
	return &f.p, nil
}

var errCancelled = errors.New("취소")
