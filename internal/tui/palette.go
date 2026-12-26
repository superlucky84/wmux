package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
)

type paletteItem struct {
	action   string
	title    string
	detail   string
	shortcut string
	slash    string
	keywords string
}

func (t *Tower) paletteItems() []paletteItem {
	selAlias := "선택 없음"
	if s, ok := t.session(t.selected); ok {
		selAlias = s.Alias
	}
	nextTiming := map[controller.ConditionKind]controller.ConditionKind{
		controller.Immediate:    "after_response",
		"after_response":        "after_task_completion",
		"after_task_completion": controller.Immediate,
	}[t.timing]
	pauseTitle, pauseDetail := "자동 전달 일시정지", "이미 넘긴 작업은 유지하고 대기열만 멈춤"
	if t.tower.AutomationPaused {
		pauseTitle, pauseDetail = "자동 전달 재개", "멈춰 있던 대기열을 순서대로 이어 감"
	}
	shareTitle, shareDetail := "에이전트 공유 켜기", "세션끼리 wmux peers·tell·handoff·report·inbox 사용 허용"
	if t.tower.SharingEnabled {
		shareTitle, shareDetail = "에이전트 공유 끄기", "넘기지 않은 자율 메시지를 취소하고 공유 해제"
	}
	mainReadTitle, mainReadDetail := "메인 답변 읽기 켜기 (opt-in)", "세션별 최신 답변(최대 2KB)을 메인 에이전트에 전달 · 기본 꺼짐"
	if t.tower.MainReadReplies {
		mainReadTitle, mainReadDetail = "메인 답변 읽기 끄기", "메인 에이전트에 세션 답변 원문을 전달하지 않음"
	}
	autoCompSec := t.tower.AutoCompleteAfterSec
	if autoCompSec <= 0 {
		autoCompSec = controller.DefaultAutoCompleteAfterSec
	}
	autoCompTitle := "작업 자동 완료 켜기 (opt-in)"
	autoCompDetail := fmt.Sprintf("응답 후 유휴 %d초 지속 시 추정 완료 처리 · 기본 꺼짐 · 기존 대기 작업 미소급", autoCompSec)
	if t.tower.AutoComplete {
		autoCompTitle = fmt.Sprintf("작업 자동 완료 끄기 (현재 유휴 %d초)", autoCompSec)
		autoCompDetail = "수동 완료 확인(y)만 사용하도록 전환"
	}
	detailName := map[detailMode]string{detailReplies: "답변", detailQueue: "대기열", detailPreview: "미리보기"}[t.detail]
	detailFoldTitle := "상세 패널 접기"
	if (t.width >= 120 && !t.detailShown()) || (t.width < 120 && t.focus != focusDetail) {
		detailFoldTitle = "상세 패널 펴기"
	}
	excludeTitle := "선택한 세션 제외 및 목록에서 삭제"
	excludeDetail := "대상: " + selAlias + " (원래 CLI는 유지 · 별칭 즉시 재사용)"
	excludeSlash := "/exclude"
	if s, ok := t.session(t.selected); ok && s.Epoch == 0 {
		excludeTitle = "제외된 세션 목록에서 삭제"
		excludeDetail = "대상: " + selAlias + " (별칭 재사용 가능 · 원래 CLI 유지)"
		excludeSlash = "/remove"
	}
	items := []paletteItem{
		{
			action: "goto", title: "원래 pane으로 바로 이동", detail: "대상: " + selAlias + " (팝업 없이 1-step 이동)",
			shortcut: "Ctrl+O", slash: "/go", keywords: "goto jump pane move open 이동 점프 바로가기",
		},
		{
			action: "attention", title: "주의·새 응답 세션으로 이동", detail: "권한 대기 → 질문 대기 → 오류 → 인계/주의 → 새 응답 순 우선 선택",
			slash: "/attention", keywords: "attention jump urgent permission input error unread 주의 우선 이동 긴급 권한 질문",
		},
		{
			action: "export", title: "마크다운 내보내기 (클립보드 복사)", detail: "현재 답변·최종 보고·활동 로그 복사 (/export [reply|report|log] [파일])",
			slash: "/export", keywords: "export markdown copy save reply report log pr 내보내기 마크다운 복사 저장 답변 보고 로그",
		},
		{
			action: "templates", title: "워크플로우 프리셋 실행", detail: "세션 세트·인계 체인 템플릿 목록 보기 및 제안 생성 (/run <이름> [변수=값])",
			slash: "/run", keywords: "run template preset workflow chain handoff 프리셋 템플릿 워크플로우 체인 실행",
		},
		{
			action: "invite", title: "세션 초대", detail: "실행 중인 tmux pane을 이 관제탑에 추가 (안에서 n으로 새 세션 실행)",
			shortcut: "Ctrl+N", slash: "/invite", keywords: "invite add session pane 초대 추가",
		},
		{
			action: "launch", title: "새 에이전트 세션 실행", detail: "Claude · Codex · Antigravity 새 pane 실행 후 자동 초대",
			slash: "/launch", keywords: "launch new start create claude codex antigravity 실행 생성 새세션",
		},
		{
			action: "resume", title: "세션 대화 재개 (resume)", detail: "대상: " + selAlias + " (종료·제외된 세션의 원래 대화를 다시 열기)",
			slash: "/resume", keywords: "resume recover restore reopen session 재개 복구 이어가기",
		},
		{
			action: "restart", title: "세션 CLI 재시작 (restart)", detail: "대상: " + selAlias + " (유휴 실행 CLI를 종료 확인 후 같은 대화로 재시작)",
			slash: "/restart", keywords: "restart reboot reload session 재시작 다시시작",
		},
		{
			action: "rename", title: "세션 별칭(이름) 변경", detail: "대상: " + selAlias + " (CLI·대화·대기열 유지)",
			slash: "/rename", keywords: "rename alias name session 이름 별칭 변경 바꾸기",
		},
		{
			action: "role", title: "세션 역할(Role) 태그 설정", detail: "대상: " + selAlias + " (메인 에이전트 역할 라우팅·세션 카드 표시)",
			slash: "/role", keywords: "role tag memo backend reviewer docs 역할 태그 메모 담당",
		},
		{
			action: "sort", title: "세션 목록 정렬 전환", detail: "현재: " + sessionSortLabel(t.tower.SessionSort) + " → " + sessionSortLabel(nextSessionSort(t.tower.SessionSort)) + " (초대·tmux·프로젝트·최근·수동)",
			slash: "/sort", keywords: "sort group order tmux project recent manual created 정렬 묶기 그룹 순서 세션별 프로젝트별 최근 응답순 수동",
		},
		{
			action: "refresh_sessions", title: "세션 상태 강제 갱신", detail: "CLI의 현재 상태를 즉시 다시 확인하고, 종료된 세션이 있으면 한 번에 정리할지 묻기",
			slash: "/refresh", keywords: "refresh resync sync status state clean ended 갱신 새로고침 재동기화 상태 종료 정리",
		},
		{
			action: "list", title: "관제탑 · 세션 목록", detail: "실행 중인 에이전트 확인·이동, 관제탑 전환·삭제",
			shortcut: "Ctrl+L", slash: "/list", keywords: "list tower switch window 목록 전환 관제탑",
		},
		{
			action: "timing", title: "전달 시점 전환", detail: "현재: " + conditionLabel(t.timing) + " → " + conditionLabel(nextTiming),
			slash: "/timing", keywords: "timing condition schedule 시점 지금 응답 완료",
		},
		{
			action: "details", title: "상세 패널 탭 전환", detail: "현재: " + detailName + " (답변 · 대기열 · 미리보기)",
			slash: "/detail", keywords: "detail reply queue preview 상세 답변 대기열 미리보기",
		},
		{
			action: "toggle_detail", title: detailFoldTitle, detail: "답변·대기열·미리보기 패널 (접으면 활동 로그가 넓어짐)",
			shortcut: "Ctrl+D", slash: "/panel", keywords: "fold collapse expand panel detail toggle 접기 펴기 패널 상세",
		},
		{
			action: "pause", title: pauseTitle, detail: pauseDetail,
			slash: "/pause", keywords: "pause resume stop automation 일시정지 재개 멈춤 자동화",
		},
		{
			action: "sharing", title: shareTitle, detail: shareDetail,
			slash: "/share", keywords: "share sharing peers tell inbox 공유 자율 협업",
		},
		{
			action: "main_read_replies", title: mainReadTitle, detail: mainReadDetail,
			slash: "/main-read", keywords: "main read replies optin opt-in privacy 메인 답변 읽기 권한",
		},
		{
			action: "auto_complete", title: autoCompTitle, detail: autoCompDetail,
			slash: "/auto-complete", keywords: "auto complete autocomplete idle optin opt-in 자동 완료 추정 유휴",
		},
		{
			action: "auto_relay", title: "토큰 자동 릴레이 · 자동 승격 (/relay)", detail: "한도 소진 자동 인계, 승인 체인 자동 승격, 회로 차단기 설정",
			slash: "/relay", keywords: "relay auto-relay autorelay promote autopilot quota token limit failover 릴레이 자동인계 자동승격 한도 토큰 차단기",
		},
		{
			action: "exclude", title: excludeTitle, detail: excludeDetail,
			slash: excludeSlash, keywords: "exclude remove delete retire leave session 제외 제거 삭제 정리 빼기",
		},
		{
			action: "delete_tower", title: "현재 관제탑 삭제", detail: "관제탑 '" + t.tower.Name + "' 정리 (원래 CLI는 유지)",
			slash: "/delete-tower", keywords: "delete tower remove archive 관제탑 삭제 정리 제거",
		},
		{
			action: "usage", title: "남은 한도 (5시간 · 주간 사용량)", detail: "서비스별 남은 비율과 초기화 시각 · c Claude · a Antigravity 켜기/끄기",
			slash: "/usage", keywords: "usage limit quota rate weekly 5h remaining claude antigravity statusline 사용량 한도 남은 주간 5시간 초기화 상태줄 켜기 끄기",
		},
		{
			action: "diagnostics", title: "진단 (로그인 · 서비스 기능 수준)", detail: "Codex·Claude·Antigravity 상태 확인",
			slash: "/diag", keywords: "diagnostics doctor status login 진단 상태 로그인",
		},
		{
			action: "notify", title: "알림 설정 (tmux · macOS · 사건 필터)", detail: "질문/권한 대기·응답 종료·최종 보고·오류·결과 불명 알림 켜기/끄기",
			slash: "/notify", keywords: "notify notification alert macos tmux report 알림 소리 메시지 보고",
		},
	}
	if t.loaded && !t.hasMain() {
		// Near the top, so a tower without a main shows how to get one; the first entry (Enter) stays the pane move.
		items = slices.Insert(items, 1, paletteItem{
			action: "main", title: "⚠ 메인 에이전트 고르기", detail: "이 관제탑에는 메인이 없습니다 · Claude · Codex · Antigravity와 모델 선택",
			slash: "/main", keywords: "main agent set choose provider model 메인 에이전트 설정 추가 선택",
		})
	}
	if t.proposal != nil || t.hasMain() {
		detail := "확인을 기다리는 메인 제안이 없습니다"
		if t.proposal != nil {
			detail = fmt.Sprintf("대기 중인 제안 %d개 액션 확인", len(t.proposal.Actions))
		}
		items = append(items, paletteItem{
			action: "proposal", title: "메인 제안 열기", detail: detail,
			slash: "/proposal", keywords: "proposal main plan 제안 메인",
		})
	}
	items = append(items, paletteItem{
		action: "help", title: "도움말", detail: "단축키 · 슬래시 명령 · 사용법 안내",
		slash: "/help", keywords: "help keys shortcut manual 도움말 단축키",
	})
	return items
}

