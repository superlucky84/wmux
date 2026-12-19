package tui

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/superlucky84/wmux/internal/controller"
)

func addThirdAndExcludedSessions(m *Tower, f *fakeBackend) {
	f.snap.Towers[0].Sessions = append(f.snap.Towers[0].Sessions,
		controller.SessionSummary{SessionID: "sc", Alias: "C", Provider: "codex", Epoch: 1, Activity: controller.ActivityIdle},
		controller.SessionSummary{SessionID: "sx", Alias: "X", Provider: "claude", Epoch: 0, Activity: controller.ActivityUnknown},
	)
	m.applySnapshot(f.snap)
}

func TestMultiTargetDirectAndBroadcastInstructions(t *testing.T) {
	m, f := newTestTower(t, 130, 34)
	addThirdAndExcludedSessions(m, f)

	// 1. Live preview on Header Line 2 for !1,2,3 (and trailing comma !1,).
	typeText(m, "!1,")
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "대상 !1, → A + … (추가 대상 입력)") {
		t.Fatalf("missing trailing-comma preview:\n%s", screen)
	}
	typeText(m, "2,3 ")
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "대상 !1,2,3 → 3개 (A, B, C)") {
		t.Fatalf("missing multi-target preview:\n%s", screen)
	}
	typeText(m, "테스트를 실행해 줘")
	key(m, tea.KeyEnter)

	calls := f.called("instruction.direct")
	if len(calls) != 3 {
		t.Fatalf("expected 3 instruction.direct calls, got %d (%+v)", len(calls), calls)
	}
	var gotTargets []string
	for _, c := range calls {
		tgt, _ := c.params["target"].(map[string]any)
		gotTargets = append(gotTargets, tgt["session_id"].(string))
		if c.params["body"] != "테스트를 실행해 줘" {
			t.Fatalf("unexpected body: %+v", c.params)
		}
	}
	if strings.Join(gotTargets, ",") != "sa,sb,sc" {
		t.Fatalf("unexpected target order: %v", gotTargets)
	}
	if m.input.Value() != "" || m.noticeErr || !strings.Contains(m.notice, "3개 세션(A, B, C)") {
		t.Fatalf("unexpected post-batch state: input=%q err=%v notice=%q", m.input.Value(), m.noticeErr, m.notice)
	}

	// 2. Deduplication: !1,A,B sends once to A and once to B (2 calls, not 3).
	typeText(m, "!1,A,B 중복 제거 확인")
	key(m, tea.KeyEnter)
	if len(f.called("instruction.direct")) != 5 {
		t.Fatalf("expected +2 deduplicated calls (total 5), got %d", len(f.called("instruction.direct")))
	}

	// 3. Broadcast !* shows active count & names (excluding X with Epoch=0) and sends only to active sessions.
	typeText(m, "!* ")
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "대상 !* → 전체 활성 3개 (A, B, C)") || strings.Contains(screen, ", X)") {
		t.Fatalf("broadcast preview mismatch:\n%s", screen)
	}
	typeText(m, "전체 요약해 줘")
	key(m, tea.KeyEnter)
	if len(f.called("instruction.direct")) != 8 {
		t.Fatalf("expected +3 broadcast calls (total 8), got %d", len(f.called("instruction.direct")))
	}

	// 4. Validation rejects excluded or unknown targets before sending ANY instruction.
	typeText(m, "!A,X 제외된 대상 포함")
	key(m, tea.KeyEnter)
	if len(f.called("instruction.direct")) != 8 || !m.noticeErr || !strings.Contains(m.notice, "제외됨") || m.input.Value() == "" {
		t.Fatalf("excluded target in multi-list should refuse whole send: calls=%d err=%v notice=%q input=%q",
			len(f.called("instruction.direct")), m.noticeErr, m.notice, m.input.Value())
	}
	m.input.Reset()

	typeText(m, "!A,99 없는 대상")
	key(m, tea.KeyEnter)
	if len(f.called("instruction.direct")) != 8 || !m.noticeErr || !strings.Contains(m.notice, "99") {
		t.Fatalf("missing target in multi-list should refuse whole send: calls=%d notice=%q",
			len(f.called("instruction.direct")), m.notice)
	}
	m.input.Reset()

	// 5. Multi-target with main agent configured bypasses main.ask and sends directly.
	f.snap.Towers[0].MainProvider = "claude"
	f.snap.Towers[0].MainModel = "sonnet"
	m.applySnapshot(f.snap)
	typeText(m, "!A,B 메인 우회 직접 지시")
	key(m, tea.KeyEnter)
	if len(f.called("main.ask")) != 0 || len(f.called("instruction.direct")) != 10 {
		t.Fatalf("expected direct bypass of main agent: main.ask=%d direct=%d",
			len(f.called("main.ask")), len(f.called("instruction.direct")))
	}

	// 6. Trailing comma followed by space + text warns in preview; !* with 0 active sessions refuses cleanly.
	typeText(m, "!A, B 공백 오류")
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "쉼표 뒤 공백 없이 입력") {
		t.Fatalf("missing space-after-comma warning in preview:\n%s", screen)
	}
	m.input.Reset()

	// 7. Non-immediate multi-target sends instruction.rule and marks unread sessions seen.
	f.snap.Towers[0].Sessions[0].Activity = controller.ActivityIdle
	f.snap.Towers[0].Sessions[0].UnreadReply = true
	f.snap.Towers[0].Sessions[0].LastReplyID = "r-a"
	f.snap.Towers[0].Sessions[1].Activity = controller.ActivityIdle
	f.snap.Towers[0].Sessions[1].UnreadReply = true
	f.snap.Towers[0].Sessions[1].LastReplyID = "r-b"
	m.applySnapshot(f.snap)
	m.timing = controller.AfterResponse
	typeText(m, "!A,B 응답 후 다중 지시")
	key(m, tea.KeyEnter)
	if len(f.called("instruction.rule")) != 2 {
		t.Fatalf("expected 2 instruction.rule calls, got %d", len(f.called("instruction.rule")))
	}
	if len(f.called("session.seen")) < 2 {
		t.Fatalf("expected batch completion to mark unread targets seen, got %d", len(f.called("session.seen")))
	}

	// 8. !* when 0 active sessions exist refuses cleanly.
	for i := range f.snap.Towers[0].Sessions {
		f.snap.Towers[0].Sessions[i].Epoch = 0
	}
	m.applySnapshot(f.snap)
	typeText(m, "!* 활성 없음")
	key(m, tea.KeyEnter)
	if !m.noticeErr || !strings.Contains(m.notice, "활성 세션이 없습니다") {
		t.Fatalf("expected no-active broadcast error, got err=%v notice=%q", m.noticeErr, m.notice)
	}
}

