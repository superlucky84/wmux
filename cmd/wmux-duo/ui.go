//go:build duo

package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"time"
	"unicode"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/store"
)

type option struct{ title, action, value string }
type connected struct {
	roles []daemon.DuoRole
	err   error
}
type returned struct{ err error }
type eventUI struct {
	recovery                                         bool
	ctx                                              context.Context
	record                                           store.EventTower
	home                                             string
	team                                             *daemon.Duo
	flow                                             *flow
	roles                                            []daemon.DuoRole
	page, notice, folder, action, arg, back, preview string
	width, height, cursor, scroll                    int
	input                                            textinput.Model
	lastError                                        string
	selected                                         []string
	items                                            []option
	busy                                             string
	cancel                                           context.CancelFunc
	wg                                               sync.WaitGroup
}

func runEventUI(ctx context.Context, home, id string) error {
	lock, err := store.LockEventTower(home, id)
	if err != nil {
		return err
	}
	defer lock.Close()
	var t store.EventTower
	for _, candidate := range store.EventTowers(home) {
		if candidate.ID == id {
			t = candidate
			break
		}
	}
	if t.ID == "" {
		return errors.New("등록된 관제탑을 찾을 수 없습니다")
	}
	if pane := os.Getenv("TMUX_PANE"); pane != "" {
		if err = exec.Command("tmux", "set-option", "-p", "-t", pane, "@wmux_tower", id).Run(); err != nil {
			return err
		}
		defer exec.Command("tmux", "set-option", "-p", "-u", "-t", pane, "@wmux_tower").Run()
	}
	team, openErr := openEventTeam(ctx, home, &t)
	if team != nil {
		defer team.Close()
	}
	ctx, cancel := context.WithCancel(ctx)
	m := newEventUI(ctx, t, team)
	m.home = home
	if openErr != nil {
		m.recovery = true
		m.lastError = "협업 팀을 열지 못했습니다.\n" + openErr.Error() + "\n\nEsc 후 화면을 닫고 목록에서 다시 열거나 등록만 해제할 수 있습니다. 실행 중인 세션과 파일은 유지됩니다.\n팀 폴더  " + t.TeamHome
		m.menu()
		m.choose(option{action: "error"})
	}
	_, err = tea.NewProgram(m, tea.WithContext(ctx)).Run()
	cancel()
	m.wg.Wait()
	return err
}
func openEventTeam(ctx context.Context, home string, t *store.EventTower) (*daemon.Duo, error) {
	fresh := t.TeamHome == ""
	if fresh {
		tmp, e := os.MkdirTemp("/tmp", "wmux-team-")
		if e != nil {
			return nil, e
		}
		t.TeamHome, e = filepath.EvalSymlinks(tmp)
		if e != nil {
			return nil, e
		}
		if t.Demo {
			t.Project = t.TeamHome
		}
		if err := t.Save(home); err != nil {
			return nil, err
		}
	}
	if t.Demo {
		info, err := os.Stat(t.TeamHome)
		if err != nil || !info.IsDir() || t.TeamHome != t.Project {
			return nil, errors.New("데모 폴더를 확인할 수 없습니다")
		}
		return nil, nil
	}
	project := ""
	if fresh {
		project = t.Project
	}
	team, err := daemon.OpenDuoWithTeam(ctx, t.TeamHome, project, t.Team)
	if err != nil {
		return nil, err
	}
	if team.Project() != t.Project {
		team.Close()
		return nil, errors.New("프로젝트 경로가 변경됐습니다")
	}
	return team, nil
}

