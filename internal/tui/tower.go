package tui

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/transport"
)

type focusArea int

const (
	focusInput focusArea = iota
	focusSessions
	focusDetail
)

type detailMode int

const (
	detailReplies detailMode = iota
	detailQueue
	detailPreview
)

type overlayKind int

const (
	overlayNone overlayKind = iota
	overlayHelp
	overlayDiagnostics
	overlayRelay    // confirm a relay: source, full content, note
	overlayList     // towers and their sessions, to switch the tower or the chosen session
	overlayProposal // a main plan waiting for the user's confirmation
	overlayOffer    // a target nothing can be delivered to: copy the text and go to its pane (DC-48)
)

// offerState is what the tower could not deliver, to copy, and the session whose pane to go to.
type offerState struct {
	alias, sessionID, provider, reason, text string
}

type offerMsg struct{ offer offerState }

// sendOrOffer registers like request, but when the daemon answers that nothing can be delivered to the target it
// offers to copy the text and go to that session's pane instead of failing.
func sendOrOffer(b Backend, method string, params any, notice string, clear bool, offer offerState) tea.Cmd {
	return func() tea.Msg {
		var out map[string]any
		err := call(b, 15*time.Second, method, params, &out)
		var coded *transport.Error
		if errors.As(err, &coded) && coded.Code == "delivery_unavailable" {
			offer.reason = coded.Message
			return offerMsg{offer}
		}
		if id, ok := out["instruction_id"].(string); ok && err == nil {
			notice += " · 등록 " + id
		}
		return doneMsg{notice, err, clear}
	}
}

// copyAndGo copies the text and, inside tmux with the wmux key installed, opens the list layer on this screen's
// client with the session selected; the user moves with Enter and pastes there.
func copyAndGo(o offerState, home string, open bool) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		where, err := Copier(ctx, o.text)
		if err != nil {
			return doneMsg{notice: "복사하지 못했습니다", err: err}
		}
		notice := "복사했습니다(" + where + "). tmux의 wmux 키로 목록을 열어 " + o.alias + "를 고르고, 그 pane에 붙여 넣으세요"
		if open {
			socket, pane := CurrentPane()
			switch {
			case socket == "" || home == "":
				notice += " (tmux 밖이라 목록을 대신 열지 못했습니다)"
			default:
				if err := goTo(ctx, socket, pane, home, o.sessionID); err != nil {
					notice += " (목록을 대신 열지 못했습니다: " + err.Error() + ")"
				} else {
					notice = "복사했습니다(" + where + "). 열린 목록에서 Enter로 " + o.alias + "에 이동한 뒤 붙여 넣으세요(Cmd+V 또는 prefix+])"
				}
			}
		}
		return doneMsg{notice: notice, clear: true}
	}
}

// relayState is a reply the user picked to relay, and where it goes.
type relayState struct {
	reply    controller.ReplyRecord
	from     string // alias of the source session
	choosing bool   // the target is being chosen in the session list
	target   string // session_id
	note     string
}

// Tower is the screen of one tower (DESIGN 11.2).
type Tower struct {
	backend Backend
	towerID string
	waiting map[string]string // instruction ID -> why it is held back (from the daemon's last pass)
	// Home is the state folder; when set, empty tmux views are cleaned up on the refresh cycle.
	Home      string
	lastClean time.Time

	width, height int
	loaded        bool
	fatal         string

	snap    controller.Snapshot
	tower   controller.TowerSummary
	names   eventNames
	entries []string
	history historyViewport

	input       textarea.Model
	restored    bool
	draftSaved  string
	draftDirty  time.Time
	timing      controller.ConditionKind
	focus       focusArea
	detail      detailMode
	selected    string // session_id, stable across refreshes
	selEpoch    int    // epoch of the selected session when the user chose it
	replies     []controller.ReplyRecord
	repliesFor  string
	replyCursor int
	queueCursor int
	preview     []string
	previewFor  string
	previewErr  string
	relay       *relayState
	overlay     overlayKind
	offer       *offerState
	diag        []providerStatus
	diagErr     string
	notice      string
	noticeErr   bool
	tab         int // narrow screens: 0 기록, 1 세션, 2 상세
	quitting    bool
	listCursor  int
	proposal    *controller.Proposal // the latest proposal still waiting
	mainBusy    bool
	editing     *controller.Instruction // the queue item whose body is in the input
	attempts    []controller.AttemptRecord
	attemptsFor string
}