func (t *Tower) filteredPalette() []paletteItem {
	items := t.paletteItems()
	q := strings.ToLower(strings.TrimSpace(t.paletteQuery))
	if q == "" {
		return items
	}
	tokens := strings.Fields(q)
	var out []paletteItem
	for _, it := range items {
		hay := strings.ToLower(it.title + " " + it.detail + " " + it.shortcut + " " + it.slash + " " + it.keywords)
		ok := true
		for _, tok := range tokens {
			if !strings.Contains(hay, tok) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, it)
		}
	}
	return out
}

func (t *Tower) openPalette() tea.Cmd {
	t.overlay = overlayPalette
	t.paletteQuery = ""
	t.paletteCursor = 0
	return nil
}

func (t *Tower) paletteKey(k tea.KeyPressMsg) tea.Cmd {
	s := commandKey(k)
	if s == "esc" || singleStrokeTowerAction(k) == "palette" {
		t.overlay = overlayNone
		t.paletteQuery = ""
		t.paletteCursor = 0
		return nil
	}
	items := t.filteredPalette()
	switch {
	case s == "up" || s == "shift+tab" || s == "ctrl+p":
		if len(items) > 0 {
			t.paletteCursor = (t.paletteCursor + len(items) - 1) % len(items)
		}
		return nil
	case s == "down" || s == "tab" || s == "ctrl+n":
		if len(items) > 0 {
			t.paletteCursor = (t.paletteCursor + 1) % len(items)
		}
		return nil
	case s == "enter":
		if len(items) == 0 {
			return nil
		}
		idx := min(max(0, t.paletteCursor), len(items)-1)
		chosen := items[idx]
		t.overlay = overlayNone
		t.paletteQuery = ""
		t.paletteCursor = 0
		return t.execAction(chosen.action)
	case s == "backspace":
		if t.paletteQuery != "" {
			_, size := utf8.DecodeLastRuneInString(t.paletteQuery)
			t.paletteQuery = t.paletteQuery[:len(t.paletteQuery)-size]
			t.paletteCursor = 0
		}
		return nil
	case s == "ctrl+u":
		t.paletteQuery = ""
		t.paletteCursor = 0
		return nil
	case k.Text != "" && (k.Mod == 0 || k.Mod == tea.ModShift):
		t.paletteQuery += k.Text
		t.paletteCursor = 0
		return nil
	}
	return nil
}

