package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/superlucky84/wmux/internal/controller"
)

const maxInputHistory = 50

type slashCommandSpec struct {
	cmd   string
	label string
}

var slashCommands = []slashCommandSpec{
	{"/go", "pane이동"},
	{"/attention", "주의세션이동"},
	{"/export", "마크다운내보내기"},
	{"/run", "프리셋실행"},
	{"/invite", "초대"},
	{"/launch", "새세션실행"},
	{"/resume", "대화재개"},
	{"/restart", "CLI재시작"},
	{"/rename", "이름변경"},
	{"/role", "역할태그"},
	{"/sort", "세션정렬"},
	{"/refresh", "상태갱신"},
	{"/list", "목록"},
	{"/pause", "자동화정지·재개"},
	{"/share", "공유"},
	{"/main", "메인고르기"},
	{"/main-read", "메인답변읽기"},
	{"/auto-complete", "자동완료"},
	{"/timing", "시점"},
	{"/detail", "상세탭"},
	{"/panel", "상세접기·펴기"},
	{"/notify", "알림설정"},
	{"/exclude", "제외"},
	{"/usage", "남은한도"},
	{"/diag", "진단"},
	{"/proposal", "메인제안"},
	{"/delete-tower", "탑삭제"},
	{"/help", "도움말"},
}

type completionState struct {
	kind       string   // "bang" or "slash"
	prefix     string   // fixed text before the completed fragment
	suffix     string   // trailing text after cursor preserved verbatim
	candidates []string // matching completion tokens
	index      int      // active candidate index
}

type batchDoneMsg struct {
	towerID string
	notice  string
	isErr   bool
	clear   bool
	seenIDs []string
}

func (t *Tower) activeSessions() []controller.SessionSummary {
	var out []controller.SessionSummary
	for _, s := range t.sessions() {
		if s.Epoch > 0 {
			out = append(out, s)
		}
	}
	return out
}

func (t *Tower) exactAlias(name string) (controller.SessionSummary, bool) {
	for _, s := range t.tower.Sessions {
		if s.Alias == name {
			return s, true
		}
	}
	return controller.SessionSummary{}, false
}

// resolveTargets resolves single, multi-target (!1,2 / !A,B), broadcast (!*), selected (!!), or plain input targets.
// Every target is validated before any instruction is dispatched; duplicates (such as !1,A when #1 is A) are collapsed
// in first-seen order.
func (t *Tower) resolveTargets(text string) ([]controller.SessionSummary, string, string) {
	selectedTarget := func(body string) ([]controller.SessionSummary, string, string) {
		s, ok := t.session(t.selected)
		switch {
		case !ok:
			return nil, "", "대상을 목록에서 고르거나 !별칭·!번호로 지정하세요."
		case s.Epoch == 0:
			return nil, "", s.Alias + "는 지금 관제 대상이 아닙니다(제외됨)."
		case s.Epoch != t.selEpoch:
			was := t.selEpoch
			t.selEpoch = s.Epoch
			return nil, "", s.Alias + "가 다시 시작되거나 다시 참여해 가입 세대가 바뀌었습니다(" + itoa(was) + "→" + itoa(s.Epoch) +
				"). 보내지 않았습니다. 확인한 뒤 다시 보내세요."
		}
		return []controller.SessionSummary{s}, body, ""
	}
	if !strings.HasPrefix(text, "!") {
		return selectedTarget(text)
	}
	token, body := splitBangTarget(text)
	if token == "" {
		return nil, "", "대상을 !별칭, !번호, !1,2 또는 !* 형식으로 지정하세요."
	}
	if token == "!" {
		return selectedTarget(body)
	}
	// Exact alias match wins before special broadcast/multi-target parsing.
	if s, ok := t.exactAlias(token); ok {
		if s.Epoch == 0 {
			return nil, "", s.Alias + "는 지금 관제 대상이 아닙니다(제외됨)."
		}
		return []controller.SessionSummary{s}, body, ""
	}
	if token == "*" {
		active := t.activeSessions()
		if len(active) == 0 {
			return nil, "", "브로드캐스트할 활성 세션이 없습니다."
		}
		return active, body, ""
	}
	if strings.Contains(token, ",") {
		parts := strings.Split(token, ",")
		seen := map[string]bool{}
		targets := make([]controller.SessionSummary, 0, len(parts))
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if part == "" {
				return nil, "", "다중 대상 형식을 확인하세요 (예: !1,2 내용 또는 !A,B 내용)."
			}
			if part == "*" {
				return nil, "", "전체 브로드캐스트는 단독으로 !* 내용을 사용하세요."
			}
			var s controller.SessionSummary
			var ok bool
			if part == "!" {
				list, _, prob := selectedTarget("")
				if prob != "" {
					return nil, "", prob
				}
				s, ok = list[0], true
			} else {
				s, ok = t.byAlias(part)
			}
			if !ok {
				return nil, "", "관제탑에 별칭 또는 번호 " + part + "인 세션이 없습니다."
			}
			if s.Epoch == 0 {
				return nil, "", s.Alias + "는 지금 관제 대상이 아닙니다(제외됨)."
			}
			if seen[s.SessionID] {
				continue
			}
			seen[s.SessionID] = true
			targets = append(targets, s)
		}
		return targets, body, ""
	}
	s, ok := t.byAlias(token)
	if !ok {
		return nil, "", "관제탑에 별칭 또는 번호 " + token + "인 세션이 없습니다."
	}
	if s.Epoch == 0 {
		return nil, "", s.Alias + "는 지금 관제 대상이 아닙니다(제외됨)."
	}
	return []controller.SessionSummary{s}, body, ""
}