func (t *Tower) hasMain() bool { return t.tower.MainProvider != "" }

type listRow struct {
	towerID, sessionID, label string
}

func (t *Tower) listRows() []listRow {
	var rows []listRow
	for _, tw := range t.snap.Towers {
		mark := "  "
		if tw.ID == t.towerID {
			mark = "· "
		}
		rows = append(rows, listRow{towerID: tw.ID, label: mark + "▾ " + tw.Name + "  " + itoa(len(tw.Sessions)) + " 세션 · 주의 " + itoa(tw.Attention)})
		for _, s := range tw.Sessions {
			state := activityLabel(s.Activity)
			if s.Epoch == 0 {
				state = "제외됨"
			}
			rows = append(rows, listRow{towerID: tw.ID, sessionID: s.SessionID, label: "      " + s.Alias + "  " + providerLabel(s.Provider) + "  " + state})
		}
	}
	return rows
}

// switchTower keeps the current draft under its own tower and opens the other tower's state (DESIGN 11.1).
func (t *Tower) switchTower(id, session string) tea.Cmd {
	if id == t.towerID {
		if session != "" {
			if s, ok := t.session(session); ok {
				t.selected, t.selEpoch = s.SessionID, s.Epoch
				t.replies, t.repliesFor, t.preview, t.previewFor = nil, "", nil, ""
				return t.refreshDetail(false)
			}
		}
		return nil
	}
	old, text, cursor := t.towerID, t.input.Value(), t.cursorOffset()
	save := func() tea.Msg {
		if text == "" {
			call(t.backend, 5*time.Second, "draft.delete", map[string]any{"controller_id": old}, nil)
		} else {
			call(t.backend, 5*time.Second, "draft.save", map[string]any{"controller_id": old,
				"draft": map[string]any{"text": text, "cursor": cursor}}, nil)
		}
		return nil
	}
	t.towerID, t.tower, t.entries, t.history = id, controller.TowerSummary{}, nil, historyViewport{width: t.history.width}
	t.input.Reset()
	t.restored, t.draftSaved, t.draftDirty = false, "", time.Time{}
	t.selected, t.selEpoch, t.relay, t.notice = session, 0, nil, ""
	t.replies, t.repliesFor, t.preview, t.previewFor, t.queueCursor, t.replyCursor = nil, "", nil, "", 0, 0
	t.applySnapshot(t.snap)
	if s, ok := t.session(session); ok {
		t.selEpoch = s.Epoch
	}
	return tea.Batch(save, loadHistory(t.backend, id), loadDraft(t.backend, id), loadSnapshot(t.backend)) // different towers: no order needed
}

// NewTower builds the screen of towerID.
func NewTower(b Backend, towerID string, width, height int) *Tower {
	input := textarea.New()
	input.Placeholder = "!A 테스트를 작성해줘   (대상: !별칭 또는 목록에서 선택)"
	input.Prompt = "› "
	input.ShowLineNumbers = false
	input.CharLimit = 0
	input.MaxHeight = 0
	input.SetVirtualCursor(false)
	input.Focus()
	t := &Tower{backend: b, towerID: towerID, input: input, timing: controller.Immediate,
		names: eventNames{aliases: map[string]string{}, instructions: map[string]controller.Instruction{}, taskSession: map[string]string{}}}
	t.resize(max(width, 1), max(height, 1))
	return t
}

func (t *Tower) Init() tea.Cmd {
	return tea.Batch(textarea.Blink, loadSnapshot(t.backend), loadHistory(t.backend, t.towerID), loadDraft(t.backend, t.towerID),
		waitEvent(t.backend), tick())
}

// sessions of this tower in creation order (never re-sorted, DESIGN 11.1).
func (t *Tower) sessions() []controller.SessionSummary { return t.tower.Sessions }

func (t *Tower) session(id string) (controller.SessionSummary, bool) {
	for _, s := range t.tower.Sessions {
		if s.SessionID == id {
			return s, true
		}
	}
	return controller.SessionSummary{}, false
}

func (t *Tower) byAlias(alias string) (controller.SessionSummary, bool) {
	for _, s := range t.tower.Sessions {
		if s.Alias == alias {
			return s, true
		}
	}
	return controller.SessionSummary{}, false
}