func (t *Tower) paletteText() string {
	width := max(20, t.width-10)
	queryView := t.paletteQuery
	if queryView == "" {
		queryView = dim("검색어 입력 (예: 이동, 초대, 공유, 목록, /go) · ↑↓ 선택 · Enter 실행")
	} else {
		queryView = lipgloss.NewStyle().Foreground(text).Bold(true).Render(queryView) + lipgloss.NewStyle().Foreground(accent).Render("▎")
	}
	lines := []string{
		lipgloss.NewStyle().Foreground(accent).Bold(true).Render("› ") + queryView,
		dim(strings.Repeat("─", min(width, 64))),
	}
	items := t.filteredPalette()
	if len(items) == 0 {
		lines = append(lines, dim("일치하는 명령이 없습니다."))
	} else {
		cur := min(max(0, t.paletteCursor), len(items)-1)
		for i, it := range items {
			badge := it.slash
			if it.shortcut != "" {
				badge = it.shortcut + " · " + it.slash
			}
			prefix := "  "
			titleStyle := lipgloss.NewStyle().Foreground(text)
			if i == cur {
				prefix = lipgloss.NewStyle().Foreground(accent).Bold(true).Render("› ")
				titleStyle = lipgloss.NewStyle().Foreground(accent).Bold(true)
			}
			row := prefix + titleStyle.Render(it.title) + "  " + lipgloss.NewStyle().Foreground(cyan).Render(badge)
			if it.detail != "" {
				row += "  " + dim(it.detail)
			}
			lines = append(lines, ansi.Truncate(row, width, "…"))
		}
	}
	lines = append(lines, "", dim("Enter 실행  ·  ↑↓ / Tab 이동  ·  Esc 닫기  (입력 중인 초안은 그대로 유지됩니다)"))
	return strings.Join(lines, "\n")
}