func newEventUI(ctx context.Context, t store.EventTower, team *daemon.Duo) *eventUI {
	m := &eventUI{ctx: ctx, record: t, team: team, flow: newFlow(t.Project), width: 100, height: 30}
	m.flow.mode = t.Team.Mode()
	m.menu()
	return m
}
func (m *eventUI) Init() tea.Cmd {
	if m.team == nil {
		return nil
	}
	return m.connect(false)
}
func (m *eventUI) work(label string, fn func(context.Context) tea.Msg) tea.Cmd {
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancel = cancel
	m.busy = label
	m.wg.Add(1)
	return func() tea.Msg { defer m.wg.Done(); defer cancel(); return fn(ctx) }
}
func (m *eventUI) connect(retry bool) tea.Cmd {
	return m.work("역할별 연결 확인 중", func(ctx context.Context) tea.Msg {
		var e error
		if m.record.Team.HasEffort() {
			e = preflightTeam(ctx, m.team.Team())
		}
		if e == nil {
			e = m.team.Start(ctx)
		}
		if e == nil && retry {
			e = m.team.RetryPair(ctx)
		}
		rs, err := m.team.Status(ctx)
		// Agy can be running before its input box is painted. Poll only for startup.
		deadline := time.Now().Add(5 * time.Second)
		for !retry && e == nil && err == nil && time.Now().Before(deadline) && slices.ContainsFunc(rs, func(r daemon.DuoRole) bool { return r.Provider == "antigravity" && !r.Connected }) {
			select {
			case <-ctx.Done():
				return connected{rs, ctx.Err()}
			case <-time.After(350 * time.Millisecond):
				rs, err = m.team.Status(ctx)
			}
		}
		return connected{rs, errors.Join(e, err)}
	})
}
func (m *eventUI) dispatch() tea.Cmd {
	f := *m.flow
	var check func(context.Context) error
	if !m.record.Demo {
		check = teamCheck(m.team)
	}
	title := m.roleTitle(f.pending.Role)
	if m.record.Team.CrossReview && f.pending.Role != reviewer {
		if f.pending.Role == designer {
			title = "A 설계 작성"
		} else {
			title = "B 구현"
		}
	}
	return m.work(title+" · "+f.label(), func(ctx context.Context) tea.Msg {
		return runStep(ctx, m.team, check, f, f.pending, f.prompt())
	})
}
func (m *eventUI) set(page string) {
	m.page = page
	m.preview = ""
	m.cursor = 0
	m.scroll = 0
	m.items = nil
	m.notice = ""
}
func (m *eventUI) add(title, action, value string) {
	m.items = append(m.items, option{title, action, value})
}
func (m *eventUI) connected() bool {
	return m.record.Demo || len(m.roles) == len(m.record.Team.Roles()) && !slices.ContainsFunc(m.roles, func(r daemon.DuoRole) bool { return !r.Connected })
}