type partialFailBackend struct {
	*fakeBackend
	failSession string
}

func (p *partialFailBackend) Call(ctx context.Context, method string, params, out any) error {
	if method == "instruction.direct" {
		raw, _ := json.Marshal(params)
		var m map[string]any
		json.Unmarshal(raw, &m)
		if tgt, ok := m["target"].(map[string]any); ok && tgt["session_id"] == p.failSession {
			return errors.New("delivery_unavailable")
		}
	}
	return p.fakeBackend.Call(ctx, method, params, out)
}

func TestMultiTargetPartialAndTotalFailureHandling(t *testing.T) {
	base := &fakeBackend{snap: towerSnapshot(1), replies: map[string][]controller.ReplyRecord{}, fail: map[string]error{}}
	pb := &partialFailBackend{fakeBackend: base, failSession: "sb"}
	m := NewTower(pb, "c1", 120, 30)
	run(m, loadSnapshot(pb)())

	// Partial failure (A succeeds, B fails): marks noticeErr=true, clears input so A isn't re-sent.
	typeText(m, "!A,B 부분 실패 테스트")
	key(m, tea.KeyEnter)
	if !m.noticeErr || !strings.Contains(m.notice, "1/2개 세션(A)") || !strings.Contains(m.notice, "실패 1개(B:") || m.input.Value() != "" {
		t.Fatalf("partial failure state: err=%v notice=%q input=%q", m.noticeErr, m.notice, m.input.Value())
	}

	// Total failure (both fail): keeps input intact so user can retry.
	base.fail["instruction.direct"] = errors.New("daemon busy")
	typeText(m, "!A,B 전체 실패 테스트")
	key(m, tea.KeyEnter)
	if !m.noticeErr || !strings.Contains(m.notice, "다중 지시 등록 실패 (2개)") || m.input.Value() != "!A,B 전체 실패 테스트" {
		t.Fatalf("total failure should keep input: err=%v notice=%q input=%q", m.noticeErr, m.notice, m.input.Value())
	}

	// Mid-flight tower switch guard: batchDoneMsg from c1 must NOT wipe c2's input box.
	run(m, m.switchTower("c2", ""))
	typeText(m, "c2에서 작성 중인 초안")
	run(m, batchDoneMsg{towerID: "c1", notice: "c1 완료", clear: true, seenIDs: []string{"sa"}})
	if m.input.Value() != "c2에서 작성 중인 초안" {
		t.Fatalf("cross-tower batchDoneMsg wiped c2 input: %q", m.input.Value())
	}
}