// previewBangTarget builds the live target preview shown on Header Line 2 while typing `!…`.
func (t *Tower) previewBangTarget(typed string) (targetLabel, projHint string, highlightGold bool) {
	token, body := splitBangTarget(typed)
	switch {
	case token == "!":
		if s, ok := t.session(t.selected); ok {
			if s.Epoch == 0 {
				return "대상 !! → " + s.Alias + " (제외됨)", "", false
			}
			lbl := "대상 !! → " + s.Alias + " (" + providerLabel(s.Provider) + ")"
			if p := shortProject(s.ProjectRoot); p != "" {
				return lbl, " · " + p, false
			}
			return lbl, "", false
		}
		return "대상 !! (선택 없음)", "", false
	case token == "":
		return "대상 ! (별칭·번호·!1,2·!* 또는 Tab 완성)", "", false
	}
	if s, ok := t.exactAlias(token); ok {
		if s.Epoch == 0 {
			return "대상 !" + s.Alias + " (제외됨)", "", false
		}
		lbl := "대상 !" + s.Alias + " (" + providerLabel(s.Provider) + ")"
		if p := shortProject(s.ProjectRoot); p != "" {
			return lbl, " · " + p, false
		}
		return lbl, "", false
	}
	if token == "*" {
		active := t.activeSessions()
		if len(active) == 0 {
			return "대상 !* (활성 세션 없음)", "", true
		}
		names := make([]string, 0, len(active))
		for _, s := range active {
			names = append(names, s.Alias)
		}
		return fmt.Sprintf("대상 !* → 전체 활성 %d개 (%s)", len(active), strings.Join(names, ", ")), "", true
	}
	if strings.Contains(token, ",") {
		rawParts := strings.Split(token, ",")
		trailingComma := rawParts[len(rawParts)-1] == ""
		if trailingComma {
			rawParts = rawParts[:len(rawParts)-1]
		}
		seen := map[string]bool{}
		var resolved []controller.SessionSummary
		for _, part := range rawParts {
			part = strings.TrimSpace(part)
			if part == "" {
				return "대상 !" + token + " (형식 확인)", "", false
			}
			if part == "*" {
				return "대상 !" + token + " (!*는 단독 사용)", "", false
			}
			var s controller.SessionSummary
			var ok bool
			if part == "!" {
				s, ok = t.session(t.selected)
			} else {
				s, ok = t.byAlias(part)
			}
			if !ok {
				return "대상 !" + token + " (세션 없음: " + part + ")", "", false
			}
			if s.Epoch == 0 {
				return "대상 !" + token + " (제외됨: " + s.Alias + ")", "", false
			}
			if !seen[s.SessionID] {
				seen[s.SessionID] = true
				resolved = append(resolved, s)
			}
		}
		names := make([]string, 0, len(resolved))
		for _, s := range resolved {
			names = append(names, s.Alias)
		}
		if trailingComma {
			if body != "" {
				return "대상 !" + token + " (쉼표 뒤 공백 없이 입력)", "", false
			}
			if len(names) == 0 {
				return "대상 !" + token + " (추가 대상 입력)", "", false
			}
			return fmt.Sprintf("대상 !%s → %s + … (추가 대상 입력)", token, strings.Join(names, ", ")), "", false
		}
		if len(resolved) == 1 {
			s := resolved[0]
			lbl := "대상 !" + token + " → " + s.Alias + " (" + providerLabel(s.Provider) + ")"
			if p := shortProject(s.ProjectRoot); p != "" {
				return lbl, " · " + p, false
			}
			return lbl, "", false
		}
		return fmt.Sprintf("대상 !%s → %d개 (%s)", token, len(resolved), strings.Join(names, ", ")), "", true
	}
	if s, ok := t.byAlias(token); ok {
		if s.Epoch == 0 {
			return "대상 !" + token + " → " + s.Alias + " (제외됨)", "", false
		}
		lbl := "대상 !" + s.Alias + " (" + providerLabel(s.Provider) + ")"
		if token != s.Alias {
			lbl = "대상 !" + token + " → " + s.Alias + " (" + providerLabel(s.Provider) + ")"
		}
		if p := shortProject(s.ProjectRoot); p != "" {
			return lbl, " · " + p, false
		}
		return lbl, "", false
	}
	return "대상 !" + token + " (세션 없음)", "", false
}