func (m *eventUI) menu() {
	m.set("menu")
	f := m.flow
	ready := m.connected()
	if f.limitReached {
		m.add("마지막 반려 사유와 검토 기록 읽기", "read", "")
	} else if m.lastError != "" {
		m.add("마지막 오류와 적용 내역 보기", "error", "")
	}
	if m.recovery {
		m.add("화면 닫기 · 목록 유지", "close", "")
		m.add("목록에서 등록만 해제", "forget", "")
		return
	}
	if ready && f.ticket == "" {
		m.add("새 설계 시작", "goal", "")
		m.add("기존 IMPLEMENT.md 선택", "plans", "")
	}
	if f.ticket != "" {
		if !f.canAdvance() && f.index+1 < len(f.phases) {
			m.add("테스트 통과 · 다음 Phase 선택", "tested", "")
		}
		for i, p := range f.phases {
			if f.canAdvance() && i > f.index {
				m.add("진행  "+strings.TrimPrefix(p.title, "## "), "phase", p.number)
			}
		}
		if f.stage() == implement {
			m.add("테스트 통과 · 작업 완료", "finish", "")
		}
		m.add("검토한 파일과 리뷰 읽기", "read", "")
		if f.stage() != "plan" {
			title := "수정 요청"
			if f.stage() == implement {
				title = "테스트 반려 · 수정 요청"
			}
			m.add(title, "note", "")
		}
		m.add("현재 작업 취소", "discard", "")
	}
	if !m.record.Demo {
		m.add("연결 다시 확인", "retry", "")
		for _, r := range m.roles {
			if r.Pane != "" {
				m.add(m.roleTitle(r.Role)+" "+r.Provider+" 창 열기  ·  안쪽 분리 Ctrl+B → Ctrl+B → d (기본값)", "attach", r.Pane)
			}
		}
	}
	m.add("관제탑 종료 및 목록에서 제거", "stop", "")
}
func (m *eventUI) edit(page, placeholder string) {
	m.set(page)
	m.input = textinput.New()
	m.input.Prompt = "› "
	m.input.Placeholder = placeholder
	m.input.SetWidth(max(8, m.width-10))
	m.input.Focus()
}
func (m *eventUI) confirm(action, arg string) {
	m.back = m.page
	m.set("confirm")
	m.action = action
	m.arg = arg
}
func (m *eventUI) browse(plans bool) {
	if plans {
		m.set("plans")
	} else {
		m.set("files")
		m.add(fmt.Sprintf("선택한 %d개 파일 승인하기", len(m.selected)), "submit", "")
		m.add("새 파일 추가", "new", "")
	}
	if m.folder != "" {
		m.add("..  상위 폴더", "dir", filepath.Dir(m.folder))
	}
	root, e := os.OpenRoot(m.record.Project)
	if e != nil {
		m.notice = e.Error()
		return
	}
	defer root.Close()
	entries, e := fs.ReadDir(root.FS(), filepath.Join(".", m.folder))
	if e != nil {
		m.notice = e.Error()
		return
	}
	for _, d := range entries {
		n := d.Name()
		if strings.HasPrefix(n, ".") || strings.Contains(n, "|") || strings.IndexFunc(n, unicode.IsControl) >= 0 || d.Type()&os.ModeSymlink != 0 {
			continue
		}
		path := filepath.Join(m.folder, n)
		switch {
		case d.IsDir():
			m.add(n+"/", "dir", path)
		case strings.EqualFold(n, "IMPLEMENT.md"):
			if plans {
				m.add("계획 열기  "+n, "plan", path)
			}
		case !plans && !strings.EqualFold(path, designFile) && d.Type().IsRegular():
			mark := "[ ] "
			if slices.Contains(m.selected, path) {
				mark = "[✓] "
			}
			m.add(mark+n, "file", path)
		}
	}
	if len(m.items) == 0 {
		m.notice = "IMPLEMENT.md가 없습니다. Esc로 돌아가세요."
	}
}
func (m *eventUI) choose(o option) tea.Cmd {
	switch o.action {
	case "close":
		return tea.Quit
	case "goal":
		m.edit("goal", "구현할 목표를 입력하세요")
	case "note":
		m.edit("note", "수정 의견을 입력하세요")
	case "plans":
		m.folder = ""
		m.browse(true)
	case "dir":
		m.folder = o.value
		if m.folder == "." {
			m.folder = ""
		}
		m.browse(m.page == "plans")
	case "phase":
		m.arg = o.value
		m.folder = ""
		m.selected = nil
		if m.record.Demo {
			m.selected = []string{"hello.txt", "expected.txt"}
		}
		m.browse(false)
	case "new":
		m.edit("new", "파일 이름")
	case "file":
		i := m.cursor
		if j := slices.Index(m.selected, o.value); j >= 0 {
			m.selected = slices.Delete(m.selected, j, j+1)
		} else {
			m.selected = append(m.selected, o.value)
		}
		m.browse(false)
		m.cursor = min(i, len(m.items)-1)
	case "plan":
		if e := m.flow.plan(o.value); e != nil {
			m.notice = e.Error()
			break
		}
		m.menu()
	case "submit":
		if len(m.selected) == 0 {
			m.notice = "대상 파일을 선택하세요."
			break
		}
		m.confirm("approve", m.arg)
	case "error":
		m.set("read")
		m.preview = m.lastError
	case "read":
		m.set("review")
		m.preview = m.reviewText()
	case "retry":
		return m.connect(true)
	case "attach":
		m.confirm("attach", o.value)
	default:
		m.confirm(o.action, "")
	}
	return nil
}

// Wrap before quoting so a continuation line cannot look like a decision.
func quoteReview(text string, width int) string {
	wrapped := ansi.Hardwrap(clean(text), max(1, width-2), true)
	return "│ " + strings.ReplaceAll(wrapped, "\n", "\n│ ")
}