func TestInputHistoryNavigationAndPerTowerIsolation(t *testing.T) {
	m, _ := newTestTower(t, 120, 30)

	// Send 2 instructions (second is multiline) and a duplicate of the second.
	typeText(m, "!A 첫 번째 지시")
	key(m, tea.KeyEnter)
	run(m, tea.PasteMsg{Content: "!B 둘째 줄1\n둘째 줄2"})
	key(m, tea.KeyEnter)
	// Consecutive duplicate should not create duplicate history entry.
	run(m, tea.PasteMsg{Content: "!B 둘째 줄1\n둘째 줄2"})
	key(m, tea.KeyEnter)

	// Slash command should NOT pollute instruction history.
	typeText(m, "/timing")
	key(m, tea.KeyEnter)

	// Type an unsent draft, then browse older with Up -> multiline entry -> Up again -> first entry.
	typeText(m, "작성 중 초안")
	key(m, tea.KeyUp)
	if m.input.Value() != "!B 둘째 줄1\n둘째 줄2" {
		t.Fatalf("first Up = %q", m.input.Value())
	}
	// Cursor is on line 0, so a second Up immediately steps to the older entry.
	key(m, tea.KeyUp)
	if m.input.Value() != "!A 첫 번째 지시" {
		t.Fatalf("second Up = %q", m.input.Value())
	}
	// Down steps forward to multiline entry (cursor at last line), Down again restores stashed draft.
	key(m, tea.KeyDown)
	if m.input.Value() != "!B 둘째 줄1\n둘째 줄2" {
		t.Fatalf("first Down = %q", m.input.Value())
	}
	key(m, tea.KeyDown)
	if m.input.Value() != "작성 중 초안" || m.histIdx != -1 {
		t.Fatalf("second Down should restore draft: val=%q histIdx=%d", m.input.Value(), m.histIdx)
	}

	// Korean Ctrl+ㅔ (physical Ctrl+P) recalls previous history even from middle of multiline draft.
	run(m, tea.PasteMsg{Content: "\n두 번째 줄"})
	run(m, tea.KeyPressMsg{Code: 'ㅔ', Mod: tea.ModCtrl})
	if m.input.Value() != "!B 둘째 줄1\n둘째 줄2" {
		t.Fatalf("Ctrl+ㅔ did not recall history: %q", m.input.Value())
	}
	// Editing a recalled entry exits history navigation mode so edits stay as a draft.
	typeText(m, " 수정")
	if m.histIdx != -1 {
		t.Fatalf("editing recalled entry should exit history mode, histIdx=%d", m.histIdx)
	}

	// Eviction cap: recording > maxInputHistory keeps only the newest maxInputHistory entries.
	for i := 0; i < maxInputHistory+5; i++ {
		m.recordInputHistory("!A item-" + itoa(i))
	}
	if got := len(m.inputHistory["c1"]); got != maxInputHistory {
		t.Fatalf("history len = %d, want %d", got, maxInputHistory)
	}
	if m.inputHistory["c1"][0] != "!A item-5" || m.inputHistory["c1"][maxInputHistory-1] != "!A item-54" {
		t.Fatalf("unexpected eviction bounds: first=%q last=%q", m.inputHistory["c1"][0], m.inputHistory["c1"][maxInputHistory-1])
	}

	// Switching towers isolates history per tower.
	run(m, m.switchTower("c2", ""))
	if m.histIdx != -1 {
		t.Fatalf("switchTower did not reset histIdx: %d", m.histIdx)
	}
	key(m, tea.KeyUp)
	if m.input.Value() != "" {
		t.Fatalf("c2 should have empty history, got %q", m.input.Value())
	}
	run(m, m.switchTower("c1", ""))
	key(m, tea.KeyUp)
	if m.input.Value() != "!A item-54" {
		t.Fatalf("c1 history lost after tower round-trip: %q", m.input.Value())
	}
}

