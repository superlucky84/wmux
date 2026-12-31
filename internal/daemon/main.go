package daemon

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/planner"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/codex"
)

// The main agent executor (DESIGN 10.2): the daemon runs the tower's main CLI once per request, off the request
// path. Its failure is a message in the conversation; direct control and registered rules never depend on it.

// PlanFunc asks the main agent (tests replace it).
type PlanFunc func(ctx context.Context, r planner.Request) planner.Result

type mainState struct {
	mu   sync.Mutex
	busy map[string]bool
}

// ModelChoice is a model the user can pick for a tower's main agent.
type ModelChoice struct {
	ID      string   `json:"id"`
	Label   string   `json:"label,omitempty"`
	Efforts []string `json:"efforts,omitempty"`
}

// ModelList is a provider's choices: listed by the CLI, or documented aliases checked on first use.
type ModelList struct {
	Provider string        `json:"provider"`
	Listed   bool          `json:"listed"` // false: aliases; any other ID is accepted and checked on first use
	Models   []ModelChoice `json:"models"`
	Login    string        `json:"login"`
	Detail   string        `json:"detail,omitempty"`
}

func (d *Daemon) models(ctx context.Context, provider string) (ModelList, error) {
	list := ModelList{Provider: provider, Login: string(providers.LoginUnknown)}
	if checker, ok := d.Adapters[provider].(providers.LoginChecker); ok {
		state, detail := checker.Login(ctx)
		list.Login, list.Detail = string(state), detail
	}
	switch provider {
	case "fake":
		// The scripted test provider (Phase 1 checks): no CLI behind it.
		list.Models = []ModelChoice{{ID: "fake", Label: "test double"}}
		return list, nil
	case "claude":
		for _, alias := range []string{"sonnet", "opus", "haiku"} {
			list.Models = append(list.Models, ModelChoice{ID: alias, Label: "Claude Code 별칭"})
		}
		return list, nil
	case "codex":
		adapter, ok := d.Adapters["codex"].(*codex.Adapter)
		if !ok {
			return list, fmt.Errorf("%w: codex adapter not connected", controller.ErrInvalid)
		}
		models, err := adapter.ModelOptions(ctx)
		if err != nil {
			return list, err
		}
		for _, m := range models {
			list.Models = append(list.Models, ModelChoice{ID: m.ID, Efforts: m.Efforts})
		}
		list.Listed = true
		return list, nil
	case "antigravity":
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "agy", "models").Output()
		if err != nil {
			return list, fmt.Errorf("agy models: %w", err)
		}
		for _, line := range strings.Split(string(out), "\n") {
			id, label, ok := strings.Cut(strings.TrimSpace(line), "\t")
			if ok && id != "" && !strings.ContainsAny(id, " :") {
				list.Models = append(list.Models, ModelChoice{ID: id, Label: label})
			}
		}
		list.Listed = true
		return list, nil
	}
	return list, fmt.Errorf("%w: main provider %q", controller.ErrInvalid, provider)
}

// checkMain refuses a main provider that cannot run, or a model the provider does not list.
func (d *Daemon) checkMain(ctx context.Context, provider, model string) error {
	if provider == "" {
		return nil
	}
	list, err := d.models(ctx, provider)
	if err != nil {
		return codedError{code: "main_unavailable", err: fmt.Errorf("메인 %s의 모델 목록을 확인하지 못했습니다: %w", provider, err)}
	}
	switch providers.LoginState(list.Login) {
	case providers.NotLoggedIn, providers.NotInstalled:
		return codedError{code: list.Login, err: errors.New(list.Detail)}
	}
	if model != "" && list.Listed && !slices.ContainsFunc(list.Models, func(m ModelChoice) bool { return m.ID == model }) {
		return codedError{code: "unknown_model", err: fmt.Errorf("%s에 모델 %q가 없습니다 (wmux models --provider %s)", provider, model, provider)}
	}
	return nil
}

func (d *Daemon) plan() PlanFunc {
	if d.Planner != nil {
		return d.Planner
	}
	return func(ctx context.Context, r planner.Request) planner.Result {
		return planner.Ask(ctx, planner.ExecRunner, r)
	}
}