func (t *Tower) instructions() []controller.Instruction {
	var list []controller.Instruction
	for _, in := range t.snap.Instructions {
		if in.ControllerID == t.towerID && (t.selected == "" || in.Target.SessionID == t.selected) {
			list = append(list, in)
		}
	}
	return list
}

func (t *Tower) applySnapshot(snap controller.Snapshot) {
	t.snap = snap
	t.loaded = true
	found := false
	for _, tw := range snap.Towers {
		if tw.ID == t.towerID {
			t.tower, found = tw, true
		}
	}
	if !found {
		t.fatal = "관제탑 " + t.towerID + "을 찾지 못했습니다."
		return
	}
	for _, s := range t.tower.Sessions {
		t.names.aliases[s.SessionID] = s.Alias
	}
	for _, in := range snap.Instructions {
		t.names.instructions[in.ID] = in
	}
	if _, ok := t.session(t.selected); !ok {
		t.selected, t.selEpoch = "", 0
		if len(t.tower.Sessions) > 0 {
			t.selected, t.selEpoch = t.tower.Sessions[0].SessionID, t.tower.Sessions[0].Epoch
		}
	}
	if n := len(t.instructions()); t.queueCursor >= n {
		t.queueCursor = max(0, n-1)
	}
}

func (t *Tower) appendEntry(line string) {
	t.entries = append(t.entries, line)
	t.history.appendEntry(len(t.entries)-1, line)
}

func (t *Tower) setNotice(text string, isErr bool) { t.notice, t.noticeErr = text, isErr }

func (t *Tower) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		t.resize(msg.Width, msg.Height)
		return t, nil
	case snapshotMsg:
		if msg.err != nil {
			t.setNotice("데몬에서 상태를 읽지 못했습니다: "+msg.err.Error(), true)
			return t, nil
		}
		t.applySnapshot(msg.snap)
		return t, t.refreshDetail(false)
	case historyMsg:
		if msg.err == nil {
			for _, e := range msg.events {
				t.names.learn(e)
			}
			for _, e := range msg.events {
				t.appendEntry(t.names.describe(e))
			}
		}
		return t, nil
	case eventMsg:
		cmds := []tea.Cmd{waitEvent(t.backend), loadSnapshot(t.backend)}
		if msg.event.ControllerID == t.towerID {
			t.names.learn(msg.event)
			t.appendEntry(t.names.describe(msg.event))
			switch msg.event.Kind {
			case "task.response_ready", "task.completed":
				if t.detail == detailReplies {
					cmds = append(cmds, loadReplies(t.backend, t.towerID, t.selected))
				}
			case "main.message":
				var m controller.MainMessage
				json.Unmarshal(msg.event.Body, &m)
				if m.Role != "user" {
					t.mainBusy = false
				}
				if m.Role == "main" && m.ProposalID != "" {
					cmds = append(cmds, loadProposal(t.backend, t.towerID, m.ProposalID))
				}
			case "main.confirmed", "main.rejected":
				if t.proposal != nil && t.proposal.ID == msg.event.Subject {
					t.proposal = nil
					if t.overlay == overlayProposal {
						t.overlay = overlayNone
					}
				}
			}
		}
		return t, tea.Batch(cmds...)
	case resyncMsg:
		return t, tea.Batch(waitEvent(t.backend), loadSnapshot(t.backend))
	case closedMsg:
		t.setNotice("데몬 연결이 끊겼습니다. 입력은 보존됩니다. wmux daemon run을 확인한 뒤 다시 여세요.", true)
		return t, nil
	case repliesMsg:
		if msg.sessionID == t.selected {
			t.replies, t.repliesFor = msg.list, msg.sessionID
			if t.replyCursor >= len(t.replies) {
				t.replyCursor = max(0, len(t.replies)-1)
			}
			if msg.err != nil {
				t.setNotice("답변을 읽지 못했습니다: "+msg.err.Error(), true)
			}
		}
		return t, nil
	case previewMsg:
		if msg.sessionID == t.selected {
			t.preview, t.previewFor, t.previewErr = msg.lines, msg.sessionID, ""
			if msg.err != nil {
				t.preview, t.previewErr = nil, msg.err.Error()
			}
		}
		return t, nil
	case draftMsg:
		if msg.found && t.input.Value() == "" {
			t.input.SetValue(msg.text)
			t.setCursorOffset(msg.cursor)
			t.restored = true
			t.draftSaved = msg.text
		}
		return t, nil
	case proposalMsg:
		if msg.err == nil && msg.proposal.State == "proposed" {
			p := msg.proposal
			t.proposal = &p
			if t.overlay == overlayNone {
				t.overlay = overlayProposal
			}
		}
		return t, nil
	case attemptsMsg:
		t.attempts, t.attemptsFor = msg.list, msg.instructionID
		return t, nil
	case diagMsg:
		t.diag, t.diagErr = msg.list, ""
		if msg.err != nil {
			t.diagErr = msg.err.Error()
		}
		return t, nil
	case doneMsg:
		if msg.err != nil {
			t.setNotice(msg.notice+" 실패: "+msg.err.Error(), true)
			return t, nil
		}
		t.setNotice(msg.notice, false)
		cmds := []tea.Cmd{loadSnapshot(t.backend)}
		if msg.clear {
			t.input.Reset()
			t.restored = false
			t.draftSaved = ""
			cmds = append(cmds, request(t.backend, "draft.delete", map[string]any{"controller_id": t.towerID}, msg.notice, false))
		}
		return t, tea.Batch(cmds...)
	case waitingMsg:
		t.waiting = msg
		return t, nil
	case offerMsg:
		offer := msg.offer
		t.offer, t.overlay = &offer, overlayOffer
		return t, nil
	case tickMsg:
		cmds := []tea.Cmd{tick(), t.saveDraft(), loadWaiting(t.backend, t.towerID)}
		if t.Home != "" && time.Since(t.lastClean) > 30*time.Second {
			t.lastClean = time.Now()
			home := t.Home
			cmds = append(cmds, func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				CleanupViews(ctx, home)
				return nil
			})
		}
		return t, tea.Batch(cmds...)
	case tea.PasteMsg:
		if t.overlay != overlayNone || t.focus != focusInput {
			return t, nil
		}
	case tea.KeyPressMsg:
		if cmd, handled := t.key(msg); handled {
			return t, cmd
		}
		if t.focus != focusInput || t.overlay != overlayNone {
			return t, nil
		}
	}
	before := t.input.Value()
	var cmd tea.Cmd
	t.input, cmd = t.input.Update(msg)
	if t.input.Value() != before {
		t.restored = false
		t.draftDirty = time.Now()
	}
	return t, cmd
}