// sendBatch registers one instruction per target in order and reports a single consolidated notice.
func sendBatch(b Backend, towerID string, targets []controller.SessionSummary, body string, timing controller.ConditionKind, source controller.SessionSummary, hasSource bool) tea.Cmd {
	return func() tea.Msg {
		var okAliases []string
		var okIDs []string
		var failed []string
		pairingWait := 0
		for _, s := range targets {
			ref := controller.SessionRef{SessionID: s.SessionID, Epoch: s.Epoch}
			var method string
			var params map[string]any
			if timing == controller.Immediate {
				method = "instruction.direct"
				params = map[string]any{"controller_id": towerID, "target": ref, "body": body}
			} else {
				src := source
				if !hasSource || src.Epoch == 0 {
					src = s
				}
				method = "instruction.rule"
				params = map[string]any{
					"controller_id":  towerID,
					"target":         ref,
					"body":           body,
					"condition":      timing,
					"source_session": controller.SessionRef{SessionID: src.SessionID, Epoch: src.Epoch},
				}
			}
			var out map[string]any
			if err := call(b, 15*time.Second, method, params, &out); err != nil {
				failed = append(failed, s.Alias+": "+err.Error())
				continue
			}
			okAliases = append(okAliases, s.Alias)
			okIDs = append(okIDs, s.SessionID)
			if s.PairingPending {
				pairingWait++
			}
		}
		cond := conditionLabel(timing)
		switch {
		case len(okAliases) == 0:
			return batchDoneMsg{
				towerID: towerID,
				notice:  fmt.Sprintf("다중 지시 등록 실패 (%d개): %s", len(failed), strings.Join(failed, "; ")),
				isErr:   true,
				clear:   false,
			}
		case len(failed) > 0:
			return batchDoneMsg{
				towerID: towerID,
				notice:  fmt.Sprintf("%d/%d개 세션(%s)에 등록(%s) · 실패 %d개(%s)", len(okAliases), len(targets), strings.Join(okAliases, ", "), cond, len(failed), failed[0]),
				isErr:   true,
				clear:   true,
				seenIDs: okIDs,
			}
		default:
			notice := fmt.Sprintf("%d개 세션(%s)에 지시를 등록했습니다(%s)", len(okAliases), strings.Join(okAliases, ", "), cond)
			if pairingWait > 0 {
				notice += fmt.Sprintf(" · 연결 대기 %d개", pairingWait)
			}
			return batchDoneMsg{
				towerID: towerID,
				notice:  notice,
				isErr:   false,
				clear:   true,
				seenIDs: okIDs,
			}
		}
	}
}