func (m *eventUI) reviewText() string {
	f := m.flow
	w := max(16, m.width-6)
	var b strings.Builder
	if f.limitReached {
		b.WriteString("자동 수정 3회 도달 · 작업 중단\n마지막 반려 사유\n")
	} else {
		b.WriteString("최근 리뷰\n")
	}
	b.WriteString(quoteReview(f.feedback, w))
	b.WriteString("\n\n")
	writeNotes := func(title string, history []reviewNote) {
		if len(history) == 0 {
			return
		}
		fmt.Fprintf(&b, "── %s 검토 기록 ──\n", title)
		for _, note := range history {
			source := map[string]string{designer: "A", developer: "B", "user": "사용자"}[note.Source]
			decision := "수정 요청"
			if note.Decision == "approve" {
				decision = "승인"
			}
			fmt.Fprintf(&b, "%s · %s\n%s\n", source, decision, quoteReview(note.Feedback, w))
		}
		b.WriteString("\n")
	}
	writeNotes("설계", f.designReviews)
	writeNotes("현재 Phase", f.phaseReviews)
	files := f.files
	if len(files) == 0 {
		files = []fileGrant{f.approved}
	}
	for _, g := range files {
		fmt.Fprintf(&b, "── %s ──\n%s\n", g.path, g.before)
	}
	return b.String()
}