// saveDraft stores the draft a moment after the last change (DESIGN 11.1: text and cursor only, 0600).
func (t *Tower) saveDraft() tea.Cmd {
	text := t.input.Value()
	if text == t.draftSaved || t.draftDirty.IsZero() || time.Since(t.draftDirty) < time.Second {
		return nil
	}
	t.draftSaved = text
	if text == "" {
		return request(t.backend, "draft.delete", map[string]any{"controller_id": t.towerID}, "", false)
	}
	cursor := t.cursorOffset()
	return func() tea.Msg {
		call(t.backend, 5*time.Second, "draft.save", map[string]any{"controller_id": t.towerID,
			"draft": map[string]any{"text": text, "cursor": cursor}}, nil)
		return nil
	}
}

// key handles keys that are not text. It reports whether the key was taken.
func (t *Tower) key(k tea.KeyPressMsg) (tea.Cmd, bool) {
	s := k.String()
	if s == "ctrl+c" {
		t.quitting = true
		t.draftDirty = time.Now().Add(-time.Hour)
		return tea.Sequence(t.saveDraft(), tea.Quit), true
	}
	switch t.overlay {
	case overlayHelp, overlayDiagnostics:
		if s == "esc" || s == "f1" || s == "f8" || s == "q" {
			t.overlay = overlayNone
		}
		return nil, true
	case overlayList:
		rows := t.listRows()
		switch s {
		case "esc", "f3", "q":
			t.overlay = overlayNone
		case "up", "k":
			t.listCursor = max(0, t.listCursor-1)
		case "down", "j":
			t.listCursor = min(len(rows)-1, t.listCursor+1)
		case "enter":
			t.overlay = overlayNone
			if t.listCursor < len(rows) {
				r := rows[t.listCursor]
				return t.switchTower(r.towerID, r.sessionID), true
			}
		}
		return nil, true
	case overlayOffer:
		o := t.offer
		switch s {
		case "enter":
			t.overlay, t.offer = overlayNone, nil
			if o != nil {
				return copyAndGo(*o, t.Home, true), true
			}
		case "c":
			t.overlay, t.offer = overlayNone, nil
			if o != nil {
				return copyAndGo(*o, t.Home, false), true
			}
		case "esc", "q":
			t.overlay, t.offer = overlayNone, nil
			t.setNotice("보내지 않았습니다. 입력은 그대로 있습니다.", false)
		}
		return nil, true
	case overlayProposal:
		p := t.proposal
		switch s {
		case "enter":
			t.overlay = overlayNone
			if p != nil {
				return request(t.backend, "main.confirm", map[string]any{"controller_id": t.towerID, "proposal_id": p.ID}, "제안을 등록했습니다", false), true
			}
		case "esc", "x":
			t.overlay = overlayNone
			if p != nil {
				return request(t.backend, "main.reject", map[string]any{"controller_id": t.towerID, "proposal_id": p.ID}, "제안을 취소했습니다", false), true
			}
		case "n", "f9":
			t.overlay = overlayNone
			t.setNotice("제안은 그대로 둡니다. F9로 다시 열 수 있습니다.", false)
		}
		return nil, true
	case overlayRelay:
		switch s {
		case "enter":
			return t.sendRelay(), true
		case "esc":
			t.overlay = overlayNone
			t.setNotice("중계를 취소했습니다. 메모는 입력창에 남아 있습니다.", false)
		}
		return nil, true
	}
	switch s {
	case "f1":
		t.overlay = overlayHelp
		return nil, true
	case "f8":
		t.overlay, t.diag, t.diagErr = overlayDiagnostics, nil, ""
		return loadDiagnostics(t.backend), true
	case "f4":
		if t.tower.AutomationPaused {
			return request(t.backend, "automation.resume", map[string]any{"controller_id": t.towerID, "reason": "user"},
				"자동 전달을 재개했습니다. 기다리던 항목은 대기열 순서대로 이어 갑니다", false), true
		}
		return request(t.backend, "automation.pause", map[string]any{"controller_id": t.towerID, "reason": "user"},
			"자동 전달을 일시정지했습니다. 이미 넘긴 작업은 그대로이고, 지금 보내는 직접 지시는 나갑니다", false), true
	case "f6":
		enable := !t.tower.SharingEnabled
		return func() tea.Msg {
			var out map[string]int
			err := call(t.backend, 10*time.Second, "sharing.set", map[string]any{"controller_id": t.towerID, "enabled": enable}, &out)
			notice := "공유를 켰습니다. 에이전트가 wmux peers·tell·inbox를 쓸 수 있습니다"
			if !enable {
				notice = "공유를 껐습니다. 넘기지 않은 자율 메시지 " + itoa(out["cancelled_autonomous"]) + "개를 취소했습니다"
			}
			return doneMsg{notice: notice, err: err}
		}, true
	case "f9":
		if t.proposal != nil {
			t.overlay = overlayProposal
		} else {
			t.setNotice("확인을 기다리는 메인 제안이 없습니다.", false)
		}
		return nil, true
	case "f3":
		t.overlay, t.listCursor = overlayList, 0
		for i, r := range t.listRows() {
			if r.towerID == t.towerID && (r.sessionID == t.selected || (r.sessionID == "" && t.selected == "")) {
				t.listCursor = i
			}
		}
		return nil, true
	case "f2":
		t.detail = (t.detail + 1) % 3
		return t.refreshDetail(true), true
	case "f7":
		t.timing = map[controller.ConditionKind]controller.ConditionKind{controller.Immediate: "after_response",
			"after_response": "after_task_completion", "after_task_completion": controller.Immediate}[t.timing]
		return nil, true
	case "f5", "ctrl+s":
		return t.submit(), true
	case "tab", "shift+tab":
		order := []focusArea{focusInput, focusSessions, focusDetail}
		step := 1
		if s == "shift+tab" {
			step = 2
		}
		t.focus = order[(int(t.focus)+step)%3]
		if t.narrow() {
			t.tab = map[focusArea]int{focusInput: 0, focusSessions: 1, focusDetail: 2}[t.focus]
		}
		if t.focus == focusInput {
			return t.input.Focus(), true
		}
		t.input.Blur()
		return nil, true
	case "pgup":
		t.scrollHistory(-1)
		return nil, true
	case "pgdown":
		t.scrollHistory(1)
		return nil, true
	case "esc":
		if t.relay != nil {
			t.relay = nil
			t.setNotice("중계를 취소했습니다.", false)
			return nil, true
		}
		if t.editing != nil {
			t.editing = nil
			t.input.Reset()
			t.setNotice("수정을 취소했습니다.", false)
			return nil, true
		}
	}
	if isSubmitKey(k) {
		return t.submit(), true
	}
	switch t.focus {
	case focusSessions:
		return t.sessionKey(s), true
	case focusDetail:
		return t.detailKey(s), true
	}
	return nil, false
}