// ask records the user's message and runs the main agent in the background. One request per tower at a time.
func (h *handler) ask(ctx context.Context, controllerID, text string) (controller.MainMessage, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return controller.MainMessage{}, fmt.Errorf("%w: empty message", controller.ErrInvalid)
	}
	towers, err := h.d.svc.Towers(ctx)
	if err != nil {
		return controller.MainMessage{}, err
	}
	var tower *controller.TowerSummary
	for i := range towers {
		if towers[i].ID == controllerID {
			tower = &towers[i]
		}
	}
	if tower == nil {
		return controller.MainMessage{}, fmt.Errorf("%w: controller %q", controller.ErrNotFound, controllerID)
	}
	if tower.MainProvider == "" {
		return controller.MainMessage{}, codedError{code: "no_main", err: errors.New("이 관제탑에는 메인 에이전트가 없습니다. 관제 화면의 /main이나 wmux tower main으로 정하거나, !별칭으로 직접 보내 주세요")}
	}
	if checker, ok := h.d.Adapters[tower.MainProvider].(providers.LoginChecker); ok {
		if state, detail := checker.Login(ctx); state == providers.NotLoggedIn || state == providers.NotInstalled || state == providers.UsageLimited {
			return controller.MainMessage{}, codedError{code: string(state), err: errors.New("메인을 쓸 수 없습니다: " + detail)}
		}
	}
	h.d.main.mu.Lock()
	if h.d.main.busy == nil {
		h.d.main.busy = map[string]bool{}
	}
	if h.d.main.busy[controllerID] {
		h.d.main.mu.Unlock()
		return controller.MainMessage{}, codedError{code: "main_busy", err: errors.New("메인이 앞 요청에 답하는 중입니다")}
	}
	h.d.main.busy[controllerID] = true
	h.d.main.mu.Unlock()
	message, err := h.d.svc.AddMainMessage(ctx, controllerID, "user", text, "")
	if err != nil {
		h.d.main.mu.Lock()
		delete(h.d.main.busy, controllerID)
		h.d.main.mu.Unlock()
		return message, err
	}
	request, err := h.mainRequest(ctx, *tower, text, message.Seq)
	if err != nil {
		h.d.main.mu.Lock()
		delete(h.d.main.busy, controllerID)
		h.d.main.mu.Unlock()
		return message, err
	}
	h.d.mainWG.Add(1)
	go func() {
		defer h.d.mainWG.Done()
		defer func() {
			h.d.main.mu.Lock()
			delete(h.d.main.busy, controllerID)
			h.d.main.mu.Unlock()
			h.d.Notify()
		}()
		result := h.d.plan()(h.d.mainCtx, request)
		if h.d.mainCtx.Err() != nil {
			result = planner.Result{Error: "stopped", Detail: "데몬이 멈춰 메인 요청을 끝내지 못했습니다"}
		}
		h.d.answer(context.Background(), controllerID, result)
	}()
	return message, nil
}

const (
	maxMainReplyBytes        = 2000
	maxMainRepliesTotalBytes = 16000
)

func (h *handler) mainRequest(ctx context.Context, tower controller.TowerSummary, text string, upTo int64) (planner.Request, error) {
	r := planner.Request{
		HandoffsEnabled:    tower.SharingEnabled && !tower.AutomationPaused,
		SharingEnabled:     tower.SharingEnabled,
		ReadRepliesEnabled: tower.MainReadReplies,
		AutomationPaused:   tower.AutomationPaused,
		PausedReason:       tower.PausedReason,
		Provider:           tower.MainProvider,
		Model:              tower.MainModel,
		Tower:              tower.Name,
		Text:               text,
		Dir:                filepath.Join(h.d.Home, "main", tower.ID),
	}
	aliases := map[string]string{}
	sessionIndex := map[string]int{}
	replyBudget := maxMainRepliesTotalBytes
	for i, s := range tower.Sessions {
		aliases[s.SessionID] = s.Alias
		sessionIndex[s.SessionID] = i
		var warnings []string
		switch s.Activity {
		case controller.ActivityWaitingPermission:
			warnings = append(warnings, "권한 승인 대기")
		case controller.ActivityWaitingInput:
			warnings = append(warnings, "사용자 질문 응답 대기")
		case controller.ActivityError:
			warnings = append(warnings, "세션 오류")
		}
		if s.PairingPending {
			warnings = append(warnings, "Codex 대화 연결 코드 입력 대기")
		}
		if len(s.MissedHandoffIDs) > 0 {
			warnings = append(warnings, "인계·보고 누락 의심 ("+strings.Join(s.MissedHandoffIDs, ", ")+")")
		}
		if len(s.HandoffAskingIDs) > 0 {
			warnings = append(warnings, "사용자에게 묻고 멈춤, 인계·보고는 그 뒤 ("+strings.Join(s.HandoffAskingIDs, ", ")+")")
		}
		view := planner.SessionView{
			Number:            s.Number,
			Alias:             s.Alias,
			Role:              s.Role,
			Provider:          s.Provider,
			Member:            s.Epoch > 0,
			Activity:          string(s.Activity),
			IdleSince:         s.IdleSince,
			LastReplyAt:       s.LastReplyAt,
			HasUnreadReply:    s.UnreadReply,
			Attention:         s.Attention,
			ActiveWarnings:    warnings,
			PendingHandoffIDs: s.PendingHandoffIDs,
			MissedHandoffIDs:  s.MissedHandoffIDs,
		}
		if s.Epoch > 0 {
			ref := controller.SessionRef{SessionID: s.SessionID, Epoch: s.Epoch}
			if _, state, err := h.d.svc.CurrentTaskState(ctx, ref); err == nil {
				view.TaskState = state
			}
			if tower.MainReadReplies && s.LastReplyID != "" {
				if replyBudget < 64 {
					view.LatestReplyTruncated = true
				} else if rec, ok, err := h.d.svc.LatestMembershipReply(ctx, tower.ID, ref); err == nil && ok {
					if trimmed := strings.TrimSpace(rec.Content); trimmed != "" {
						limit := min(maxMainReplyBytes, replyBudget)
						body, truncated := controller.TruncateUTF8Bytes(trimmed, limit, "\n…(잘림)")
						view.LatestReply = body
						view.LatestReplyTruncated = truncated || rec.Truncated
						replyBudget -= len(body)
					}
				}
			}
		}
		r.Sessions = append(r.Sessions, view)
	}
	queue, err := h.d.svc.Queue(ctx, tower.ID, "")
	if err != nil {
		return r, err
	}
	for i := range queue {
		h.annotate(ctx, &queue[i])
		in := queue[i]
		if in.State != "registered" && in.State != "waiting_condition" && in.State != "waiting_target" &&
			in.State != "delivery_unknown" && in.State != "not_sent" && !in.AwaitingHandoff() {
			continue
		}
		body := []rune(strings.Join(strings.Fields(in.Body), " "))
		switch {
		case in.Handoff != nil:
			body = []rune("인계 작업")
		case in.Origin == controller.OriginAutonomous:
			body = []rune("에이전트 메시지")
		}
		if len(body) > 120 {
			body = append(body[:119], '…')
		}
		targetAlias := aliases[in.Target.SessionID]
		attr := controller.AttributeWait(in, targetAlias)
		r.Instructions = append(r.Instructions, planner.InstructionView{
			ID:              in.ID,
			Target:          targetAlias,
			State:           in.State,
			Condition:       string(in.Condition),
			Body:            string(body),
			AwaitingHandoff: in.AwaitingHandoff(),
			MissedHandoff:   in.MissedHandoff,
			HandoffAsking:   in.HandoffAsking,
			WaitOwner:       attr.Owner,
			WaitReason:      attr.Line,
		})
		if attr.Line != "" {
			if idx, ok := sessionIndex[in.Target.SessionID]; ok {
				r.Sessions[idx].BlockedQueueReasons = append(r.Sessions[idx].BlockedQueueReasons, in.ID+": "+attr.Line)
			}
		}
	}
	history, err := h.d.svc.MainHistory(ctx, tower.ID, 13)
	if err != nil {
		return r, err
	}
	for _, m := range history {
		if m.Seq < upTo {
			r.History = append(r.History, m)
		}
	}
	if len(r.History) > 12 {
		r.History = r.History[len(r.History)-12:]
	}
	return r, nil
}