// clearInput resets the input box and silently clears any saved draft for this tower.
func (t *Tower) clearInput() tea.Cmd {
	t.input.Reset()
	t.restored = false
	t.resetInputHistoryNav()
	t.completion = nil
	hadSaved := t.draftSaved != ""
	t.draftSaved = ""
	if !hadSaved {
		return nil
	}
	id := t.towerID
	return func() tea.Msg {
		call(t.backend, 5*time.Second, "draft.delete", map[string]any{"controller_id": id}, nil)
		return nil
	}
}

// trySlashCommand executes Claude/Slack-style slash commands typed into the input box (DESIGN 11.4, DC-50).
// To send a literal slash command to an agent session, prefix with `!alias /cmd`.
func (t *Tower) trySlashCommand(text string) (tea.Cmd, bool) {
	if !strings.HasPrefix(text, "/") {
		return nil, false
	}
	firstLine, rest, hasMore := strings.Cut(text, "\n")
	if hasMore && strings.TrimSpace(rest) != "" {
		return nil, false
	}
	fields := strings.Fields(firstLine)
	if len(fields) == 0 {
		return nil, false
	}
	cmdName := strings.ToLower(strings.TrimPrefix(fields[0], "/"))
	arg := ""
	if len(fields) > 1 {
		arg = strings.TrimSpace(strings.TrimPrefix(fields[1], "!"))
	}
	var action string
	switch cmdName {
	case "g", "go", "pane", "jump", "이동", "ㅎ":
		if arg != "" {
			s, ok := t.byAlias(arg)
			if !ok {
				t.setNotice("별칭 "+arg+"인 세션이 없습니다.", true)
				return nil, true
			}
			clearCmd := t.clearInput()
			return tea.Batch(clearCmd, t.jumpToSession(s.SessionID)), true
		}
		action = "goto"
	case "attention", "urgent", "주의", "긴급":
		if len(fields) > 1 {
			t.setNotice("사용법: /attention", true)
			return nil, true
		}
		action = "attention"
	case "export", "내보내기":
		trimmed := strings.TrimSpace(firstLine)
		restArg := strings.TrimSpace(strings.TrimPrefix(trimmed, fields[0]))
		kind, outPath := "", ""
		if restArg != "" {
			idx := strings.IndexFunc(restArg, unicode.IsSpace)
			firstTok := restArg
			afterTok := ""
			if idx >= 0 {
				firstTok = restArg[:idx]
				afterTok = strings.TrimSpace(restArg[idx:])
			}
			if parsed, ok := ParseExportKind(firstTok); ok {
				kind = parsed
				outPath = afterTok
			} else if afterTok == "" && strings.ContainsAny(firstTok, "/.~\\") {
				outPath = firstTok
			} else {
				t.setNotice("사용법: /export [reply|report|log] [파일경로]", true)
				return nil, true
			}
		}
		clearCmd := t.clearInput()
		expCmd := t.exportMarkdown(kind, outPath)
		if expCmd == nil {
			return clearCmd, true
		}
		return tea.Batch(clearCmd, expCmd), true
	case "run", "template", "templates", "preset", "프리셋", "템플릿":
		trimmed := strings.TrimSpace(firstLine)
		restArg := strings.TrimSpace(strings.TrimPrefix(trimmed, fields[0]))
		if restArg == "" {
			action = "templates"
		} else {
			name, vars, err := parseTemplateRunArgs(restArg)
			if err != nil {
				t.setNotice(err.Error(), true)
				return nil, true
			}
			clearCmd := t.clearInput()
			return tea.Batch(clearCmd, t.runTemplate(name, vars)), true
		}
	case "i", "invite", "초대", "ㅑ":
		action = "invite"
	case "launch", "new", "실행", "새세션":
		if len(fields) > 2 {
			t.setNotice("사용법: /launch [claude|codex|antigravity]", true)
			return nil, true
		}
		prov := ""
		if len(fields) == 2 {
			if _, ok := normalizeLaunchProvider(fields[1]); !ok {
				t.setNotice("지원 서비스는 claude, codex, antigravity 중 하나입니다.", true)
				return nil, true
			}
			prov = fields[1]
		}
		clearCmd := t.clearInput()
		openCmd := t.openLaunch(prov)
		if openCmd == nil {
			return clearCmd, true
		}
		return tea.Batch(clearCmd, openCmd), true
	case "resume", "recover", "재개", "복구":
		if len(fields) > 2 {
			t.setNotice("사용법: /resume [별칭|번호]", true)
			return nil, true
		}
		targetID := t.selected
		if arg != "" {
			s, ok := t.byAlias(arg)
			if !ok {
				t.setNotice("별칭 "+arg+"인 세션이 없습니다.", true)
				return nil, true
			}
			targetID = s.SessionID
		}
		clearCmd := t.clearInput()
		openCmd := t.openContinue(targetID, false)
		if openCmd == nil {
			return clearCmd, true
		}
		return tea.Batch(clearCmd, openCmd), true
	case "restart", "재시작":
		if len(fields) > 2 {
			t.setNotice("사용법: /restart [별칭|번호]", true)
			return nil, true
		}
		targetID := t.selected
		if arg != "" {
			s, ok := t.byAlias(arg)
			if !ok {
				t.setNotice("별칭 "+arg+"인 세션이 없습니다.", true)
				return nil, true
			}
			targetID = s.SessionID
		}
		clearCmd := t.clearInput()
		openCmd := t.openContinue(targetID, true)
		if openCmd == nil {
			return clearCmd, true
		}
		return tea.Batch(clearCmd, openCmd), true
	case "r", "rename", "이름", "별칭", "이름변경", "ㄱ":
		switch len(fields) {
		case 1:
			action = "rename"
		case 2:
			s, ok := t.session(t.selected)
			if !ok {
				t.setNotice("이름을 바꿀 세션을 먼저 고르세요.", true)
				return nil, true
			}
			newAlias := strings.TrimSpace(strings.TrimPrefix(fields[1], "!"))
			if newAlias == "" {
				t.setNotice("새 별칭을 입력하세요. (예: /rename 새이름)", true)
				return nil, true
			}
			clearCmd := t.clearInput()
			return tea.Batch(clearCmd, t.renameSessionCmd(s.SessionID, s.Alias, newAlias)), true
		case 3:
			oldArg := strings.TrimSpace(strings.TrimPrefix(fields[1], "!"))
			newAlias := strings.TrimSpace(strings.TrimPrefix(fields[2], "!"))
			s, ok := t.byAlias(oldArg)
			if !ok {
				t.setNotice("별칭 "+oldArg+"인 세션이 없습니다.", true)
				return nil, true
			}
			if newAlias == "" {
				t.setNotice("새 별칭을 입력하세요. (예: /rename 기존 새이름)", true)
				return nil, true
			}
			clearCmd := t.clearInput()
			return tea.Batch(clearCmd, t.renameSessionCmd(s.SessionID, s.Alias, newAlias)), true
		default:
			t.setNotice("사용법: /rename [기존별칭] 새별칭 (공백 없이)", true)
			return nil, true
		}
	case "role", "역할":
		validateRole := func(raw string) (string, bool) {
			if raw == "-" || strings.EqualFold(raw, "clear") || raw == "해제" {
				return "", true
			}
			norm := strings.Join(strings.Fields(raw), " ")
			if strings.ContainsFunc(norm, unicode.IsControl) {
				t.setNotice("역할 태그에는 제어 문자를 포함할 수 없습니다.", true)
				return "", false
			}
			if utf8.RuneCountInString(norm) > controller.MaxSessionRoleLen {
				t.setNotice(fmt.Sprintf("역할 태그는 %d자 이내로 입력하세요.", controller.MaxSessionRoleLen), true)
				return "", false
			}
			return norm, true
		}
		switch len(fields) {
		case 1:
			action = "role"
		case 2:
			if s, ok := t.byAlias(arg); ok {
				clearCmd := t.clearInput()
				return tea.Batch(clearCmd, t.openRole(s.SessionID)), true
			}
			if strings.HasPrefix(fields[1], "!") {
				t.setNotice("별칭 "+arg+"인 세션이 없습니다.", true)
				return nil, true
			}
			s, ok := t.session(t.selected)
			if !ok {
				t.setNotice("역할을 설정할 세션을 먼저 고르세요.", true)
				return nil, true
			}
			roleVal, ok := validateRole(fields[1])
			if !ok {
				return nil, true
			}
			clearCmd := t.clearInput()
			return tea.Batch(clearCmd, t.setSessionRoleCmd(s.SessionID, s.Alias, roleVal)), true
		default:
			var target controller.SessionSummary
			var rawRole string
			if s, ok := t.byAlias(arg); ok {
				target = s
				rawRole = strings.Join(fields[2:], " ")
			} else if strings.HasPrefix(fields[1], "!") {
				t.setNotice("별칭 "+arg+"인 세션이 없습니다.", true)
				return nil, true
			} else {
				s, ok := t.session(t.selected)
				if !ok {
					t.setNotice("역할을 설정할 세션을 먼저 고르세요.", true)
					return nil, true
				}
				target = s
				rawRole = strings.Join(fields[1:], " ")
			}
			roleVal, ok := validateRole(rawRole)
			if !ok {
				return nil, true
			}
			clearCmd := t.clearInput()
			return tea.Batch(clearCmd, t.setSessionRoleCmd(target.SessionID, target.Alias, roleVal)), true
		}
	case "refresh", "resync", "sync", "갱신", "새로고침", "상태갱신":
		action = "refresh_sessions"
	case "sort", "group", "정렬", "묶기":
		switch len(fields) {
		case 1:
			action = "sort"
		case 2:
			mode, ok := parseSessionSort(fields[1])
			if !ok {
				t.setNotice("사용법: /sort [created|tmux|project|recent|manual] (초대·tmux·프로젝트·최근·수동)", true)
				return nil, true
			}
			clearCmd := t.clearInput()
			return tea.Batch(clearCmd, t.setSessionSort(mode)), true
		default:
			t.setNotice("사용법: /sort [created|tmux|project|recent|manual]", true)
			return nil, true
		}
	case "w", "list", "towers", "목록", "ㅈ":
		action = "list"
	case "x", "exclude", "remove", "rm", "제외", "삭제", "정리", "ㅌ":
		if arg != "" {
			s, ok := t.byAlias(arg)
			if !ok {
				t.setNotice("별칭 "+arg+"인 세션이 없습니다.", true)
				return nil, true
			}
			t.selected, t.selEpoch = s.SessionID, s.Epoch
		}
		action = "exclude"
	case "delete-tower", "del-tower", "탑삭제":
		action = "delete_tower"
	case "p", "pause", "unpause", "정지", "일시정지", "ㅔ":
		action = "pause"
	case "a", "share", "sharing", "공유", "ㅁ":
		action = "sharing"
	case "main", "set-main", "메인":
		if len(fields) > 1 {
			t.setNotice("사용법: /main (화면에서 서비스와 모델을 고릅니다)", true)
			return nil, true
		}
		action = "main"
	case "main-read", "mainread", "read-replies", "메인읽기", "답변읽기":
		switch len(fields) {
		case 1:
			action = "main_read_replies"
		case 2:
			switch strings.ToLower(fields[1]) {
			case "on", "켬", "켜기", "true", "1":
				clearCmd := t.clearInput()
				return tea.Batch(clearCmd, t.setMainReadReplies(true)), true
			case "off", "끔", "끄기", "false", "0":
				clearCmd := t.clearInput()
				return tea.Batch(clearCmd, t.setMainReadReplies(false)), true
			default:
				t.setNotice("사용법: /main-read [on|off]", true)
				return nil, true
			}
		default:
			t.setNotice("사용법: /main-read [on|off]", true)
			return nil, true
		}
	case "auto-complete", "autocomplete", "자동완료":
		switch len(fields) {
		case 1:
			action = "auto_complete"
		case 2:
			sub := strings.ToLower(fields[1])
			switch sub {
			case "on", "켬", "켜기":
				clearCmd := t.clearInput()
				return tea.Batch(clearCmd, t.setAutoComplete(true, 0)), true
			case "off", "끔", "끄기":
				clearCmd := t.clearInput()
				return tea.Batch(clearCmd, t.setAutoComplete(false, 0)), true
			default:
				raw := strings.TrimSuffix(strings.TrimSuffix(sub, "s"), "초")
				sec, err := strconv.Atoi(raw)
				if err != nil || sec < controller.MinAutoCompleteAfterSec || sec > controller.MaxAutoCompleteAfterSec {
					t.setNotice(fmt.Sprintf("사용법: /auto-complete [on|off|%d~%d]", controller.MinAutoCompleteAfterSec, controller.MaxAutoCompleteAfterSec), true)
					return nil, true
				}
				clearCmd := t.clearInput()
				return tea.Batch(clearCmd, t.setAutoComplete(true, sec)), true
			}
		case 3:
			sub := strings.ToLower(fields[1])
			if sub != "on" && sub != "켬" && sub != "켜기" {
				t.setNotice(fmt.Sprintf("사용법: /auto-complete on [%d~%d] 또는 /auto-complete off", controller.MinAutoCompleteAfterSec, controller.MaxAutoCompleteAfterSec), true)
				return nil, true
			}
			raw := strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(fields[2]), "s"), "초")
			sec, err := strconv.Atoi(raw)
			if err != nil || sec < controller.MinAutoCompleteAfterSec || sec > controller.MaxAutoCompleteAfterSec {
				t.setNotice(fmt.Sprintf("자동 완료 대기 시간은 %d~%d초 범위여야 합니다.", controller.MinAutoCompleteAfterSec, controller.MaxAutoCompleteAfterSec), true)
				return nil, true
			}
			clearCmd := t.clearInput()
			return tea.Batch(clearCmd, t.setAutoComplete(true, sec)), true
		default:
			t.setNotice(fmt.Sprintf("사용법: /auto-complete [on [초]|off|%d~%d]", controller.MinAutoCompleteAfterSec, controller.MaxAutoCompleteAfterSec), true)
			return nil, true
		}
	case "t", "timing", "시점", "ㅅ":
		action = "timing"
	case "d", "detail", "상세", "ㅇ":
		action = "details"
	case "panel", "fold", "접기", "펴기", "패널":
		action = "toggle_detail"
	case "usage", "limits", "quota", "사용량", "한도":
		action = "usage"
	case "relay", "autorelay", "auto-relay", "릴레이", "자동인계":
		clearCmd := t.clearInput()
		return tea.Batch(clearCmd, t.quickRelayCmd(fields[1:])), true
	case "v", "diag", "diagnostics", "진단", "ㅍ":
		action = "diagnostics"
	case "notify", "notifications", "알림":
		if len(fields) == 1 {
			action = "notify"
		} else {
			sub := strings.ToLower(fields[1])
			switch sub {
			case "on", "off":
				return t.quickNotifyCmd(sub, fields[2:]), true
			case "reset":
				if len(fields) > 2 {
					t.setNotice("사용법: /notify [on|off [대상...]|reset]", true)
					return nil, true
				}
				return t.quickNotifyCmd("reset", nil), true
			default:
				t.setNotice("사용법: /notify 또는 /notify on|off [tmux|macos|waiting|response|report|error|unknown|all] 또는 /notify reset", true)
				return nil, true
			}
		}
	case "m", "proposal", "제안", "ㅡ":
		action = "proposal"
	case "?", "h", "help", "도움", "도움말", "ㅗ":
		action = "help"
	case "k", "cmd", "palette", "명령", "ㅏ":
		action = "palette"
	default:
		t.setNotice("알 수 없는 명령입니다: /"+cmdName+" (Ctrl+K로 명령 열기 · 세션에 보내려면 !별칭 /"+cmdName+")", true)
		return nil, true
	}
	clearCmd := t.clearInput()
	actCmd := t.execAction(action)
	if actCmd == nil {
		return clearCmd, true
	}
	return tea.Batch(clearCmd, actCmd), true
}

func (t *Tower) slashHint() string {
	typed := strings.TrimSpace(t.input.Value())
	if !strings.HasPrefix(typed, "/") || strings.Contains(typed, "\n") {
		return ""
	}
	specs := matchingSlashCommands(strings.Fields(typed)[0])
	parts := make([]string, 0, len(specs))
	for _, c := range specs {
		parts = append(parts, c.cmd+" "+c.label)
	}
	badge := ""
	if t.completion != nil && t.completion.kind == "slash" && len(t.completion.candidates) > 1 {
		badge = fmt.Sprintf(" [%d/%d]", t.completion.index+1, len(t.completion.candidates))
	}
	if len(parts) == 0 {
		return "명령" + badge + "  ·  Enter 실행 · Ctrl+K 전체 명령 · 세션에 보내려면 !별칭 /명령"
	}
	return "명령" + badge + " (Tab 완성)  ·  " + strings.Join(parts, " · ")
}