func (t *Tower) sessionKey(s string) tea.Cmd {
	list := t.sessions()
	if len(list) == 0 {
		return nil
	}
	index := 0
	for i, x := range list {
		if x.SessionID == t.selected {
			index = i
		}
	}
	switch s {
	case "up", "k":
		index = (index + len(list) - 1) % len(list)
	case "down", "j":
		index = (index + 1) % len(list)
	case "enter":
		if t.relay != nil && t.relay.choosing {
			t.relay.choosing, t.relay.target = false, list[index].SessionID
			t.focus = focusInput
			t.setNotice("중계 대상 "+list[index].Alias+" · 메모를 쓰고 F5로 확인하세요(비워도 됩니다). Esc 취소", false)
			return t.input.Focus()
		}
		t.focus = focusInput
		return t.input.Focus()
	default:
		return nil
	}
	if list[index].SessionID != t.selected {
		t.selected, t.selEpoch = list[index].SessionID, list[index].Epoch
		t.replies, t.repliesFor, t.replyCursor, t.preview, t.previewFor, t.queueCursor = nil, "", 0, nil, "", 0
		return t.refreshDetail(false)
	}
	return nil
}

func (t *Tower) detailKey(s string) tea.Cmd {
	switch t.detail {
	case detailReplies:
		switch s {
		case "up", "k":
			t.replyCursor = max(0, t.replyCursor-1)
		case "down", "j":
			t.replyCursor = min(max(0, len(t.replies)-1), t.replyCursor+1)
		case "c":
			if r, ok := t.currentReply(); ok {
				return copyText(r.Content)
			}
		case "m":
			if r, ok := t.currentReply(); ok {
				from := t.names.alias(t.selected)
				t.relay = &relayState{reply: r, from: from, choosing: true}
				t.focus = focusSessions
				t.setNotice(from+"의 답변을 중계합니다. 목록에서 대상을 고르고 Enter. Esc 취소", false)
			}
		case "r":
			return loadReplies(t.backend, t.towerID, t.selected)
		case "y":
			if r, ok := t.currentReply(); ok {
				if r.TaskState != controller.TaskCompletionPending {
					t.setNotice("완료 확인은 응답이 끝나 확인을 기다리는 작업에만 합니다(지금: "+taskStateLabel(r.TaskState)+").", true)
					return nil
				}
				return request(t.backend, "task.confirm", map[string]any{"controller_id": t.towerID, "task_run_id": r.TaskRunID, "reply_id": r.ReplyID},
					"이 답변으로 작업 완료를 확인했습니다", false)
			}
		}
	case detailQueue:
		list := t.instructions()
		switch s {
		case "up", "k":
			t.queueCursor = max(0, t.queueCursor-1)
		case "down", "j":
			t.queueCursor = min(max(0, len(list)-1), t.queueCursor+1)
		}
		if t.queueCursor >= len(list) {
			return nil
		}
		in := list[t.queueCursor]
		ref := map[string]any{"controller_id": t.towerID, "instruction_id": in.ID, "revision": in.Revision}
		var load tea.Cmd
		if t.attemptsFor != in.ID {
			load = loadAttempts(t.backend, t.towerID, in.ID)
		}
		switch s {
		case "e":
			if in.State != "registered" && in.State != "waiting_condition" && in.State != "waiting_target" {
				t.setNotice("이미 전송했거나 끝난 지시는 고칠 수 없습니다("+instructionStateLabel(in.State)+").", true)
				return load
			}
			edit := in
			t.editing = &edit
			t.input.SetValue(in.Body)
			t.focus = focusInput
			t.setNotice("지시 "+in.ID+"를 고칩니다. F5로 저장, Esc로 취소", false)
			return tea.Batch(load, t.input.Focus())
		case "s":
			// DC-48: the user sends a held instruction now (its condition met), at the revision shown.
			if in.State != "registered" {
				t.setNotice("조건이 맞아 기다리는 지시만 지금 보낼 수 있습니다("+instructionStateLabel(in.State)+").", true)
				return load
			}
			return request(t.backend, "instruction.send_now", ref, "지금 보내기로 확인했습니다. 대상이 준비되면 보냅니다", false)
		case "x":
			return request(t.backend, "instruction.cancel", ref, "지시를 취소했습니다", false)
		case "t":
			return request(t.backend, "instruction.retry", ref, "다시 보내도록 했습니다", false)
		case "a":
			ref["resolution"] = controller.ResolvedReceived
			return request(t.backend, "instruction.resolve", ref, "받은 것으로 정리했습니다", false)
		case "n":
			ref["resolution"] = controller.ResolvedNotReceived
			return request(t.backend, "instruction.resolve", ref, "안 받은 것으로 정리했습니다(다시 보내기 가능)", false)
		case "K", "J":
			index := max(0, t.queueCursor-1)
			if s == "J" {
				index = t.queueCursor + 1
			}
			t.queueCursor = min(index, len(list)-1)
			return request(t.backend, "instruction.move", map[string]any{"controller_id": t.towerID, "instruction_id": in.ID, "index": index},
				"순서를 바꿨습니다", false)
		}
		if len(list) > 0 && t.queueCursor < len(list) && t.attemptsFor != list[t.queueCursor].ID {
			return loadAttempts(t.backend, t.towerID, list[t.queueCursor].ID)
		}
		return load
	case detailPreview:
		if s == "r" || s == "enter" {
			return t.refreshDetail(true)
		}
	}
	return nil
}