func (t *Tower) recordInputHistory(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if t.inputHistory == nil {
		t.inputHistory = map[string][]string{}
	}
	list := t.inputHistory[t.towerID]
	if len(list) > 0 && list[len(list)-1] == text {
		return
	}
	list = append(list, text)
	if len(list) > maxInputHistory {
		list = list[len(list)-maxInputHistory:]
	}
	t.inputHistory[t.towerID] = list
}

func (t *Tower) resetInputHistoryNav() {
	t.histIdx = -1
	t.histDraft = ""
}

func (t *Tower) inputLineCount() int {
	return strings.Count(t.input.Value(), "\n") + 1
}

// browseInputHistory steps through previously sent instructions for this tower (dir < 0: older, dir > 0: newer).
func (t *Tower) browseInputHistory(dir int) bool {
	list := t.inputHistory[t.towerID]
	if len(list) == 0 {
		return false
	}
	if dir < 0 {
		if t.histIdx == -1 {
			t.histDraft = t.input.Value()
			t.histIdx = len(list) - 1
		} else if t.histIdx > 0 {
			t.histIdx--
		} else {
			return true
		}
		t.completion = nil
		val := list[t.histIdx]
		t.input.SetValue(val)
		// Place cursor at end of line 0 so repeated Up keeps walking older entries even for multiline items.
		firstLine, _, _ := strings.Cut(val, "\n")
		t.setCursorOffset(utf8.RuneCountInString(firstLine))
		t.restored = false
		t.draftDirty = time.Now()
		return true
	}
	if t.histIdx == -1 {
		return false
	}
	t.completion = nil
	if t.histIdx < len(list)-1 {
		t.histIdx++
		val := list[t.histIdx]
		t.input.SetValue(val)
		t.setCursorOffset(utf8.RuneCountInString(val))
	} else {
		draft := t.histDraft
		t.resetInputHistoryNav()
		t.input.SetValue(draft)
		t.setCursorOffset(utf8.RuneCountInString(draft))
	}
	t.restored = false
	t.draftDirty = time.Now()
	return true
}

func matchingSlashCommands(query string) []slashCommandSpec {
	q := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(query), "/"))
	var prefixMatches, labelMatches []slashCommandSpec
	for _, c := range slashCommands {
		name := strings.TrimPrefix(c.cmd, "/")
		switch {
		case q == "" || strings.HasPrefix(name, q):
			prefixMatches = append(prefixMatches, c)
		case strings.Contains(c.label, q):
			labelMatches = append(labelMatches, c)
		}
	}
	return append(prefixMatches, labelMatches...)
}

type bangCandidate struct {
	index int // session number, as shown in the list
	sess  controller.SessionSummary
}

func (t *Tower) matchingBangCandidates(frag string, used map[string]bool) []bangCandidate {
	q := strings.ToLower(frag)
	var aliasMatches, numMatches []bangCandidate
	for i, s := range t.sessions() {
		number := sessionNumber(t.sessions(), i)
		if s.Epoch == 0 || used[s.SessionID] {
			continue
		}
		cand := bangCandidate{index: number, sess: s}
		switch {
		case q == "" || strings.HasPrefix(strings.ToLower(s.Alias), q):
			aliasMatches = append(aliasMatches, cand)
		case strings.HasPrefix(itoa(number), q):
			numMatches = append(numMatches, cand)
		}
	}
	return append(aliasMatches, numMatches...)
}