func TestBangAndSlashTabAutocomplete(t *testing.T) {
	m, f := newTestTower(t, 120, 30)
	f.snap.Towers[0].Sessions = []controller.SessionSummary{
		{SessionID: "s1", Alias: "api", Provider: "claude", Epoch: 1, Activity: controller.ActivityIdle},
		{SessionID: "s2", Alias: "app", Provider: "codex", Epoch: 1, Activity: controller.ActivityIdle},
		{SessionID: "s3", Alias: "web", Provider: "codex", Epoch: 1, Activity: controller.ActivityIdle},
		{SessionID: "s4", Alias: "archived", Provider: "claude", Epoch: 0, Activity: controller.ActivityUnknown},
	}
	m.applySnapshot(f.snap)

	// 1. `!` Tab cycles only active sessions (excluding `archived`) and supports Shift+Tab reverse cycling.
	typeText(m, "!a")
	hint := m.inputHint()
	if !strings.Contains(hint, "1:api") || !strings.Contains(hint, "2:app") || strings.Contains(hint, "archived") {
		t.Fatalf("bang hint mismatch: %q", hint)
	}
	if screen := ansi.Strip(m.Render()); !strings.Contains(screen, "1:api · 2:app") {
		t.Fatalf("rendered screen missing bang hint:\n%s", screen)
	}
	key(m, tea.KeyTab)
	if m.input.Value() != "!api" || m.focus != focusInput {
		t.Fatalf("first Tab on !a = %q (focus=%v)", m.input.Value(), m.focus)
	}
	key(m, tea.KeyTab)
	if m.input.Value() != "!app" {
		t.Fatalf("second Tab on !a = %q", m.input.Value())
	}
	run(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if m.input.Value() != "!api" {
		t.Fatalf("Shift+Tab on !a = %q", m.input.Value())
	}

	// 2. Comma multi-target completion excludes already-picked aliases (`!api,` skips `api`).
	typeText(m, ",")
	key(m, tea.KeyTab)
	if m.input.Value() != "!api,app" {
		t.Fatalf("Tab after !api, = %q, want !api,app", m.input.Value())
	}
	key(m, tea.KeyTab)
	if m.input.Value() != "!api,web" {
		t.Fatalf("second Tab after !api, = %q, want !api,web", m.input.Value())
	}

	// After a space (body text started), Tab falls back to normal focus cycling!
	typeText(m, " 내용 작성")
	key(m, tea.KeyTab)
	if m.focus != focusSessions {
		t.Fatalf("Tab after body text should move focus to focusSessions, got %v", m.focus)
	}

	// 3. `/` Tab completes and cycles slash commands cleanly.
	key(m, tea.KeyEscape) // back to focusInput
	m.input.Reset()
	typeText(m, "/re")
	key(m, tea.KeyTab)
	if m.input.Value() != "/resume" || m.focus != focusInput {
		t.Fatalf("first Tab on /re = %q (focus=%v)", m.input.Value(), m.focus)
	}
	key(m, tea.KeyTab)
	if m.input.Value() != "/restart" {
		t.Fatalf("second Tab on /re = %q", m.input.Value())
	}
	key(m, tea.KeyTab)
	if m.input.Value() != "/rename" {
		t.Fatalf("third Tab on /re = %q", m.input.Value())
	}
	key(m, tea.KeyTab)
	if m.input.Value() != "/refresh" {
		t.Fatalf("fourth Tab on /re = %q", m.input.Value())
	}

	// Trailing text after cursor is preserved when completing `/la` -> `/launch`.
	m.input.Reset()
	typeText(m, "/la codex")
	m.setCursorOffset(3) // right after "/la"
	key(m, tea.KeyTab)
	if m.input.Value() != "/launch codex" {
		t.Fatalf("prefix completion with suffix = %q, want \"/launch codex\"", m.input.Value())
	}

	// Korean label match on `/` (`/이동` -> `/go`) and 1-based number match on `!` (`!1` -> `!api`) match hints.
	m.input.Reset()
	typeText(m, "/이동")
	key(m, tea.KeyTab)
	if m.input.Value() != "/go" {
		t.Fatalf("Tab on /이동 = %q, want /go", m.input.Value())
	}
	m.input.Reset()
	typeText(m, "!1")
	key(m, tea.KeyTab)
	if m.input.Value() != "!api" {
		t.Fatalf("Tab on !1 = %q, want !api", m.input.Value())
	}
}