func (t *Tower) currentReply() (controller.ReplyRecord, bool) {
	if t.repliesFor != t.selected || t.replyCursor >= len(t.replies) {
		return controller.ReplyRecord{}, false
	}
	return t.replies[t.replyCursor], true
}

// refreshDetail loads what the detail panel shows for the selected session. Preview reads the pane only when the
// user opens or refreshes it.
func (t *Tower) refreshDetail(user bool) tea.Cmd {
	if t.selected == "" {
		return nil
	}
	switch t.detail {
	case detailReplies:
		if t.repliesFor != t.selected || user {
			return loadReplies(t.backend, t.towerID, t.selected)
		}
	case detailPreview:
		if s, ok := t.session(t.selected); ok && s.Epoch > 0 && user {
			return loadPreview(t.backend, t.towerID, controller.SessionRef{SessionID: s.SessionID, Epoch: s.Epoch})
		}
	}
	return nil
}

// target resolves where the input goes: `!A text` names A; otherwise the selected session. The membership epoch is
// checked against what the user chose, so a restarted or rejoined session is never written to by surprise.
func (t *Tower) target(text string) (controller.SessionSummary, string, string) {
	if strings.HasPrefix(text, "!") {
		alias, body, _ := strings.Cut(strings.TrimPrefix(text, "!"), " ")
		s, ok := t.byAlias(alias)
		if !ok {
			return s, "", "관제탑에 별칭 " + alias + "인 세션이 없습니다."
		}
		if s.Epoch == 0 {
			return s, "", alias + "는 지금 관제 대상이 아닙니다(제외됨)."
		}
		return s, strings.TrimSpace(body), ""
	}
	s, ok := t.session(t.selected)
	switch {
	case !ok:
		return s, "", "대상을 목록에서 고르거나 !별칭으로 지정하세요. 이 관제탑에는 메인 에이전트가 없습니다."
	case s.Epoch == 0:
		return s, "", s.Alias + "는 지금 관제 대상이 아닙니다(제외됨)."
	case s.Epoch != t.selEpoch:
		was := t.selEpoch
		t.selEpoch = s.Epoch
		return s, "", s.Alias + "가 다시 시작되거나 다시 참여해 가입 세대가 바뀌었습니다(" + itoa(was) + "→" + itoa(s.Epoch) +
			"). 보내지 않았습니다. 확인한 뒤 다시 보내세요."
	}
	return s, text, ""
}

