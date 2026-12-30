package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/superlucky84/wmux/internal/store"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers"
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
	overlayUsage // account usage limits per provider (usage.go)
	overlayRelay // confirm a relay: source, full content, note
	overlayList  // towers and running agents
	overlaySource
	overlayRebind
	overlayProposal    // a main plan waiting for the user's confirmation
	overlayOffer       // a target nothing can be delivered to: copy the text and go to its pane (DC-48)
	overlayExclude     // confirm excluding an active session or removing an excluded session (DESIGN 11.4)
	overlayDeleteTower // confirm deleting a tower (original CLIs stay untouched)
	overlayPalette     // searchable command palette opened with Ctrl+K (DESIGN 11.4, DC-50)
	overlayPromote     // confirm promoting the last reply into a handoff or report, with its preview (DC-61)
	overlayEnded       // confirm removing every session whose CLI has ended (DC-65)
	overlayStatusLine  // confirm turning the limits of each session on or off (DC-67)
	overlayAutoRelay   // auto-relay and auto-promote settings and history (DC-68~DC-74)
)

type towerDeletedMsg struct {
	towerID string
	name    string
	err     error
}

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
			notice += " · ID " + id
		}
		return doneMsg{notice, err, clear}
	}
}

// copyAndGo copies the text and, when open is true inside tmux with the wmux key installed, jumps directly to
// the target session's pane in 1 step (falling back to a hold popup if needed; DESIGN 11.4, DC-50).
func copyAndGo(o offerState, home string, open bool) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		where, err := Copier(ctx, o.text)
		if err != nil {
			return doneMsg{notice: "복사하지 못했습니다", err: err}
		}
		notice := "복사했습니다(" + where + "). " + o.alias + " pane으로 이동해 붙여 넣으세요(Cmd+V 또는 prefix+])"
		if open {
			socket, pane := CurrentPane()
			switch {
			case socket == "" || home == "":
				notice += " (tmux 밖이라 자동 이동하지 못했습니다)"
			default:
				if err := jumpTo(ctx, socket, pane, home, "session:"+o.sessionID); err != nil {
					notice += " (바로 이동 실패: " + err.Error() + ")"
				} else {
					notice = "복사했습니다(" + where + "). " + o.alias + "의 원래 pane으로 바로 이동합니다. 붙여 넣으세요(Cmd+V 또는 prefix+])"
				}
			}
		}
		return doneMsg{notice: notice, clear: true}
	}
}

// copyAndJump copies text (such as a Codex pairing command) and jumps straight to the session's pane.
func copyAndJump(text, alias, sessionID, home string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		where, err := Copier(ctx, text)
		if err != nil {
			return doneMsg{notice: "복사하지 못했습니다", err: err}
		}
		socket, pane := CurrentPane()
		if socket == "" || home == "" || sessionID == "" {
			return doneMsg{notice: "복사했습니다(" + where + "). " + alias + " pane에 붙여 넣어 실행하세요: " + text}
		}
		if err := jumpTo(ctx, socket, pane, home, "session:"+sessionID); err != nil {
			return doneMsg{notice: "복사했습니다(" + where + "), 바로 이동 실패: " + err.Error()}
		}
		return doneMsg{notice: "복사했습니다(" + where + "). " + alias + " pane으로 이동합니다 — 붙여 넣고 Enter를 누르세요"}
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
	suggest   suggestState // new agents to suggest for joining (suggest.go)

	width, height int
	loaded        bool
	fatal         string

	snap          controller.Snapshot
	tower         controller.TowerSummary
	names         eventNames
	rawEvents     []controller.Event
	entries       []string
	history       historyViewport
	repliesLoaded map[string]bool

	input        textarea.Model
	restored     bool
	draftSaved   string
	draftDirty   time.Time
	inputHistory map[string][]string // tower_id -> sent instructions (oldest..newest)
	histIdx      int                 // -1 when not browsing history
	histDraft    string              // unsent draft stashed while browsing history
	completion   *completionState    // active Tab completion cycle in focusInput
	timing       controller.ConditionKind
	focus        focusArea
	detail       detailMode
	// detailHidden folds the detail column on wide screens so the activity log, the main agent conversation,
	// gets the room. Ctrl+D toggles it; a folded detail still shows while it has the focus (Tab peeks).
	detailHidden bool
	selected     string // session_id, stable across refreshes
	selEpoch     int    // epoch of the selected session when the user chose it
	sessionTop   int    // index of the first visible session card in the session list column
	replies      []controller.ReplyRecord
	repliesFor   string
	replyCursor  int
	queueCursor  int
	rule         controller.Instruction
	ruleReply    controller.ReplyRecord
	scroll       int
	preview      []string
	previewFor   string
	previewErr   string
	relay        *relayState
	overlay      overlayKind
	invite       *inviteForm
	launch       *launchForm
	cont         *continueForm
	rename       *renameForm
	role         *roleForm
	mainForm     *mainForm // choosing the main agent of a tower without one (mainchoice.go)
	notify       *notifyForm
	tmpl         *templateForm
	prefix       bool
	offer        *offerState
	diag         []providerStatus
	diagErr      string
	usage        []UsageStatus
	usageErr     string
	usageAsked   time.Time // when the limits were last asked for
	usageWaiting bool      // a usage.get is on its way
	notice       string
	noticeErr    bool
	noticeAt     time.Time // when the notice was set: a newer join suggestion shows in its place
	tab          int       // narrow screens: 0 기록, 1 세션, 2 상세
	quitting     bool

	// StatusLines turn the limits of each session on and off, by provider (statusline.go); nil offers no keys.
	StatusLines    map[string]StatusLineSetting
	statusLines    map[string]StatusLine // as last looked at
	lineAsk        *statusLineAsk
	statusLineNote string // how the last change went
	statusLineErr  bool

	eventTowers   []store.EventTower
	listCursor    string // row id, stable when the agents or towers change
	listAgents    *agentList
	paletteQuery  string
	paletteCursor int
	deleteTower   *controller.TowerSummary
	ended         []controller.SessionSummary // what overlayEnded offers to remove, at the epochs it showed
	promote       *controller.PromotePreview  // what `p` would promote, shown before it is confirmed
	proposal      *controller.Proposal        // the latest proposal still waiting
	propState     *proposalEditorState

	mainBusy    bool
	editing     *controller.Instruction // the queue item whose body is in the input
	attempts    []controller.AttemptRecord
	attemptsFor string
	seenLocally map[string]string // session_id -> reply_id marked seen locally before next snapshot
	// orderHeldUntil keeps the recent order still while the user moves through the session list.
	orderHeldUntil time.Time

	autoRelay       controller.RelayStatus
	autoRelayErr    string
	autoRelayLoaded bool
}

func (t *Tower) hasMain() bool { return t.tower.MainProvider != "" }

func (t *Tower) unreadCount() int {
	n := 0
	for _, s := range t.tower.Sessions {
		if isUnreadReply(s) {
			n++
		}
	}
	return n
}

func (t *Tower) listRows() []pickerRow {
	var rows []pickerRow
	for _, tw := range t.snap.Towers {
		mark := "  "
		if tw.ID == t.towerID {
			mark = "· "
		}
		unread := 0
		for _, s := range tw.Sessions {
			if isUnreadReply(s) {
				unread++
			}
		}
		head := mark + "▾ " + tw.Name + "  " + itoa(len(tw.Sessions)) + " 세션 · 주의 " + itoa(tw.Attention)
		if unread > 0 {
			head += " · 새 응답 " + itoa(unread)
		}
		rows = append(rows, pickerRow{id: "tower:" + tw.ID, towerID: tw.ID, label: head})
		for _, s := range tw.Sessions {
			sess := s
			icon, _ := activityStyle(s)
			state := sessionActivityDisplay(s)
			rows = append(rows, pickerRow{id: "session:" + s.SessionID, towerID: tw.ID, sessionID: s.SessionID,
				session: &sess, label: "    " + icon + " " + s.Alias + "  " + providerLabel(s.Provider) + "  " + state})
		}
	}
	return append(rows, eventRows(t.eventTowers, "")...)
}