// tryComplete performs Tab / Shift+Tab autocomplete for `!` session targets and `/` slash commands.
// Returns true when Tab was consumed by autocomplete (staying in focusInput); returns false to allow normal focus cycling.
func (t *Tower) tryComplete(reverse bool) bool {
	if t.completion != nil && len(t.completion.candidates) > 0 {
		step := 1
		if reverse {
			step = len(t.completion.candidates) - 1
		}
		t.completion.index = (t.completion.index + step) % len(t.completion.candidates)
		t.applyCompletion()
		return true
	}
	if t.input.Line() != 0 {
		return false
	}
	val := t.input.Value()
	if !strings.HasPrefix(val, "!") && !strings.HasPrefix(val, "/") {
		return false
	}
	runes := []rune(val)
	off := min(max(0, t.cursorOffset()), len(runes))
	before := string(runes[:off])
	after := string(runes[off:])
	if strings.ContainsAny(before, " \t\n\r") {
		return false
	}
	if after != "" && !strings.HasPrefix(after, " ") && !strings.HasPrefix(after, "\t") && !strings.HasPrefix(after, "\n") {
		return false
	}
	if strings.HasPrefix(before, "/") {
		specs := matchingSlashCommands(before)
		if len(specs) == 0 {
			return true
		}
		matches := make([]string, 0, len(specs))
		for _, c := range specs {
			matches = append(matches, c.cmd)
		}
		idx := 0
		if reverse {
			idx = len(matches) - 1
		}
		t.completion = &completionState{
			kind:       "slash",
			prefix:     "",
			suffix:     after,
			candidates: matches,
			index:      idx,
		}
		t.applyCompletion()
		return true
	}
	// `!` target completion: supports `!`, `!a`, `!1`, `!A,`, `!A,b` (active sessions only, deduplicating already-picked aliases).
	rest := strings.TrimPrefix(before, "!")
	if rest == "!" || rest == "*" {
		return false
	}
	head := "!"
	frag := rest
	used := map[string]bool{}
	if comma := strings.LastIndex(rest, ","); comma >= 0 {
		head = "!" + rest[:comma+1]
		frag = rest[comma+1:]
		for _, prev := range strings.Split(rest[:comma], ",") {
			prev = strings.TrimSpace(prev)
			if prev == "" {
				continue
			}
			if prev == "!" {
				if t.selected != "" {
					used[t.selected] = true
				}
				continue
			}
			if s, ok := t.byAlias(prev); ok {
				used[s.SessionID] = true
			}
		}
	}
	cands := t.matchingBangCandidates(frag, used)
	if len(cands) == 0 {
		return true
	}
	matches := make([]string, 0, len(cands))
	for _, c := range cands {
		matches = append(matches, c.sess.Alias)
	}
	idx := 0
	if reverse {
		idx = len(matches) - 1
	}
	t.completion = &completionState{
		kind:       "bang",
		prefix:     head,
		suffix:     after,
		candidates: matches,
		index:      idx,
	}
	t.applyCompletion()
	return true
}

func (t *Tower) applyCompletion() {
	c := t.completion
	if c == nil || len(c.candidates) == 0 {
		return
	}
	completed := c.prefix + c.candidates[c.index]
	t.input.SetValue(completed + c.suffix)
	t.setCursorOffset(utf8.RuneCountInString(completed))
	t.restored = false
	t.draftDirty = time.Now()
	t.resetInputHistoryNav()
}

// inputHint returns the contextual title-bar hint while typing `/…` or `!…` in the input box.
func (t *Tower) inputHint() string {
	val := t.input.Value()
	if strings.HasPrefix(strings.TrimSpace(val), "/") {
		return t.slashHint()
	}
	if !strings.HasPrefix(val, "!") || strings.Contains(val, "\n") {
		return ""
	}
	rest := strings.TrimPrefix(val, "!")
	if strings.ContainsAny(rest, " \t\r") {
		return ""
	}
	if len(t.activeSessions()) == 0 {
		return "대상  ·  활성 세션 없음"
	}
	frag := rest
	used := map[string]bool{}
	if comma := strings.LastIndex(rest, ","); comma >= 0 {
		frag = rest[comma+1:]
		for _, prev := range strings.Split(rest[:comma], ",") {
			prev = strings.TrimSpace(prev)
			if prev == "!" {
				if t.selected != "" {
					used[t.selected] = true
				}
			} else if s, ok := t.byAlias(prev); ok {
				used[s.SessionID] = true
			}
		}
	}
	if frag == "!" || frag == "*" {
		frag = ""
	}
	cands := t.matchingBangCandidates(frag, used)
	parts := make([]string, 0, len(cands))
	for _, c := range cands {
		parts = append(parts, itoa(c.index)+":"+c.sess.Alias)
	}
	badge := ""
	if t.completion != nil && t.completion.kind == "bang" && len(t.completion.candidates) > 1 {
		badge = fmt.Sprintf(" [%d/%d]", t.completion.index+1, len(t.completion.candidates))
	}
	if len(parts) == 0 {
		return "대상" + badge + "  ·  일치하는 활성 세션 없음 · !* 전체 · Tab 완성"
	}
	return "대상" + badge + "  ·  " + strings.Join(parts, " · ") + " · * 전체 · Tab 완성 · 쉼표(,) 다중"
}