func (t *Tower) submit() tea.Cmd {
	text := strings.TrimSpace(t.input.Value())
	if t.relay != nil && !t.relay.choosing && t.relay.target != "" {
		t.relay.note = text
		t.overlay = overlayRelay
		return nil
	}
	if text == "" {
		return nil
	}
	if t.editing != nil {
		in := *t.editing
		t.editing = nil
		return request(t.backend, "instruction.edit", map[string]any{"controller_id": t.towerID, "instruction_id": in.ID,
			"revision": in.Revision, "body": text}, "지시 "+in.ID+"를 고쳤습니다", true)
	}
	if !strings.HasPrefix(text, "!") && t.hasMain() {
		// Plain text is for the main agent; it answers with a proposal the user confirms (DESIGN 10.2).
		t.mainBusy = true
		t.setNotice("메인에게 보냈습니다. 답을 기다리는 중…", false)
		return request(t.backend, "main.ask", map[string]any{"controller_id": t.towerID, "text": text}, "메인에게 보냈습니다. 답을 기다리는 중…", true)
	}
	s, body, problem := t.target(text)
	if problem != "" {
		t.setNotice(problem, true)
		return nil
	}
	if body == "" {
		t.setNotice("보낼 내용이 비어 있습니다.", true)
		return nil
	}
	ref := controller.SessionRef{SessionID: s.SessionID, Epoch: s.Epoch}
	offer := offerState{alias: s.Alias, sessionID: s.SessionID, provider: s.Provider, text: body}
	if t.timing == controller.Immediate {
		return sendOrOffer(t.backend, "instruction.direct", map[string]any{"controller_id": t.towerID, "target": ref, "body": body},
			s.Alias+"에 보냈습니다(지금)", true, offer)
	}
	// "응답 후"·"완료 후" wait on the selected session's current task (the target itself unless `!B` named another).
	source, ok := t.session(t.selected)
	if !ok || source.Epoch == 0 {
		source = s
	}
	return sendOrOffer(t.backend, "instruction.rule", map[string]any{"controller_id": t.towerID, "target": ref, "body": body,
		"condition": t.timing, "source_session": controller.SessionRef{SessionID: source.SessionID, Epoch: source.Epoch}},
		s.Alias+"에 "+conditionLabel(t.timing)+" 보내도록 등록했습니다("+source.Alias+"의 현재 작업 기준)", true, offer)
}