// switchTower keeps the current draft under its own tower and opens the other tower's state (DESIGN 11.1).
func (t *Tower) switchTower(id, session string) tea.Cmd {
	if id == t.towerID {
		if session != "" {
			if s, ok := t.session(session); ok {
				t.selected, t.selEpoch = s.SessionID, s.Epoch
				t.replies, t.repliesFor, t.preview, t.previewFor = nil, "", nil, ""
				return tea.Batch(t.refreshDetail(false), t.markSessionSeen(s.SessionID))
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
	t.towerID, t.tower, t.rawEvents, t.entries, t.history = id, controller.TowerSummary{}, nil, nil, historyViewport{width: t.history.width}
	SaveLastTower(t.Home, id)
	retag := func() tea.Msg {
		if t.Home != "" {
			tagPaneTower(id)
		}
		return nil
	}
	t.repliesLoaded = map[string]bool{}
	t.input.Reset()
	t.restored, t.draftSaved, t.draftDirty = false, "", time.Time{}
	t.resetInputHistoryNav()
	t.completion = nil
	t.selected, t.selEpoch, t.sessionTop, t.relay, t.notice = session, 0, 0, nil, ""
	t.replies, t.repliesFor, t.preview, t.previewFor, t.queueCursor, t.replyCursor = nil, "", nil, "", 0, 0
	t.proposal, t.propState, t.role, t.tmpl, t.mainForm = nil, nil, nil, nil, nil
	t.autoRelay, t.autoRelayErr, t.autoRelayLoaded = controller.RelayStatus{}, "", false
	if t.overlay == overlayProposal || t.overlay == overlayEnded || t.overlay == overlayAutoRelay {
		t.overlay = overlayNone
	}
	t.applySnapshot(t.snap)
	if s, ok := t.session(session); ok {
		t.selEpoch = s.Epoch
	}
	return tea.Batch(save, retag, loadHistory(t.backend, id), loadDraft(t.backend, id), loadSnapshot(t.backend)) // different towers: no order needed
}

// NewTower builds the screen of towerID.
func NewTower(b Backend, towerID string, width, height int) *Tower {
	input := textarea.New()
	input.Placeholder = "!A 테스트를 작성해줘   (Enter 보내기 · Shift+Enter/Ctrl+J 줄바꿈)"
	input.ShowLineNumbers = false
	input.CharLimit = 0
	// One line that grows with the content, like other AI CLIs; only the first row carries the prompt.
	input.SetPromptFunc(2, func(info textarea.PromptInfo) string {
		if info.LineNumber == 0 {
			return "› "
		}
		return "  "
	})
	input.DynamicHeight = true
	input.MinHeight = 1
	input.MaxHeight = 8
	input.MaxContentHeight = 1 << 20
	input.SetVirtualCursor(false)
	input.Focus()
	t := &Tower{backend: b, towerID: towerID, input: input, timing: controller.Immediate, detailHidden: true,
		histIdx: -1, inputHistory: map[string][]string{},
		repliesLoaded: map[string]bool{},
		names: eventNames{aliases: map[string]string{}, instructions: map[string]controller.Instruction{},
			taskSession: map[string]string{}, replies: map[string]controller.ReplyRecord{}}}
	t.resize(max(width, 1), max(height, 1))
	return t
}

func (t *Tower) Init() tea.Cmd {
	return tea.Batch(textarea.Blink, loadSnapshot(t.backend), loadHistory(t.backend, t.towerID), loadDraft(t.backend, t.towerID),
		waitEvent(t.backend), t.loadUsage(false), tick())
}

// sessions of this tower ordered according to tower.SessionSort.
func (t *Tower) sessions() []controller.SessionSummary { return t.tower.Sessions }

func (t *Tower) session(id string) (controller.SessionSummary, bool) {
	for _, s := range t.tower.Sessions {
		if s.SessionID == id {
			return s, true
		}
	}
	return controller.SessionSummary{}, false
}

func (t *Tower) byAlias(ref string) (controller.SessionSummary, bool) {
	for _, s := range t.tower.Sessions {
		if s.Alias == ref {
			return s, true
		}
	}
	if n, err := strconv.Atoi(ref); err == nil && strconv.Itoa(n) == ref {
		if i := indexOfNumber(t.tower.Sessions, n); i >= 0 {
			return t.tower.Sessions[i], true
		}
	}
	return controller.SessionSummary{}, false
}

// sessionNumber is what `!N` and the 1-9 keys call the session at position i (an older daemon sends none).
func sessionNumber(list []controller.SessionSummary, i int) int {
	if n := list[i].Number; n > 0 {
		return n
	}
	return i + 1
}

func indexOfNumber(list []controller.SessionSummary, n int) int {
	for i := range list {
		if sessionNumber(list, i) == n {
			return i
		}
	}
	return -1
}

// orderHold is how long the recent order stays still after the user moves through the list. Reading a new reply
// changes that session's place, and the next one must not slip past the cursor.
const orderHold = 5 * time.Second

func (t *Tower) holdOrder() {
	if t.tower.SessionSort == controller.SessionSortRecent {
		t.orderHeldUntil = nowFunc().Add(orderHold)
	}
}

// keepOrder returns next in the order already on screen, with sessions not shown yet at the end.
func keepOrder(shown, next []controller.SessionSummary) []controller.SessionSummary {
	place := make(map[string]int, len(shown))
	for i, s := range shown {
		place[s.SessionID] = i - len(shown)
	}
	kept := slices.Clone(next)
	slices.SortStableFunc(kept, func(a, b controller.SessionSummary) int { return place[a.SessionID] - place[b.SessionID] })
	return kept
}

func splitBangTarget(text string) (token, body string) {
	rest := strings.TrimPrefix(text, "!")
	if i := strings.IndexAny(rest, " \t\n\r"); i >= 0 {
		return rest[:i], strings.TrimSpace(rest[i:])
	}
	return rest, ""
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
	for i, tw := range snap.Towers {
		if tw.ID == t.towerID {
			if tw.SessionSort == controller.SessionSortRecent && t.tower.ID == tw.ID && t.tower.SessionSort == tw.SessionSort &&
				nowFunc().Before(t.orderHeldUntil) {
				tw.Sessions = keepOrder(t.tower.Sessions, tw.Sessions)
				t.snap.Towers[i] = tw
			}
			t.tower, found = tw, true
		}
	}
	if !found {
		t.fatal = "관제탑 " + t.towerID + "을 찾지 못했습니다."
		return
	}
	if len(t.seenLocally) > 0 {
		for i := range t.tower.Sessions {
			s := &t.tower.Sessions[i]
			if s.UnreadReply && s.LastReplyID != "" && t.seenLocally[s.SessionID] == s.LastReplyID {
				s.UnreadReply = false
				if t.tower.Unread > 0 {
					t.tower.Unread--
				}
			}
		}
		for i := range t.snap.Towers {
			if t.snap.Towers[i].ID == t.towerID {
				t.snap.Towers[i] = t.tower
				break
			}
		}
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
	t.pruneInvitePairings()
	t.pruneLaunchPairing()
	t.pruneContinuePairing()
}

func (t *Tower) appendEntry(line string) {
	t.entries = append(t.entries, line)
	t.history.appendEntry(len(t.entries)-1, line)
}

func (t *Tower) appendEvent(e controller.Event) {
	if e.Kind == "session.tmux_updated" {
		return // internal metadata sync; triggers snapshot refresh without timeline noise
	}
	t.names.learn(e)
	t.rawEvents = append(t.rawEvents, e)
	t.appendEntry(t.names.describe(e))
}

// rebuildHistory re-renders timeline lines from raw events whenever newly loaded aliases, instructions, or
// replies resolve earlier placeholders, without changing the user's scroll position.
func (t *Tower) rebuildHistory() {
	if len(t.rawEvents) == 0 || len(t.rawEvents) != len(t.entries) {
		return
	}
	changed := false
	for i, e := range t.rawEvents {
		next := t.names.describe(e)
		if next != t.entries[i] {
			t.entries[i] = next
			changed = true
		}
	}
	if changed {
		t.history.replace(t.entries)
	}
}

func (t *Tower) jumpToSession(sessionID string) tea.Cmd {
	s, ok := t.session(sessionID)
	if !ok {
		t.setNotice("이동할 세션을 먼저 고르세요.", true)
		return nil
	}
	return t.jumpToMember(s)
}

func (t *Tower) selectedPairingCmd() (controller.SessionSummary, string, bool) {
	if s, ok := t.session(t.selected); ok && s.PairingPending && s.PairingCode != "" {
		return s, "!wmux join --code " + s.PairingCode, true
	}
	return controller.SessionSummary{}, "", false
}

func (t *Tower) markSessionSeen(sessionID string) tea.Cmd {
	s, ok := t.session(sessionID)
	if !ok || !isUnreadReply(s) {
		return nil
	}
	if s.LastReplyID != "" {
		if t.seenLocally == nil {
			t.seenLocally = map[string]string{}
		}
		t.seenLocally[sessionID] = s.LastReplyID
	}
	for i := range t.tower.Sessions {
		if t.tower.Sessions[i].SessionID == sessionID {
			t.tower.Sessions[i].UnreadReply = false
			if t.tower.Unread > 0 {
				t.tower.Unread--
			}
			break
		}
	}
	for i := range t.snap.Towers {
		if t.snap.Towers[i].ID == t.towerID {
			t.snap.Towers[i] = t.tower
			break
		}
	}
	return t.markSessionSeenRPC(t.towerID, sessionID, s.LastReplyID)
}

func (t *Tower) markSessionSeenRPC(towerID, sessionID, replyID string) tea.Cmd {
	return func() tea.Msg {
		_ = call(t.backend, 5*time.Second, "session.seen", map[string]any{
			"controller_id": towerID,
			"session_id":    sessionID,
			"reply_id":      replyID,
		}, nil)
		return nil
	}
}

func (t *Tower) jumpToMember(s controller.SessionSummary) tea.Cmd {
	if s.Epoch == 0 {
		t.setNotice(s.Alias+"는 지금 관제 대상이 아닙니다(제외됨). 이동하지 않았습니다.", true)
		return nil
	}
	seenCmd := t.markSessionSeen(s.SessionID)
	var jumpCmd tea.Cmd
	if s.PairingPending && s.PairingCode != "" {
		jumpCmd = copyAndJump("!wmux join --code "+s.PairingCode, s.Alias, s.SessionID, t.Home)
	} else {
		jumpCmd = t.jumpToTarget("session:"+s.SessionID, s.Alias)
	}
	if seenCmd != nil {
		return tea.Batch(seenCmd, jumpCmd)
	}
	return jumpCmd
}

func (t *Tower) jumpToTarget(target, label string) tea.Cmd {
	home := t.Home
	return func() tea.Msg {
		socket, pane := CurrentPane()
		if socket == "" || home == "" {
			return doneMsg{notice: "tmux 안에서 실행한 관제 화면에서만 원래 pane으로 이동할 수 있습니다", err: errors.New("tmux 환경이 아닙니다")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := jumpTo(ctx, socket, pane, home, target); err != nil {
			return doneMsg{notice: label + " pane 이동", err: err}
		}
		return doneMsg{notice: label + "의 원래 pane으로 이동합니다"}
	}
}

func (t *Tower) loadMissingReplies() []tea.Cmd {
	var cmds []tea.Cmd
	for _, s := range t.tower.Sessions {
		if !t.repliesLoaded[s.SessionID] {
			t.repliesLoaded[s.SessionID] = true
			cmds = append(cmds, loadReplies(t.backend, t.towerID, s.SessionID))
		}
	}
	return cmds
}

func (t *Tower) setNotice(text string, isErr bool) {
	t.notice, t.noticeErr, t.noticeAt = text, isErr, time.Now()
}

func (t *Tower) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		t.resize(msg.Width, msg.Height)
		if t.invite != nil && t.invite.alias != nil {
			t.invite.alias.SetWidth(max(1, t.width-20))
		}
		if t.launch != nil {
			t.launch.projectRoot.SetWidth(max(16, min(64, t.width-24)))
			t.launch.alias.SetWidth(max(12, min(40, t.width-24)))
		}
		if t.cont != nil {
			t.cont.projectRoot.SetWidth(max(16, min(64, t.width-24)))
		}
		if t.role != nil {
			t.role.input.SetWidth(max(16, min(56, t.width-20)))
		}
		if t.proposalEditing() {
			t.propState.input.SetWidth(max(16, t.width-16))
		}
		return t, nil
	case snapshotMsg:
		if msg.err != nil {
			t.setNotice("데몬에서 상태를 읽지 못했습니다: "+msg.err.Error(), true)
			return t, nil
		}
		t.applySnapshot(msg.snap)
		t.rebuildHistory()
		cmds := t.loadMissingReplies()
		if cmd := t.refreshDetail(false); cmd != nil {
			cmds = append(cmds, cmd)
		}
		return t, tea.Batch(cmds...)
	case refreshedMsg:
		if msg.err != nil {
			t.setNotice("세션 상태 갱신 실패: "+msg.err.Error(), true)
			return t, nil
		}
		_, cmd := t.Update(snapshotMsg{snap: msg.snap})
		t.applyRefreshed(msg)
		return t, cmd
	case historyMsg:
		if msg.err == nil {
			for _, e := range msg.events {
				t.names.learn(e)
			}
			for _, e := range msg.events {
				t.appendEvent(e)
			}
		}
		return t, nil
	case eventMsg:
		cmds := []tea.Cmd{waitEvent(t.backend), loadSnapshot(t.backend)}
		if msg.event.ControllerID == t.towerID {
			t.appendEvent(msg.event)
			switch msg.event.Kind {
			case "task.response_ready", "task.completed":
				targetSess := t.names.taskSession[msg.event.Subject]
				if targetSess == "" {
					targetSess = t.selected
				}
				if targetSess != "" {
					cmds = append(cmds, loadReplies(t.backend, t.towerID, targetSess))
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
					t.propState = nil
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
	case sourceMsg:
		if t.overlay == overlaySource && msg.selection == t.rule.Selection() {
			if msg.err != nil {
				t.overlay = overlayNone
				t.setNotice(msg.err.Error(), true)
			} else {
				t.ruleReply = msg.reply
			}
		}
		return t, nil
	case repliesMsg:
		if msg.err == nil {
			for _, r := range msg.list {
				t.names.replies[r.ReplyID] = r
			}
			t.rebuildHistory()
		}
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
				t.scroll = 0
				t.overlay = overlayProposal
			}
		}
		return t, nil
	case attemptsMsg:
		t.attempts, t.attemptsFor = msg.list, msg.instructionID
		return t, nil
	case usageMsg:
		t.onUsage(msg)
		return t, nil
	case statusLinesMsg:
		t.statusLines = msg
		return t, nil
	case statusLineAsk:
		t.onStatusLineAsk(msg)
		return t, nil
	case statusLineDoneMsg:
		return t, t.onStatusLineDone(msg)
	case autoRelayMsg:
		t.onAutoRelay(msg)
		return t, nil
	case autoRelayUpdatedMsg:
		return t, t.onAutoRelayUpdated(msg)
	case diagMsg:
		t.diag, t.diagErr = msg.list, ""
		if msg.err != nil {
			t.diagErr = msg.err.Error()
		}
		return t, nil
	case inviteCandidatesMsg:
		if t.invite != msg.form {
			return t, nil
		}
		f := t.invite
		f.loading, f.candidates, f.index = false, nil, 0
		if f.selected == nil {
			f.selected = map[string]bool{}
		}
		if msg.err != nil {
			f.err = "초대 후보를 읽지 못했습니다. " + msg.err.Error()
			return t, nil
		}
		valid := map[string]bool{}
		var unjoined, otherTower []inviteCandidate
		for _, candidate := range msg.list {
			if candidate.Provider == "" {
				continue
			}
			switch {
			case candidate.JoinedSessionID == "":
				unjoined = append(unjoined, candidate)
				valid[candidate.PaneID] = true
			case candidate.JoinedControllerID != "" && candidate.JoinedControllerID != t.towerID:
				otherTower = append(otherTower, candidate)
				valid[candidate.PaneID] = true
			}
		}
		f.candidates = append(unjoined, otherTower...)
		for paneID := range f.selected {
			if !valid[paneID] {
				delete(f.selected, paneID)
			}
		}
		return t, t.preselectSuggested(f)
	case suggestLoadedMsg:
		t.applySuggest(msg)
		return t, nil
	case agentsLoadedMsg:
		if t.overlay == overlayList && t.listAgents != nil && t.listAgents == msg.request {
			*t.listAgents = msg.list
		}
		return t, nil
	case invitedMsg:
		f := t.invite
		f.submitting = false
		if msg.err != nil {
			f.err = "초대하지 못했습니다. " + msg.err.Error()
			return t, nil
		}
		notice := msg.alias + " 세션을 초대했습니다."
		if msg.fromTower != "" {
			notice = fmt.Sprintf("%s 세션을 '%s'에서 옮겨 초대했습니다.", msg.alias, msg.fromTower)
		}
		if f.candidates[f.index].Provider == "antigravity" {
			notice += " 그 대화에서 에이전트에게 wmux receive를 실행해 달라고 해 주세요."
		}
		t.setNotice(notice, false)
		f.invitedID, f.invitedAlias = msg.sessionID, msg.alias
		if msg.code != "" && f.candidates[f.index].Provider == "codex" {
			f.pairingCode = msg.code
		} else {
			t.invite = nil
		}
		return t, loadSnapshot(t.backend)
	case batchInvitedMsg:
		f := t.invite
		if f == nil {
			return t, loadSnapshot(t.backend)
		}
		f.submitting = false
		var invitedAliases []string
		var pairings []pairingItem
		var failed []string
		hasAgy := false
		for _, r := range msg.results {
			if r.err != nil {
				failed = append(failed, r.paneID+": "+r.err.Error())
				continue
			}
			invitedAliases = append(invitedAliases, r.alias)
			if r.provider == "antigravity" {
				hasAgy = true
			}
			if r.code != "" && r.provider == "codex" {
				pairings = append(pairings, pairingItem{
					paneID:    r.paneID,
					alias:     r.alias,
					sessionID: r.sessionID,
					code:      r.code,
				})
			}
		}
		switch {
		case len(invitedAliases) == 0 && len(failed) > 0:
			f.err = "일괄 초대 실패: " + strings.Join(failed, "; ")
			return t, nil
		case len(failed) > 0:
			t.setNotice(fmt.Sprintf("%d개 초대(%s), %d개 실패: %s", len(invitedAliases), strings.Join(invitedAliases, ", "), len(failed), failed[0]), true)
		default:
			notice := fmt.Sprintf("%d개 세션을 초대했습니다 (%s).", len(invitedAliases), strings.Join(invitedAliases, ", "))
			if hasAgy {
				notice += " Antigravity 대화에서는 wmux receive를 실행해 달라고 해 주세요."
			}
			t.setNotice(notice, false)
		}
		if len(pairings) > 0 {
			f.pairings, f.pairingIdx = pairings, 0
		} else {
			t.invite = nil
		}
		return t, loadSnapshot(t.backend)
	case batchDoneMsg:
		t.setNotice(msg.notice, msg.isErr)
		cmds := []tea.Cmd{loadSnapshot(t.backend)}
		sameTower := msg.towerID == "" || msg.towerID == t.towerID
		if sameTower {
			for _, sid := range msg.seenIDs {
				if seen := t.markSessionSeen(sid); seen != nil {
					cmds = append(cmds, seen)
				}
			}
		}
		if msg.clear {
			if sameTower {
				t.input.Reset()
				t.restored = false
				t.draftSaved = ""
				t.resetInputHistoryNav()
				t.completion = nil
			}
			id := msg.towerID
			if id == "" {
				id = t.towerID
			}
			cmds = append(cmds, func() tea.Msg {
				call(t.backend, 5*time.Second, "draft.delete", map[string]any{"controller_id": id}, nil)
				return nil
			})
		}
		return t, tea.Batch(cmds...)
	case promotePreviewMsg:
		if msg.err != nil {
			t.setNotice("마지막 답변 승격 실패: "+msg.err.Error(), true)
			return t, nil
		}
		p := msg.preview
		t.promote, t.overlay = &p, overlayPromote
		return t, nil
	case doneMsg:
		if msg.err != nil {
			t.setNotice(msg.notice+" 실패: "+msg.err.Error(), true)
			return t, nil
		}
		if msg.notice != "" {
			t.setNotice(msg.notice, false)
		}
		cmds := []tea.Cmd{loadSnapshot(t.backend)}
		if msg.clear {
			t.input.Reset()
			t.restored = false
			t.draftSaved = ""
			t.resetInputHistoryNav()
			t.completion = nil
			cmds = append(cmds, request(t.backend, "draft.delete", map[string]any{"controller_id": t.towerID}, msg.notice, false))
		}
		return t, tea.Batch(cmds...)
	case towerDeletedMsg:
		if msg.err != nil {
			t.setNotice("관제탑 삭제 실패: "+msg.err.Error(), true)
			return t, nil
		}
		if store.IsEventTower(msg.towerID) {
			t.eventTowers = store.EventTowers(t.Home)
			t.setNotice("목록 등록만 해제했습니다. 세션과 파일은 유지됩니다.", false)
			return t, nil
		}
		ClearLastTower(t.Home, msg.towerID)
		var remaining []controller.TowerSummary
		for _, tw := range t.snap.Towers {
			if tw.ID != msg.towerID {
				remaining = append(remaining, tw)
			}
		}
		t.snap.Towers = remaining
		if msg.towerID == t.towerID {
			if len(remaining) > 0 {
				cmd := t.switchTower(remaining[0].ID, "")
				t.setNotice("관제탑 '"+msg.name+"'을(를) 삭제했습니다.", false)
				return t, cmd
			}
			t.quitting = true
			return t, tea.Quit
		}
		t.setNotice("관제탑 '"+msg.name+"'을(를) 삭제했습니다.", false)
		return t, loadSnapshot(t.backend)
	case launchedMsg:
		if t.launch != msg.form {
			if msg.err != nil {
				t.setNotice("새 세션을 실행하지 못했습니다: "+msg.err.Error(), true)
			} else {
				t.setNotice(fmt.Sprintf("%s 세션(%s)을 실행했습니다.", msg.alias, providerLabel(msg.provider)), false)
				return t, tea.Batch(loadSnapshot(t.backend), loadHistory(t.backend, t.towerID))
			}
			return t, nil
		}
		f := t.launch
		f.submitting = false
		if msg.err != nil {
			f.err = "실행하지 못했습니다. " + msg.err.Error()
			return t, nil
		}
		notice := fmt.Sprintf("%s 세션(%s)을 실행했습니다.", msg.alias, providerLabel(msg.provider))
		if msg.provider == "antigravity" {
			notice += " 그 대화에서 에이전트에게 wmux receive를 실행해 달라고 해 주세요."
		}
		t.setNotice(notice, false)
		if msg.sessionID != "" {
			t.selected, t.selEpoch = msg.sessionID, msg.epoch
		}
		f.launchedID, f.launchedAlias = msg.sessionID, msg.alias
		if msg.code != "" && msg.provider == "codex" {
			f.pairingCode = msg.code
		} else {
			t.launch = nil
		}
		return t, tea.Batch(loadSnapshot(t.backend), loadHistory(t.backend, t.towerID))
	case continuedMsg:
		verb := "재개"
		if msg.restart {
			verb = "재시작"
		}
		if t.cont != msg.form {
			if msg.err != nil {
				t.setNotice(fmt.Sprintf("%s 세션을 %s하지 못했습니다: %v", msg.alias, verb, msg.err), true)
			} else {
				t.setNotice(fmt.Sprintf("%s 세션의 원래 대화를 %s했습니다 (가입 세대 %d). 이전 세대의 미전달 지시는 보류됩니다.", msg.alias, verb, msg.epoch), false)
				return t, tea.Batch(loadSnapshot(t.backend), loadHistory(t.backend, t.towerID))
			}
			return t, nil
		}
		f := t.cont
		f.submitting = false
		if msg.err != nil {
			f.err = verb + "하지 못했습니다. " + msg.err.Error()
			f.errCode = transportErrorCode(msg.err)
			if f.errCode == "agent_running" || f.errCode == "agent_gone" {
				f.setFocus(1)
			}
			return t, nil
		}
		t.setNotice(fmt.Sprintf("%s 세션의 원래 대화를 %s했습니다 (가입 세대 %d). 이전 세대의 미전달 지시는 보류됩니다.", msg.alias, verb, msg.epoch), false)
		if msg.sessionID != "" {
			t.selected, t.selEpoch = msg.sessionID, msg.epoch
		}
		f.newEpoch = msg.epoch
		if msg.code != "" && msg.provider == "codex" {
			f.pairingCode = msg.code
		} else {
			t.cont = nil
		}
		return t, tea.Batch(loadSnapshot(t.backend), loadHistory(t.backend, t.towerID))
	case sessionRenamedMsg:
		if msg.err != nil {
			if t.rename != nil {
				t.rename.submitting = false
				t.rename.err = "이름을 바꾸지 못했습니다: " + msg.err.Error()
			} else {
				t.setNotice("이름을 바꾸지 못했습니다: "+msg.err.Error(), true)
			}
			return t, nil
		}
		t.rename = nil
		t.setNotice(fmt.Sprintf("세션 이름을 바꿨습니다: %s → %s", msg.oldAlias, msg.newAlias), false)
		return t, tea.Batch(loadSnapshot(t.backend), loadHistory(t.backend, t.towerID))
	case mainModelsMsg:
		if t.mainForm != nil && t.mainForm.mainChooser == msg.chooser {
			msg.chooser.loaded(msg)
		}
		return t, nil
	case mainSetMsg:
		return t, t.mainSet(msg)
	case sessionRoleMsg:
		matchingForm := t.role != nil && t.role.submitting && t.role.sessionID == msg.sessionID
		if msg.err != nil {
			if matchingForm {
				t.role.submitting = false
				t.role.err = "역할을 저장하지 못했습니다: " + msg.err.Error()
			} else {
				t.setNotice("역할을 저장하지 못했습니다: "+msg.err.Error(), true)
			}
			return t, nil
		}
		if matchingForm {
			t.role = nil
		}
		if msg.role == "" {
			t.setNotice(msg.alias+" 세션의 역할을 해제했습니다.", false)
		} else {
			t.setNotice(fmt.Sprintf("%s 세션의 역할을 [%s](으)로 설정했습니다.", msg.alias, msg.role), false)
		}
		return t, tea.Batch(loadSnapshot(t.backend), loadHistory(t.backend, t.towerID))
	case proposalDecidedMsg:
		if msg.err != nil {
			if t.propState != nil && t.propState.proposalID == msg.proposalID {
				t.propState.submitting = false
				if isProposalTerminalError(msg.err) {
					t.overlay = overlayNone
					t.proposal = nil
					t.propState = nil
					t.setNotice(msg.notice+" 실패: "+msg.err.Error(), true)
				} else {
					t.propState.err = msg.err.Error()
				}
			} else {
				t.setNotice(msg.notice+" 실패: "+msg.err.Error(), true)
			}
			return t, loadSnapshot(t.backend)
		}
		if t.proposal != nil && t.proposal.ID == msg.proposalID {
			t.proposal = nil
		}
		if t.propState != nil && t.propState.proposalID == msg.proposalID {
			t.propState = nil
		}
		if t.overlay == overlayProposal {
			t.overlay = overlayNone
		}
		t.setNotice(msg.notice, false)
		return t, loadSnapshot(t.backend)
	case notifyLoadedMsg:
		if t.notify != msg.form {
			return t, nil
		}
		t.notify.loading = false
		if msg.err != nil {
			t.notify.loaded = false
			t.notify.err = "알림 설정을 읽지 못했습니다: " + msg.err.Error()
			return t, nil
		}
		t.notify.loaded = true
		t.notify.err = ""
		t.notify.settings = msg.settings
		return t, nil
	case notifySavedMsg:
		if t.notify != msg.form {
			if msg.err != nil {
				t.setNotice("알림 설정을 저장하지 못했습니다: "+msg.err.Error(), true)
			} else {
				t.setNotice(notifySummaryNotice(msg.settings), false)
			}
			return t, nil
		}
		t.notify.saving = false
		if msg.err != nil {
			t.notify.err = "알림 설정을 저장하지 못했습니다: " + msg.err.Error()
			return t, nil
		}
		t.notify.err = ""
		t.notify.settings = msg.settings
		t.notify.status = msg.label + " (settings.json 저장)"
		t.setNotice(notifySummaryNotice(msg.settings), false)
		return t, nil
	case templatesLoadedMsg:
		if t.tmpl != msg.form {
			return t, nil
		}
		t.tmpl.loading = false
		if msg.err != nil {
			t.tmpl.err = msg.err.Error()
			return t, nil
		}
		t.tmpl.list = msg.list
		t.tmpl.cursor = 0
		return t, nil
	case templatePreparedMsg:
		if msg.towerID != "" && msg.towerID != t.towerID {
			return t, nil
		}
		if msg.err != nil {
			t.setNotice("프리셋 실행 실패: "+msg.err.Error(), true)
			return t, nil
		}
		if len(msg.toLaunch) > 0 {
			t.tmpl = &templateForm{
				confirmName:       msg.tmpl.Name,
				confirmVars:       msg.vars,
				confirmLaunch:     msg.toLaunch,
				confirmSkipped:    msg.skipped,
				confirmHasActions: len(msg.tmpl.Actions) > 0,
			}
			return t, nil
		}
		if len(msg.tmpl.Actions) > 0 {
			return t, t.proposeTemplateCmd(msg.tmpl.Name, msg.vars, nil)
		}
		if len(msg.skipped) > 0 {
			t.setNotice(fmt.Sprintf("프리셋 '%s'의 모든 세션(%s)이 이미 참여 중입니다.", msg.tmpl.Name, strings.Join(msg.skipped, ", ")), false)
		} else {
			t.setNotice(fmt.Sprintf("프리셋 '%s'에 실행할 항목이 없습니다.", msg.tmpl.Name), false)
		}
		return t, nil
	case templateLaunchedMsg:
		if msg.towerID != "" && msg.towerID != t.towerID {
			return t, nil
		}
		if t.tmpl == msg.form {
			t.tmpl = nil
		}
		if msg.err != nil {
			t.setNotice("프리셋 세션 실행 실패: "+msg.err.Error(), true)
			return t, loadSnapshot(t.backend)
		}
		if len(msg.failed) > 0 {
			notice := fmt.Sprintf("프리셋 '%s': %d개 실행, %d개 실패 (%s)", msg.name, msg.launched, len(msg.failed), msg.failed[0])
			if len(msg.pairings) > 0 {
				notice += " · Codex 연결: " + strings.Join(msg.pairings, " · ")
			}
			t.setNotice(notice, true)
			return t, tea.Batch(loadSnapshot(t.backend), loadHistory(t.backend, t.towerID))
		}
		notice := fmt.Sprintf("프리셋 '%s' 세션 %d개를 실행했습니다.", msg.name, msg.launched)
		if len(msg.pairings) > 0 {
			notice += " Codex 연결: " + strings.Join(msg.pairings, " · ")
		}
		t.setNotice(notice, false)
		cmds := []tea.Cmd{loadSnapshot(t.backend), loadHistory(t.backend, t.towerID)}
		if msg.hasActions {
			cmds = append(cmds, t.proposeTemplateCmd(msg.name, msg.vars, msg.pairings))
		}
		return t, tea.Batch(cmds...)
	case templateProposedMsg:
		if msg.towerID != "" && msg.towerID != t.towerID {
			return t, nil
		}
		if msg.err != nil {
			notice := "프리셋 제안 생성 실패: " + msg.err.Error()
			if len(msg.pairings) > 0 {
				notice += " · Codex 연결: " + strings.Join(msg.pairings, " · ")
			}
			t.setNotice(notice, true)
			return t, nil
		}
		p := msg.proposal
		t.proposal = &p
		t.propState = nil
		t.scroll = 0
		t.overlay = overlayProposal
		notice := fmt.Sprintf("프리셋 '%s' 제안을 열었습니다 (확인 후 승인하세요).", msg.name)
		if len(msg.pairings) > 0 {
			notice += " Codex 연결: " + strings.Join(msg.pairings, " · ")
		}
		t.setNotice(notice, false)
		return t, tea.Batch(loadSnapshot(t.backend), loadHistory(t.backend, t.towerID))
	case waitingMsg:
		t.waiting = msg
		return t, nil
	case offerMsg:
		offer := msg.offer
		t.offer, t.overlay = &offer, overlayOffer
		return t, nil
	case tickMsg:
		cmds := []tea.Cmd{tick(), t.saveDraft(), loadWaiting(t.backend, t.towerID), t.pollSuggest(), t.pollUsage()}
		if !t.orderHeldUntil.IsZero() && !nowFunc().Before(t.orderHeldUntil) {
			t.orderHeldUntil = time.Time{}
			cmds = append(cmds, loadSnapshot(t.backend)) // the list catches up with the recent order
		}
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
		t.prefix = false
		if t.invite != nil {
			return t, t.inviteKey(msg)
		}
		if t.launch != nil {
			return t, t.launchKey(msg)
		}
		if t.cont != nil {
			return t, t.continueKey(msg)
		}
		if t.rename != nil {
			return t, t.renameKey(msg)
		}
		if t.role != nil {
			return t, t.roleKey(msg)
		}
		if t.mainForm != nil {
			return t, nil
		}
		if t.proposalEditing() {
			return t, t.proposalEditMsg(msg)
		}
		if t.notify != nil || t.tmpl != nil {
			return t, nil
		}
		if t.overlay == overlayPalette {
			t.paletteQuery += strings.ReplaceAll(msg.Content, "\n", " ")
			t.paletteCursor = 0
			return t, nil
		}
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
		t.completion = nil
		t.resetInputHistoryNav()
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
	s := commandKey(k)
	if s == "ctrl+c" {
		t.quitting = true
		t.draftDirty = time.Now().Add(-time.Hour)
		return tea.Sequence(t.saveDraft(), tea.Quit), true
	}
	if t.invite != nil {
		return t.inviteKey(k), true
	}
	if t.launch != nil {
		return t.launchKey(k), true
	}
	if t.cont != nil {
		return t.continueKey(k), true
	}
	if t.rename != nil {
		return t.renameKey(k), true
	}
	if t.role != nil {
		return t.roleKey(k), true
	}
	if t.mainForm != nil {
		return t.mainFormKey(k), true
	}
	if t.notify != nil {
		return t.notifyKey(k), true
	}
	if t.tmpl != nil {
		return t.templateKey(k), true
	}
	if t.proposalEditing() {
		return t.proposalEditMsg(k), true
	}
	action := legacyTowerKeys[s]
	if t.prefix {
		t.prefix = false
		action = towerPrefixKeys[s]
		if action == "" && k.BaseCode != 0 && (k.Mod == 0 || k.Mod == tea.ModShift) {
			action = towerPrefixKeys[string(k.BaseCode)]
		}
		if action == "" {
			return nil, true
		}
	} else if s == "ctrl+g" || ctrlLetter(k, 'g', 'ㅎ', 'ᄒ') {
		t.prefix = true
		return nil, true
	} else if a := singleStrokeTowerAction(k); a != "" {
		action = a
	}
	if t.overlay == overlaySource || t.overlay == overlayUsage || t.overlay == overlayAutoRelay {
		switch s {
		case "up", "k", "down", "j", "pgup", "pgdown":
			lines, height := t.overlayLines()
			end := max(0, len(lines)-height)
			step := 1
			if s == "pgup" || s == "pgdown" {
				step = max(1, height-1)
			}
			if s == "up" || s == "k" || s == "pgup" {
				step = -step
			}
			t.scroll = max(0, min(end, min(t.scroll, end)+step))
			return nil, true
		}
	}
	switch t.overlay {
	case overlayPalette:
		return t.paletteKey(k), true
	case overlayUsage:
		switch s {
		case "esc", "q":
			t.overlay = overlayNone
		case "r":
			return tea.Batch(t.loadUsage(true), t.lookStatusLines()), true
		case "c", "a":
			return t.askStatusLine(s), true
		}
		return nil, true
	case overlayStatusLine:
		return t.statusLineKey(s), true
	case overlayAutoRelay:
		return t.autoRelayKey(s), true
	case overlayHelp, overlayDiagnostics:
		if s == "esc" || s == "q" || action == "help" || action == "diagnostics" {
			t.overlay = overlayNone
		}
		return nil, true
	case overlaySource, overlayRebind:
		params := map[string]any{"controller_id": t.towerID, "rule": t.rule.Selection()}
		switch s {
		case "esc", "q":
			t.overlay = overlayNone
		case "y":
			if t.overlay == overlaySource && t.ruleReply.TaskState == controller.TaskCompletionPending {
				t.overlay = overlayNone
				return request(t.backend, "instruction.confirm_source", params, "기준 작업 완료를 확인했습니다", false), true
			}
		case "enter":
			if t.overlay == overlayRebind {
				t.overlay = overlayNone
				return request(t.backend, "instruction.rebind", params, "최신 작업으로 기준을 옮겼습니다", false), true
			}
		}
		return nil, true
	case overlayPromote:
		return t.promoteKey(s), true
	case overlayEnded:
		return t.endedKey(s), true
	case overlayExclude:
		sess, ok := t.session(t.selected)
		switch s {
		case "enter", "y", "d":
			t.overlay = overlayNone
			if !ok {
				t.setNotice("대상 세션이 없습니다.", true)
				return nil, true
			}
			if sess.Epoch == 0 {
				return func() tea.Msg {
					err := call(t.backend, 10*time.Second, "session.remove", map[string]any{
						"controller_id": t.towerID, "session_id": sess.SessionID,
					}, nil)
					return doneMsg{notice: sess.Alias + " 세션을 목록에서 완전히 삭제했습니다", err: err}
				}, true
			}
			ref := controller.SessionRef{SessionID: sess.SessionID, Epoch: sess.Epoch}
			return func() tea.Msg {
				err := call(t.backend, 10*time.Second, "session.remove", map[string]any{
					"controller_id": t.towerID, "session_id": sess.SessionID, "session": ref, "exclude_first": true,
				}, nil)
				return doneMsg{notice: sess.Alias + " 세션을 제외하고 목록에서 삭제했습니다", err: err}
			}, true
		case "e":
			if ok && sess.Epoch > 0 {
				t.overlay = overlayNone
				ref := controller.SessionRef{SessionID: sess.SessionID, Epoch: sess.Epoch}
				return func() tea.Msg {
					var out map[string]int
					err := call(t.backend, 10*time.Second, "session.exclude", map[string]any{"controller_id": t.towerID, "session": ref, "reason": "user"}, &out)
					return doneMsg{notice: sess.Alias + " 세션을 관제에서 제외했습니다(보류 지시 " + itoa(out["held_instructions"]) + "개)", err: err}
				}, true
			}
		case "esc", "q", "n":
			t.overlay = overlayNone
			t.setNotice("취소했습니다.", false)
		}
		return nil, true
	case overlayDeleteTower:
		tw := t.deleteTower
		switch s {
		case "enter", "y":
			t.overlay, t.deleteTower = overlayNone, nil
			if tw == nil {
				return nil, true
			}
			id, name := tw.ID, tw.Name
			if store.IsEventTower(id) {
				home := t.Home
				return func() tea.Msg {
					return towerDeletedMsg{towerID: id, name: name, err: store.UnregisterEventTower(home, id)}
				}, true
			}
			return func() tea.Msg {
				err := call(t.backend, 10*time.Second, "tower.delete", map[string]any{"controller_id": id}, nil)
				return towerDeletedMsg{towerID: id, name: name, err: err}
			}, true
		case "esc", "q", "n":
			t.overlay, t.deleteTower = overlayNone, nil
			t.setNotice("관제탑 삭제를 취소했습니다.", false)
		}
		return nil, true
	case overlayList:
		rows := t.listRows()
		i := rowIndex(rows, t.listCursor)
		if action == "list" {
			t.overlay = overlayNone
			return nil, true
		}
		switch s {
		case "esc", "q":
			t.overlay = overlayNone
		case "up", "k":
			if len(rows) > 0 {
				t.listCursor = rows[max(0, i-1)].id
			}
		case "down", "j":
			if len(rows) > 0 {
				t.listCursor = rows[min(len(rows)-1, i+1)].id
			}
		case "n":
			t.overlay = overlayNone
			home := t.Home
			return func() tea.Msg {
				socket, pane := CurrentPane()
				if socket == "" || home == "" {
					return doneMsg{notice: "tmux에서 새 관제탑을 만들 수 있습니다"}
				}
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				return doneMsg{notice: "새 관제탑", err: GoTo(ctx, socket, pane, home, "new-event-form")}
			}, true
		case "r":
			t.eventTowers = store.EventTowers(t.Home)
			return tea.Batch(loadSnapshot(t.backend), t.refreshListAgents()), true
		case "u":
			for _, r := range rows {
				if r.agent != nil {
					t.listCursor = r.id
					break
				}
			}
		case "g", "enter":
			if len(rows) > 0 {
				r := rows[i]
				if store.IsEventTower(r.towerID) {
					t.overlay = overlayNone
					return t.jumpToTarget(r.id, "이벤트 협업"), true
				}
				if r.agent != nil {
					t.overlay = overlayNone
					return t.jumpToTarget(r.id, providerLabel(r.agent.Provider)), true
				}
				if s == "g" {
					if r.session != nil {
						t.overlay = overlayNone
						if r.towerID != "" && r.towerID != t.towerID && isUnreadReply(*r.session) {
							return tea.Batch(t.markSessionSeenRPC(r.towerID, r.session.SessionID, r.session.LastReplyID), t.jumpToMember(*r.session)), true
						}
						return t.jumpToMember(*r.session), true
					}
					break
				}
				t.overlay = overlayNone
				return t.switchTower(r.towerID, r.sessionID), true
			}
			if s == "enter" {
				t.overlay = overlayNone
			}
		case "d", "x", "backspace", "delete":
			if len(rows) > 0 {
				r := rows[i]
				if r.agent != nil {
					return nil, true
				}
				if store.IsEventTower(r.towerID) {
					for _, ev := range t.eventTowers {
						if ev.ID == r.towerID {
							t.deleteTower = &controller.TowerSummary{Controller: controller.Controller{ID: ev.ID, Name: ev.Name}}
							t.overlay = overlayDeleteTower
							break
						}
					}
					return nil, true
				}
				if r.session == nil {
					return t.openDeleteTower(r.towerID), true
				}
				if r.towerID == t.towerID {
					t.selected, t.selEpoch = r.session.SessionID, r.session.Epoch
					return t.openExclude(), true
				}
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
		return t.proposalKey(k, s, action), true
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
	if t.focus == focusInput && s != "tab" && s != "shift+tab" {
		t.completion = nil
	}
	if t.focus == focusInput && isNewlineKey(k) {
		before := t.input.Value()
		var cmd tea.Cmd
		t.input, cmd = t.input.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if t.input.Value() != before {
			t.restored = false
			t.draftDirty = time.Now()
			t.resetInputHistoryNav()
		}
		return cmd, true
	}
	if action == "" && isSubmitKey(k) {
		if k.Mod != 0 || k.Code != tea.KeyEnter || t.focus == focusInput {
			action = "send"
		}
	}
	if action != "" {
		return t.execAction(action), true
	}
	if t.focus == focusInput && t.editing == nil && t.relay == nil {
		switch s {
		case "tab", "shift+tab":
			if t.tryComplete(s == "shift+tab") {
				return nil, true
			}
		case "ctrl+p":
			if t.browseInputHistory(-1) {
				return nil, true
			}
		case "up":
			if t.input.Line() == 0 && t.browseInputHistory(-1) {
				return nil, true
			}
		case "down":
			if t.histIdx >= 0 && t.input.Line() >= t.inputLineCount()-1 && t.browseInputHistory(1) {
				return nil, true
			}
		}
	}
	switch s {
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
		if t.focus == focusDetail && t.detail == detailReplies {
			return t.markSessionSeen(t.selected), true
		}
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
			t.resetInputHistoryNav()
			t.completion = nil
			t.setNotice("수정을 취소했습니다.", false)
			return nil, true
		}
		if t.focus != focusInput {
			t.focus = focusInput
			if t.narrow() {
				t.tab = 0
			}
			return t.input.Focus(), true
		}
		t.focus = focusSessions
		if t.narrow() {
			t.tab = 1
		}
		t.input.Blur()
		return nil, true
	}
	switch t.focus {
	case focusSessions:
		return t.sessionKey(s), true
	case focusDetail:
		return t.detailKey(s), true
	}
	return nil, false
}

func (t *Tower) execAction(action string) tea.Cmd {
	switch action {
	case "palette":
		return t.openPalette()
	case "help":
		t.overlay = overlayHelp
		return nil
	case "diagnostics":
		t.overlay, t.diag, t.diagErr = overlayDiagnostics, nil, ""
		return loadDiagnostics(t.backend)
	case "usage":
		t.overlay, t.scroll = overlayUsage, 0
		t.statusLineNote, t.statusLineErr = "", false
		return tea.Batch(t.loadUsage(true), t.lookStatusLines())
	case "notify":
		return t.openNotify()
	case "invite":
		return t.openInvite()
	case "launch":
		return t.openLaunch("")
	case "resume":
		return t.openContinue(t.selected, false)
	case "restart":
		return t.openContinue(t.selected, true)
	case "rename":
		return t.openRename(t.selected)
	case "role":
		return t.openRole(t.selected)
	case "sort":
		return t.setSessionSort(nextSessionSort(t.tower.SessionSort))
	case "refresh_sessions":
		return t.refreshSessions()
	case "goto":
		return t.jumpToSession(t.selected)
	case "attention":
		return t.jumpAttention()
	case "export":
		return t.exportMarkdown("", "")
	case "templates":
		return t.openTemplates()
	case "exclude", "remove_session":
		return t.openExclude()
	case "delete_tower":
		return t.openDeleteTower(t.towerID)
	case "pause":
		return t.togglePause()
	case "sharing":
		return t.toggleSharing()
	case "main":
		return t.openMain()
	case "main_read_replies":
		return t.setMainReadReplies(!t.tower.MainReadReplies)
	case "auto_complete":
		return t.setAutoComplete(!t.tower.AutoComplete, 0)
	case "auto_relay":
		return t.openAutoRelay()
	case "proposal":
		if t.proposal != nil {
			t.scroll = 0
			t.overlay = overlayProposal
		} else {
			t.setNotice("확인을 기다리는 메인 제안이 없습니다.", false)
		}
		return nil
	case "list":
		return t.openList()
	case "details":
		t.showDetail()
		t.detail = (t.detail + 1) % 3
		return t.refreshDetail(true)
	case "toggle_detail":
		return t.toggleDetail()
	case "timing":
		t.timing = map[controller.ConditionKind]controller.ConditionKind{controller.Immediate: "after_response",
			"after_response": "after_task_completion", "after_task_completion": controller.Immediate}[t.timing]
		t.setNotice("전달 시점 "+conditionLabel(t.timing), false)
		return nil
	case "send":
		return t.submit()
	case "older":
		t.scrollHistory(-1)
		return nil
	case "newer":
		t.scrollHistory(1)
		return nil
	}
	return nil
}

// showDetail unfolds the detail column.
func (t *Tower) showDetail() { t.detailHidden = false }

// detailShown reports whether the wide layout draws the detail column.
func (t *Tower) detailShown() bool { return !t.detailHidden || t.focus == focusDetail }

// toggleDetail folds or unfolds the detail column (Ctrl+D). Below 120 columns only one main column fits,
// so it switches between the activity log and the detail instead.
func (t *Tower) toggleDetail() tea.Cmd {
	if t.width < 120 {
		if t.focus == focusDetail {
			t.focus = focusInput
			if t.narrow() {
				t.tab = 0
			}
			return t.input.Focus()
		}
		t.focus = focusDetail
		if t.narrow() {
			t.tab = 2
		}
		t.input.Blur()
		return t.refreshDetail(true)
	}
	if t.detailShown() {
		t.detailHidden = true
		if t.focus == focusDetail {
			t.focus = focusInput
			return t.input.Focus()
		}
		return nil
	}
	t.detailHidden = false
	return t.refreshDetail(true)
}

func (t *Tower) openExclude() tea.Cmd {
	if _, ok := t.session(t.selected); !ok {
		t.setNotice("대상 세션을 먼저 고르세요.", true)
		return nil
	}
	t.overlay = overlayExclude
	return nil
}

func (t *Tower) openDeleteTower(towerID string) tea.Cmd {
	if towerID == "" {
		towerID = t.towerID
	}
	for _, tw := range t.snap.Towers {
		if tw.ID == towerID {
			copy := tw
			t.deleteTower = &copy
			t.overlay = overlayDeleteTower
			return nil
		}
	}
	t.setNotice("삭제할 관제탑을 찾지 못했습니다.", true)
	return nil
}

func (t *Tower) openList() tea.Cmd {
	t.eventTowers = store.EventTowers(t.Home)
	t.overlay, t.listCursor = overlayList, "tower:"+t.towerID
	t.listAgents = nil
	if t.selected != "" {
		t.listCursor = "session:" + t.selected
	}
	return nil
}

func (t *Tower) refreshListAgents() tea.Cmd {
	socket, _ := CurrentPane()
	if socket == "" {
		socket = t.tower.TmuxServer
	}
	if socket == "" {
		return nil
	}
	request := &agentList{}
	if t.listAgents != nil {
		request.items = t.listAgents.items
	}
	t.listAgents = request
	return loadAgents(t.backend, socket, request)
}

func (t *Tower) togglePause() tea.Cmd {
	if t.tower.AutomationPaused {
		return request(t.backend, "automation.resume", map[string]any{"controller_id": t.towerID, "reason": "user"},
			"자동 전달을 재개했습니다. 기다리던 항목은 대기열 순서대로 이어 갑니다", false)
	}
	return request(t.backend, "automation.pause", map[string]any{"controller_id": t.towerID, "reason": "user"},
		"자동 전달을 일시정지했습니다. 이미 넘긴 작업은 그대로이고, 지금 보내는 직접 지시는 나갑니다", false)
}

func (t *Tower) toggleSharing() tea.Cmd {
	enable := !t.tower.SharingEnabled
	backend, towerID := t.backend, t.towerID
	return func() tea.Msg {
		var out map[string]int
		err := call(backend, 10*time.Second, "sharing.set", map[string]any{"controller_id": towerID, "enabled": enable}, &out)
		notice := "공유를 켰습니다. 에이전트가 wmux peers·tell·handoff·report·inbox를 쓸 수 있습니다"
		if !enable {
			notice = "공유를 껐습니다. 넘기지 않은 자율 메시지 " + itoa(out["cancelled_autonomous"]) + "개를 취소했습니다"
		}
		return doneMsg{notice: notice, err: err}
	}
}

func (t *Tower) setMainReadReplies(enable bool) tea.Cmd {
	backend, towerID := t.backend, t.towerID
	return func() tea.Msg {
		err := call(backend, 10*time.Second, "main.read_replies", map[string]any{
			"controller_id": towerID,
			"enabled":       enable,
		}, nil)
		if err != nil {
			return doneMsg{notice: "메인 답변 읽기 설정", err: err}
		}
		notice := "메인 에이전트 답변 읽기를 켰습니다 (세션별 최신 답변 최대 2KB 전달)"
		if !enable {
			notice = "메인 에이전트 답변 읽기를 껐습니다 (답변 원문 비노출)"
		}
		return doneMsg{notice: notice}
	}
}

func (t *Tower) setAutoComplete(enable bool, afterSec int) tea.Cmd {
	backend, towerID := t.backend, t.towerID
	return func() tea.Msg {
		var out struct {
			Enabled  bool `json:"enabled"`
			AfterSec int  `json:"after_sec"`
		}
		err := call(backend, 10*time.Second, "automation.auto_complete", map[string]any{
			"controller_id": towerID,
			"enabled":       enable,
			"after_sec":     afterSec,
		}, &out)
		if err != nil {
			return doneMsg{notice: "자동 완료 설정", err: err}
		}
		notice := fmt.Sprintf("자동 완료를 켰습니다 (응답 후 유휴 %d초 지속 시 추정 완료 · 기존 대기 작업 미소급)", out.AfterSec)
		if !enable {
			notice = "자동 완료를 껐습니다 (수동 완료 확인 y만 사용)"
		}
		return doneMsg{notice: notice}
	}
}

func (t *Tower) setSessionSort(mode controller.SessionSort) tea.Cmd {
	backend, towerID := t.backend, t.towerID
	return func() tea.Msg {
		err := call(backend, 10*time.Second, "tower.sort", map[string]any{
			"controller_id": towerID,
			"session_sort":  mode,
		}, nil)
		if err != nil {
			return doneMsg{notice: "세션 정렬 변경", err: err}
		}
		return doneMsg{notice: "세션 목록 정렬을 '" + sessionSortLabel(mode) + "'(으)로 바꿨습니다."}
	}
}

func (t *Tower) moveSession(sessionID, alias string, targetIndex int) tea.Cmd {
	backend, towerID := t.backend, t.towerID
	return func() tea.Msg {
		var out struct {
			Alias string `json:"alias"`
			Index int    `json:"index"`
		}
		err := call(backend, 10*time.Second, "session.move", map[string]any{
			"controller_id": towerID,
			"session_id":    sessionID,
			"index":         targetIndex,
		}, &out)
		if err != nil {
			return doneMsg{notice: "세션 순서 변경", err: err}
		}
		if out.Alias != "" {
			alias = out.Alias
		}
		return doneMsg{notice: fmt.Sprintf("%s 세션을 #%d 위치로 옮겼습니다 (수동 순서).", alias, out.Index+1)}
	}
}

func (t *Tower) jumpAttention() tea.Cmd {
	match, ok := controller.PickAttentionSession([]controller.TowerSummary{t.tower}, t.towerID)
	if !ok {
		t.setNotice("주의가 필요하거나 확인하지 않은 새 응답 세션이 없습니다.", false)
		return nil
	}
	if match.Kind == "missed_handoff" || match.Kind == "attention" {
		t.detail = detailQueue
	} else {
		t.detail = detailReplies
	}
	t.showDetail()
	if t.width < 120 {
		t.focus = focusDetail
		if t.narrow() {
			t.tab = 2
		}
		t.input.Blur()
	}
	target := match.Session
	t.setNotice(fmt.Sprintf("주의 세션 %s로 이동했습니다 (%s) · Ctrl+O / g로 원래 pane 이동", target.Alias, match.Reason), false)
	var cmds []tea.Cmd
	if target.SessionID != t.selected {
		t.selected, t.selEpoch = target.SessionID, target.Epoch
		t.replies, t.repliesFor, t.replyCursor, t.preview, t.previewFor, t.queueCursor = nil, "", 0, nil, "", 0
		if cmd := t.refreshDetail(false); cmd != nil {
			cmds = append(cmds, cmd)
		}
	} else if cmd := t.refreshDetail(true); cmd != nil {
		cmds = append(cmds, cmd)
	}
	if match.Kind == "unread" {
		if seen := t.markSessionSeen(target.SessionID); seen != nil {
			cmds = append(cmds, seen)
		}
	}
	return tea.Batch(cmds...)
}

func (t *Tower) sessionKey(s string) tea.Cmd {
	switch s {
	case "A":
		return t.jumpAttention()
	case "i":
		return t.openInvite()
	case "l":
		return t.openLaunch("")
	case "s":
		return t.setSessionSort(nextSessionSort(t.tower.SessionSort))
	case "p":
		return t.togglePause()
	case "a":
		return t.toggleSharing()
	case "w":
		return t.openList()
	case "t":
		return t.execAction("timing")
	case "v":
		return t.execAction("diagnostics")
	case "m":
		return t.execAction("proposal")
	case "?":
		t.overlay = overlayHelp
		return nil
	case "d":
		t.showDetail()
		t.detail = (t.detail + 1) % 3
		return t.refreshDetail(true)
	case " ", "space":
		t.focus = focusInput
		if t.narrow() {
			t.tab = 0
		}
		return t.input.Focus()
	}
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
	case "home":
		index = 0
	case "end", "G":
		index = len(list) - 1
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		if i := indexOfNumber(list, int(s[0]-'0')); i >= 0 {
			index = i
		}
	case "n":
		// Jump to the next session with an unread reply (wrapping around, including the current one if it is unread).
		foundIdx := -1
		for step := 1; step <= len(list); step++ {
			cand := (index + step) % len(list)
			if isUnreadReply(list[cand]) {
				foundIdx = cand
				break
			}
		}
		if foundIdx < 0 {
			t.setNotice("확인하지 않은 새 응답이 없습니다.", false)
			return nil
		}
		t.detail = detailReplies
		t.showDetail() // the jump is to read the new reply
		target := list[foundIdx]
		t.holdOrder()
		if target.SessionID != t.selected {
			t.selected, t.selEpoch = target.SessionID, target.Epoch
			t.replies, t.repliesFor, t.replyCursor, t.preview, t.previewFor, t.queueCursor = nil, "", 0, nil, "", 0
			return tea.Batch(t.refreshDetail(false), t.markSessionSeen(target.SessionID))
		}
		return tea.Batch(t.refreshDetail(true), t.markSessionSeen(target.SessionID))
	case "c":
		if cur := list[index]; cur.PairingPending && cur.PairingCode != "" {
			return copyPairingCmd(cur.Alias, "!wmux join --code "+cur.PairingCode)
		}
		return nil
	case "g":
		return t.jumpToSession(list[index].SessionID)
	case "r":
		return t.openRename(list[index].SessionID)
	case "e":
		return t.openRole(list[index].SessionID)
	case "K":
		if index > 0 {
			return t.moveSession(list[index].SessionID, list[index].Alias, index-1)
		}
		return nil
	case "J":
		if index+1 < len(list) {
			return t.moveSession(list[index].SessionID, list[index].Alias, index+1)
		}
		return nil
	case "u":
		return t.openContinue(list[index].SessionID, false)
	case "U":
		return t.openContinue(list[index].SessionID, true)
	case "R":
		return t.refreshSessions()
	case "x", "backspace", "delete":
		return t.openExclude()
	case "enter":
		if t.relay != nil && t.relay.choosing {
			t.relay.choosing, t.relay.target = false, list[index].SessionID
			t.focus = focusInput
			t.setNotice("중계 대상 "+list[index].Alias+" · 메모를 쓰고 Enter로 확인하세요. Esc 취소", false)
			return t.input.Focus()
		}
		return t.jumpToSession(list[index].SessionID)
	default:
		return nil
	}
	t.holdOrder()
	if list[index].SessionID != t.selected {
		t.selected, t.selEpoch = list[index].SessionID, list[index].Epoch
		t.replies, t.repliesFor, t.replyCursor, t.preview, t.previewFor, t.queueCursor = nil, "", 0, nil, "", 0
		// Moving the selection marks the reply seen only where the reply is on screen: a folded detail shows nothing.
		if t.width < 120 || t.detailShown() {
			if seen := t.markSessionSeen(list[index].SessionID); seen != nil {
				return tea.Batch(t.refreshDetail(false), seen)
			}
		}
		return t.refreshDetail(false)
	}
	return nil
}

func (t *Tower) detailKey(s string) tea.Cmd {
	switch s {
	case "1":
		t.detail = detailReplies
		if seen := t.markSessionSeen(t.selected); seen != nil {
			return tea.Batch(t.refreshDetail(true), seen)
		}
		return t.refreshDetail(true)
	case "2":
		t.detail = detailQueue
		return t.refreshDetail(true)
	case "3":
		t.detail = detailPreview
		return t.refreshDetail(true)
	case "[":
		t.detail = (t.detail + 2) % 3
		return t.refreshDetail(true)
	case "]", "d":
		t.detail = (t.detail + 1) % 3
		return t.refreshDetail(true)
	case "g":
		return t.jumpToSession(t.selected)
	case "i":
		return t.openInvite()
	case "?":
		t.overlay = overlayHelp
		return nil
	}
	switch t.detail {
	case detailReplies:
		switch s {
		case "up", "k":
			t.replyCursor = max(0, t.replyCursor-1)
		case "down", "j":
			t.replyCursor = min(max(0, len(t.replies)-1), t.replyCursor+1)
		case "c":
			if s, joinCmd, ok := t.selectedPairingCmd(); ok {
				return copyPairingCmd(s.Alias, joinCmd)
			}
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
		case "o", "b":
			if in.Source == nil || in.Condition != controller.AfterTaskCompletion || in.State != "waiting_condition" || !in.Source.Active {
				t.setNotice("활성 세션의 완료 후 대기 지시를 선택하세요", true)
				return load
			}
			t.rule = in
			t.scroll = 0
			if s == "b" {
				if in.Source.Latest == in.SourceTaskRunID || in.Source.LatestState == controller.TaskCancelled || in.Source.LatestState == controller.TaskFailed {
					t.setNotice("옮길 수 있는 새 작업이 없습니다", true)
					return load
				}
				t.overlay = overlayRebind
				return nil
			}
			t.overlay = overlaySource
			t.ruleReply = controller.ReplyRecord{}
			return loadSource(t.backend, t.towerID, in.Selection())
		case "h":
			if !in.AwaitingHandoff() {
				t.setNotice("인계 또는 보고 대기 중인 지시를 선택하세요", true)
				return load
			}
			return request(t.backend, "instruction.remind", ref, "담당자에게 인계·보고 확인 요청을 등록했습니다", false)
		case "p":
			if !in.AwaitingHandoff() {
				t.setNotice("인계 또는 보고 대기 중인 지시를 선택하세요", true)
				return load
			}
			return t.loadPromote(in.ID)
		case "e":
			if in.AttachmentCount > 0 {
				t.setNotice("첨부 지시는 취소 후 다시 등록해 주세요", true)
				return load
			}
			if in.Handoff != nil {
				t.setNotice("인계 지시는 취소 후 다시 등록해 주세요", true)
				return load
			}
			if in.State != "registered" && in.State != "waiting_condition" && in.State != "waiting_target" {
				t.setNotice("이미 전송했거나 끝난 지시는 고칠 수 없습니다("+instructionStateLabel(in.State)+").", true)
				return load
			}
			edit := in
			t.editing = &edit
			t.input.SetValue(in.Body)
			t.resetInputHistoryNav()
			t.completion = nil
			t.focus = focusInput
			t.setNotice("지시 "+in.ID+"를 고칩니다. Enter 저장 · Esc 취소", false)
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
			if in.State == "delivery_unknown" && in.WaitReason == providers.HeldReason {
				// The CLI still holds it for its next turn; "not received" would let a retry send it twice.
				t.setNotice("작업 중인 에이전트가 보관 중입니다. 지금 작업이 끝나면 처리되니 기다려 주세요(시작되지 않으면 다시 알려 드립니다).", true)
				return load
			}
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

// target resolves a single target for backward-compatible callers and tests.
func (t *Tower) target(text string) (controller.SessionSummary, string, string) {
	list, body, problem := t.resolveTargets(text)
	if problem != "" || len(list) == 0 {
		return controller.SessionSummary{}, "", problem
	}
	return list[0], body, ""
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
	if strings.HasPrefix(text, "/") {
		if cmd, handled := t.trySlashCommand(text); handled {
			return cmd
		}
	}
	if !strings.HasPrefix(text, "!") && t.hasMain() {
		// Plain text is for the main agent; it answers with a proposal the user confirms (DESIGN 10.2).
		t.recordInputHistory(text)
		t.resetInputHistoryNav()
		t.completion = nil
		t.mainBusy = true
		t.setNotice("메인에게 보냈습니다. 답을 기다리는 중…", false)
		return request(t.backend, "main.ask", map[string]any{"controller_id": t.towerID, "text": text}, "메인에게 보냈습니다. 답을 기다리는 중…", true)
	}
	targets, body, problem := t.resolveTargets(text)
	if problem != "" {
		t.setNotice(problem, true)
		return nil
	}
	if body == "" {
		t.setNotice("보낼 내용이 비어 있습니다.", true)
		return nil
	}
	t.recordInputHistory(text)
	t.resetInputHistoryNav()
	t.completion = nil
	if len(targets) > 1 {
		source, hasSource := t.session(t.selected)
		return sendBatch(t.backend, t.towerID, targets, body, t.timing, source, hasSource)
	}
	s := targets[0]
	ref := controller.SessionRef{SessionID: s.SessionID, Epoch: s.Epoch}
	offer := offerState{alias: s.Alias, sessionID: s.SessionID, provider: s.Provider, text: body}
	if t.timing == controller.Immediate {
		notice := s.Alias + "에 보낼 지시를 등록했습니다(지금)"
		if s.PairingPending {
			notice += " · " + controller.PairingWaitReason
		}
		sendCmd := sendOrOffer(t.backend, "instruction.direct", map[string]any{"controller_id": t.towerID, "target": ref, "body": body},
			notice, true, offer)
		if seen := t.markSessionSeen(s.SessionID); seen != nil {
			return tea.Batch(seen, sendCmd)
		}
		return sendCmd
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
	offer := offerState{alias: target.Alias, sessionID: target.SessionID, provider: target.Provider, text: controller.PayloadWithSource(r.note, r.reply.Content, r.from)}
	return sendOrOffer(t.backend, "instruction.relay", map[string]any{"controller_id": t.towerID, "body": r.note, "material_reply_id": r.reply.ReplyID,
		"target": controller.SessionRef{SessionID: target.SessionID, Epoch: target.Epoch}}, target.Alias+"에 보낼 중계를 등록했습니다", true, offer)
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
