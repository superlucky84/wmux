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

var errNotAMember = &controller.AgentError{
	ErrorCode:       "not_member",
	Reason:          "이 명령은 관제탑에 참여한 에이전트 세션 안에서 실행해 주세요",
	SuggestedAction: "사용자에게 이 세션을 관제탑에 초대(wmux join 또는 TUI Ctrl+N)해 달라고 요청하세요",
}

// agentCaller finds the member session an agent command comes from (DESIGN 9.1): the requesting process runs below
// a member's agent CLI, or (Codex, whose commands run in its shared daemon) it carries that member's conversation
// ID. That daemon can itself run below the Codex screen that started it, so a carried thread ID outweighs being
// below a Codex member (issue #13). More than one match is refused rather than guessed.
func (h *handler) agentCaller(ctx context.Context, env map[string]string) (string, controller.SessionRef, error) {
	members, err := h.d.svc.ActiveMembers(ctx)
	if err != nil {
		return "", controller.SessionRef{}, err
	}
	claims := map[string]string{}
	if id, err := codex.ThreadFromEnv(env); err == nil {
		claims["codex"] = id
	}
	if id, err := antigravity.ConversationFromEnv(env); err == nil {
		claims["antigravity"] = id
	}
	var found []controller.Member
	if peer, ok := transport.PeerFrom(ctx); ok {
		if table, err := proc.Snapshot(ctx); err == nil {
			for _, m := range members {
				if thread := claims["codex"]; thread != "" && m.Provider == "codex" && m.Binding.NativeConversationID != thread {
					continue
				}
				if m.Binding.AgentPID > 0 && table.IsDescendant(peer.PID, proc.Process{PID: m.Binding.AgentPID, Started: m.Binding.AgentStarted}) {
					found = append(found, m)
				}
			}
		}
	}
	if len(found) == 0 {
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
		LSAddress string                `json:"ls_address"`
		CSRFToken string                `json:"csrf_token"`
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
	res, err := h.d.svc.Receive(ctx, tower, ref, cid, p.Ack)
	if err != nil {
		return empty, err
	}
	if p.LSAddress != "" && p.CSRFToken != "" {
		h.d.setAgyEndpoint(ref, antigravity.LiveEndpoint{Address: p.LSAddress, CSRFToken: p.CSRFToken})
	}
	switch {
	case p.Ack != "":
		h.d.markAgyReceiveWaiting(ref, false)
		h.d.startReceivedAntigravityTask(ctx, tower, ref, p.Ack)
	case res.AttemptID == "":
		h.d.markAgyReceiveWaiting(ref, true)
	default:
		h.d.markAgyReceiveWaiting(ref, false)
	}
	return res, nil
}

// startReceivedAntigravityTask marks the session working as soon as `wmux receive` acknowledges delivery
// and links the accepted instruction to a task run so the reply captured from transcript.jsonl attaches to it.
func (d *Daemon) startReceivedAntigravityTask(ctx context.Context, tower string, ref controller.SessionRef, attemptID string) {
	turn := "receive:" + attemptID
	task, found, err := d.svc.TaskByNativeTurn(ctx, ref, turn)
	if err != nil {
		return
	}
	if !found {
		if task, err = d.svc.StartTask(ctx, tower, ref, turn); err != nil {
			return
		}
	}
	if attempts, err := d.svc.AcceptedAttempts(ctx, ref); err == nil {
		for _, a := range attempts {
			if a.AttemptID == attemptID {
				_ = d.svc.MarkStarted(ctx, tower, a.InstructionID, task)
			}
		}
	}
	_, _ = d.svc.RecordObservation(ctx, tower, controller.Observation{
		Ref:           ref,
		SourceEventID: "antigravity:receive:" + attemptID,
		Activity:      controller.ActivityWorking,
		TaskRunID:     task,
		Body:          []byte("antigravity receive acked " + attemptID),
	})
}