func (t *Tower) sendRelay() tea.Cmd {
	r := t.relay
	t.overlay = overlayNone
	target, ok := t.session(r.target)
	if !ok || target.Epoch == 0 {
		t.setNotice("중계 대상이 관제 대상이 아닙니다. 보내지 않았습니다.", true)
		return nil
	}
	t.relay = nil
	offer := offerState{alias: target.Alias, sessionID: target.SessionID, provider: target.Provider, text: controller.Payload(r.note, r.reply.Content)}
	return sendOrOffer(t.backend, "instruction.relay", map[string]any{"controller_id": t.towerID, "body": r.note, "material_reply_id": r.reply.ReplyID,
		"target": controller.SessionRef{SessionID: target.SessionID, Epoch: target.Epoch}}, r.from+"의 답변을 "+target.Alias+"에 중계했습니다", true, offer)
}

func (t *Tower) narrow() bool { return t.width < 96 }

func itoa(n int) string { return strconv.Itoa(n) }

// cursorOffset is the cursor as a rune offset into the draft (what the draft file keeps).
func (t *Tower) cursorOffset() int {
	lines := strings.Split(t.input.Value(), "\n")
	offset := 0
	for i := 0; i < t.input.Line() && i < len(lines); i++ {
		offset += utf8.RuneCountInString(lines[i]) + 1
	}
	return offset + t.input.Column()
}

// setCursorOffset puts the cursor back at a saved rune offset.
func (t *Tower) setCursorOffset(offset int) {
	lines := strings.Split(t.input.Value(), "\n")
	row, col := 0, offset
	for row < len(lines)-1 && col > utf8.RuneCountInString(lines[row]) {
		col -= utf8.RuneCountInString(lines[row]) + 1
		row++
	}
	t.input.MoveToBegin()
	for i := 0; t.input.Line() < row && i < 10000; i++ {
		t.input.CursorDown()
	}
	t.input.SetCursorColumn(col)
}
