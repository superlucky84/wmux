package daemon

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/proc"
	"github.com/superlucky84/wmux/internal/providers/antigravity"
	"github.com/superlucky84/wmux/internal/providers/codex"
	"github.com/superlucky84/wmux/internal/transport"
)

var errNotAMember = codedError{code: "not_member", err: errors.New("이 명령은 관제탑에 참여한 에이전트 세션 안에서 실행해 주세요")}

// agentCaller finds the member session an agent command comes from (DESIGN 9.1): the requesting process runs below
// a member's agent CLI, or (Codex, whose commands run in its shared daemon) it carries that member's conversation
// ID. More than one match is refused rather than guessed.
func (h *handler) agentCaller(ctx context.Context, env map[string]string) (string, controller.SessionRef, error) {
	members, err := h.d.svc.ActiveMembers(ctx)
	if err != nil {
		return "", controller.SessionRef{}, err
	}
	var found []controller.Member
	if peer, ok := transport.PeerFrom(ctx); ok {
		if table, err := proc.Snapshot(ctx); err == nil {
			for _, m := range members {
				if m.Binding.AgentPID > 0 && table.IsDescendant(peer.PID, proc.Process{PID: m.Binding.AgentPID, Started: m.Binding.AgentStarted}) {
					found = append(found, m)
				}
			}
		}
	}
	if len(found) == 0 {
		claims := map[string]string{}
		if id, err := codex.ThreadFromEnv(env); err == nil {
			claims["codex"] = id
		}
		if id, err := antigravity.ConversationFromEnv(env); err == nil {
			claims["antigravity"] = id
		}
		for _, m := range members {
			if id, ok := claims[m.Provider]; ok && id == m.Binding.NativeConversationID {
				found = append(found, m)
			}
		}
	}
	if len(found) != 1 {
		return "", controller.SessionRef{}, errNotAMember
	}
	return found[0].ControllerID, found[0].Ref, nil
}

// receive requires both the model tool's conversation ID and its ancestry under the invited pane's CLI.
func (h *handler) receive(ctx context.Context, params json.RawMessage) (controller.Received, error) {
	var p struct {
		NativeEnv map[string]string     `json:"native_env"`
		Target    controller.SessionRef `json:"target"`
		Ack       string                `json:"ack"`
	}
	var empty controller.Received
	if err := decode(params, &p); err != nil {
		return empty, err
	}
	cid, err := antigravity.ConversationFromEnv(p.NativeEnv)
	if err != nil {
		return empty, codedError{code: "not_in_agent", err: errors.New("Antigravity 대화에서 에이전트에게 wmux receive를 실행해 달라고 해 주세요")}
	}
	tower, ref, err := h.agentCaller(ctx, nil) // ancestry only
	if err != nil {
		return empty, err
	}
	if p.Target != (controller.SessionRef{}) && p.Target != ref {
		return empty, controller.ErrStaleMembership
	}
	if _, err := h.locate(ctx, tower, ref); err != nil {
		return empty, err
	}
	return h.d.svc.Receive(ctx, tower, ref, cid, p.Ack)
}