func (m *eventUI) confirmNow() tea.Cmd {
	var e error
	switch m.action {
	case "approve":
		if e = m.flow.checkTicket(m.flow.ticket); e == nil {
			e = m.flow.next(m.arg, m.selected)
		}
	case "attach":
		cmd := exec.Command("tmux", "-S", m.team.Socket(), "attach-session", "-t", m.arg)
		cmd.Env = append(os.Environ(), "TMUX=", "TMUX_PANE=")
		return tea.ExecProcess(cmd, func(err error) tea.Msg { return returned{err} })
	case "forget":
		if m.recovery {
			if e = m.record.Forget(m.home); e == nil {
				return tea.Quit
			}
		}
	case "stop":
		if m.team != nil {
			e = m.team.Stop(m.ctx)
		}
		if e == nil {
			e = m.record.Forget(m.home)
		}
		if e == nil {
			return tea.Quit
		}
	case "discard":
		m.flow.stop("취소됨")
	case "design":
		e = m.flow.begin(m.arg)
	default:
		e = m.flow.decide(m.action, m.flow.ticket, m.arg)
	}
	m.menu()
	if e != nil {
		m.notice = e.Error()
		return nil
	}
	if m.flow.pending.ID != "" {
		return m.dispatch()
	}
	return nil
}
func (m *eventUI) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = v.Width
		if m.page == "review" {
			m.preview = m.reviewText()
		}
		m.height = v.Height
		m.input.SetWidth(max(8, v.Width-10))
		return m, nil
	case connected:
		m.cancel = nil
		m.busy = ""
		m.roles = v.roles
		m.menu()
		if v.err != nil {
			m.notice = v.err.Error()
		}
		return m, nil
	case returned:
		if v.err != nil {
			m.notice = v.err.Error()
			return m, nil
		}
		return m, m.connect(false)
	case result:
		m.cancel = nil
		m.busy = ""
		if v.event != m.flow.pending {
			m.menu()
			return m, nil
		}
		err := v.err
		if err == nil {
			err = m.flow.accept(m.ctx, v.event, v.answer)
		}
		if err != nil {
			m.flow.stop("작업 중단")
			if m.flow.limitReached {
				m.lastError = ""
				return m, m.choose(option{action: "read"})
			}
			m.lastError = err.Error()
			m.set("read")
			m.preview = m.lastError
			return m, nil
		}
		if m.flow.pending.ID != "" {
			return m, m.dispatch()
		}
		m.menu()
		return m, nil
	}
	k, isKey := msg.(tea.KeyPressMsg)
	key := ""
	if isKey {
		key = k.String()
	}
	if key == "ctrl+c" && m.cancel == nil {
		return m, tea.Quit
	}
	if m.cancel != nil {
		if key == "ctrl+c" || key == "esc" {
			m.cancel()
			m.busy = "중단 처리 중"
			m.flow.stop("중단됨")
		}
		return m, nil
	}
	if key == "esc" {
		switch {
		case m.page == "new":
			m.browse(false)
		case m.page == "confirm" && m.back == "files":
			m.browse(false)
		case m.page == "confirm" && (m.back == "goal" || m.back == "note"):
			m.page = m.back
		default:
			m.menu()
		}
		return m, nil
	}
	if m.page == "goal" || m.page == "note" || m.page == "new" {
		if key == "enter" {
			value := m.input.Value()
			if m.page != "new" {
				value = strings.TrimSpace(value)
			}
			if strings.TrimSpace(value) == "" {
				m.notice = "내용을 입력하세요"
				return m, nil
			}
			switch m.page {
			case "goal":
				m.confirm("design", value)
			case "note":
				m.confirm("revise", value)
			case "new":
				path := filepath.Join(m.folder, value)
				g, e := grant(m.record.Project, implement, path)
				if e != nil || g.exists || filepath.Base(value) != value || strings.Contains(value, "|") || strings.EqualFold(value, "IMPLEMENT.md") {
					m.notice = "새 파일 이름을 확인하세요"
					break
				}
				if !slices.Contains(m.selected, path) {
					m.selected = append(m.selected, path)
				}
				m.browse(false)
			}
			return m, nil
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
	if m.page == "files" && key == "ctrl+s" {
		return m, m.choose(option{action: "submit"})
	}
	if m.page == "confirm" && key == "y" {
		return m, m.confirmNow()
	}
	if m.page == "read" || m.page == "review" || m.page == "confirm" {
		switch key {
		case "down", "j":
			m.scroll++
		case "up", "k":
			m.scroll = max(0, m.scroll-1)
		case "pgdown":
			m.scroll += max(1, m.height-12)
		case "pgup":
			m.scroll = max(0, m.scroll-m.height+12)
		}
		return m, nil
	}
	switch key {
	case "up", "k":
		m.cursor = max(0, m.cursor-1)
	case "down", "j":
		m.cursor = min(max(0, len(m.items)-1), m.cursor+1)
	case "enter", "space", " ":
		if m.cursor < len(m.items) {
			return m, m.choose(m.items[m.cursor])
		}
	}
	return m, nil
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' {
			return ' '
		}
		return r
	}, s)
}
func (m *eventUI) roleTitle(role string) string {
	if m.record.Team.CrossReview {
		switch role {
		case designer:
			return "A 설계·구현 리뷰"
		case developer:
			return "B 구현·설계 리뷰"
		case reviewer:
			if m.flow.stage() == design {
				return "B 설계 리뷰"
			}
			return "A 구현 리뷰"
		}
	}
	if role == developer {
		return "개발자"
	}
	if role == designer && m.record.Team.Trio() {
		return "설계자"
	}
	if role == designer {
		return "설계·구현"
	}
	return "리뷰"
}
func (m *eventUI) View() tea.View {
	w := max(16, m.width-6)
	teal := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#53DDC8"))
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94A3B8"))
	gold := lipgloss.NewStyle().Foreground(lipgloss.Color("#FBBF24"))
	mode := fmt.Sprintf("이벤트 협업  /  %d인 실험", len(m.record.Team.Roles()))
	if m.record.Team.CrossReview {
		mode = "이벤트 협업  /  2인 교차 리뷰"
	}
	if m.record.Demo {
		mode = "이벤트 협업  /  데모 · 모델 호출 없음"
	}
	lines := []string{teal.Render(mode + "    " + clean(m.record.Name)), muted.Render(ansi.Truncate(clean(m.record.Project), w, "…"))}
	for _, r := range m.roles {
		lines = append(lines, m.roleTitle(r.Role)+"  ·  "+(store.EventModel{Provider: r.Provider, Model: r.Model, Effort: r.Effort}).String()+"  "+clean(r.Reason))
	}
	f := m.flow
	label, state := strings.TrimPrefix(f.label(), "## "), f.state
	switch label {
	case "plan":
		label = "작업 선택"
		if m.recovery {
			state = "연결 실패"
		} else if state == "작업 잠금" && m.connected() {
			state = "시작 준비 완료"
		}
	case "design":
		label = "설계"
	}
	lines = append(lines, "", teal.Render(clean(label)+"   "+state)+fmt.Sprintf("   자동 수정 %d/3", f.revisions))
	if f.feedback != "" {
		lines = append(lines, ansi.Truncate("리뷰   "+strings.Join(strings.Fields(clean(f.feedback)), " "), w, "…"))
	}
	hint := "↑↓ 선택   Enter 열기   Esc 뒤로   prefix+v 관제탑 목록"
	var body []string
	switch {
	case m.busy != "":
		body = []string{gold.Render(clean(m.busy))}
		hint = "Esc 작업 중단"
	case m.page == "confirm":
		title := map[string]string{"forget": "등록만 해제 · 실행 중인 세션과 파일은 유지", "attach": "역할 창 열기", "tested": "현재 Phase를 직접 테스트하고 통과했습니까?", "design": "설계 생성 · DUO_DESIGN.md 전체 교체", "approve": "Phase 승인 · 지정한 파일 전체 교체", "revise": "수정 요청 · 같은 범위의 파일 전체 교체", "stop": "팀 종료 및 목록에서 제거 · 파일은 유지", "discard": "현재 작업과 승인 취소", "finish": "직접 테스트 완료"}[m.action]
		detail := m.arg
		if m.action == "revise" {
			detail = fmt.Sprintf("파일 %q\n%s", filePaths(f.files), m.arg)
		}
		if m.action == "approve" {
			detail = fmt.Sprintf("Phase %s · 파일 %q", m.arg, m.selected)
		}
		if m.action == "attach" {
			detail = "기본 설정에서 Ctrl+B, Ctrl+B, d 순서로 안쪽 tmux만 분리합니다.\n설정을 바꿨다면 바깥 tmux의 prefix와 send-prefix 키로 안쪽 prefix를 전달한 뒤 안쪽 분리 키를 누르세요."
		}
		if m.action == "tested" {
			detail = "통과하면 다음 Phase를 선택할 수 있습니다. 실패했다면 Esc 후 테스트 반려를 선택하세요."
		}
		body = []string{gold.Render(title)}
		if !m.record.Demo && (m.action == "approve" || m.action == "design" || m.action == "revise") {
			if m.record.Team.CrossReview {
				body = append(body, "A와 B의 작업에 설계 및 현재 Phase의 검토 기록을 함께 보냅니다.")
			}
			body = append(body, "별도 모델 호출에 목표·계획·대상 파일을 보냅니다.\n연결용 대화 이력은 전달하지 않습니다.")
		}
		body = append(body, clean(detail))
		hint = "y 확인   Esc 취소   ↑↓ 스크롤"
	case m.page == "goal" || m.page == "note" || m.page == "new":
		body = []string{m.input.View()}
		hint = "Enter 계속   Esc 취소"
	case m.page == "read" || m.page == "review":
		body = []string{clean(m.preview)}
		hint = "↑↓ / PgUp PgDn 스크롤   Esc 돌아가기"
	default:
		if m.page == "files" || m.page == "plans" {
			lines = append(lines, "폴더  /"+clean(m.folder))
			if m.page == "files" {
				hint = "↑↓ 이동   Enter 선택   Ctrl+S 승인 화면   Esc 뒤로"
				lines = append(lines, ansi.Truncate("선택  "+clean(strings.Join(m.selected, " · ")), w, "…"))
			}
		}
		visible := max(1, m.height-len(lines)-6)
		start := max(0, m.cursor-visible+1)
		for i := start; i < min(len(m.items), start+visible); i++ {
			s := ansi.Truncate(clean(m.items[i].title), w-3, "…")
			if i == m.cursor {
				body = append(body, teal.Render("› "+s))
			} else {
				body = append(body, "  "+s)
			}
		}
	}
	rows := strings.Split(ansi.Hardwrap(strings.Join(body, "\n"), w, true), "\n")
	n := max(1, m.height-len(lines)-6)
	start := min(m.scroll, max(0, len(rows)-n))
	lines = append(lines, "")
	lines = append(lines, rows[start:min(len(rows), start+n)]...)
	lines = append(lines, "", gold.Render(ansi.Truncate(strings.Join(strings.Fields(clean(m.notice)), " "), w, "…")), muted.Render(ansi.Truncate(hint, w, "…")))
	v := tea.NewView(lipgloss.NewStyle().Padding(1, 2).MaxWidth(m.width).MaxHeight(m.height).Render(strings.Join(lines, "\n")))
	v.AltScreen = true
	return v
}