// answer turns the main agent's result into conversation lines and, for a valid plan, a proposal.
func (d *Daemon) answer(ctx context.Context, controllerID string, result planner.Result) {
	if result.Plan == nil {
		d.svc.AddMainMessage(ctx, controllerID, "system", "메인 오류: "+result.Detail+". 직접 지시(!별칭)와 등록된 규칙은 그대로 동작합니다.", "")
		return
	}
	out, err := d.svc.Propose(ctx, controllerID, *result.Plan)
	reply := strings.TrimSpace(result.Plan.Reply)
	switch {
	case err != nil:
		d.svc.AddMainMessage(ctx, controllerID, "system", "메인 계획을 확인하지 못했습니다: "+err.Error(), "")
	case out.Question != "":
		d.svc.AddMainMessage(ctx, controllerID, "main", strings.TrimSpace(reply+"\n"+out.Question), "")
	case len(out.Problems) > 0:
		if reply != "" {
			d.svc.AddMainMessage(ctx, controllerID, "main", reply, "")
		}
		d.svc.AddMainMessage(ctx, controllerID, "system", "메인의 계획을 받지 않았습니다: "+strings.Join(out.Problems, "; "), "")
	case out.Proposal != nil:
		if reply == "" {
			reply = "계획을 제안합니다."
		}
		d.svc.AddMainMessage(ctx, controllerID, "main", reply, out.Proposal.ID)
	default:
		if reply == "" {
			reply = "(답이 비어 있습니다)"
		}
		d.svc.AddMainMessage(ctx, controllerID, "main", reply, "")
	}
}

// confirm registers a proposal (or a selected/edited subset of its actions) the user accepted. A proposal that no
// longer fits the state is dropped with the reason.
func (h *handler) confirm(ctx context.Context, controllerID, proposalID string, actions []controller.ActionOverride) ([]string, error) {
	ids, err := h.d.svc.ConfirmProposalWith(ctx, controllerID, proposalID, actions)
	if errors.Is(err, controller.ErrProposalChanged) {
		h.d.svc.RejectProposal(ctx, controllerID, proposalID, err.Error())
		h.d.svc.AddMainMessage(ctx, controllerID, "system", "상태가 바뀌어 제안을 등록하지 않았습니다: "+err.Error(), proposalID)
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	msg := "등록했습니다: " + strings.Join(ids, ", ")
	if len(ids) == 0 {
		msg = "선택한 취소 동작을 처리했습니다."
	}
	h.d.svc.AddMainMessage(ctx, controllerID, "system", msg, proposalID)
	return ids, nil
}
