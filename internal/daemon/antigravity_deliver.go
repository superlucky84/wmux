package daemon

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/antigravity"
	"github.com/superlucky84/wmux/internal/tmux"
)

func (d *Daemon) verifyAntigravityPane(ctx context.Context, ref controller.SessionRef) (socket string, bound boundPane, convID string, err error) {
	recorded, err := d.svc.RecordedBinding(ctx, ref)
	if err != nil {
		return "", boundPane{}, "", err
	}
	socket = strings.SplitN(recorded.TmuxServer, "|", 2)[0]
	if socket == "" || recorded.PaneID == "" {
		return "", boundPane{}, "", fmt.Errorf("Antigravity pane binding missing")
	}
	bound, err = bindPane(ctx, socket, recorded.PaneID)
	if err != nil {
		return "", boundPane{}, "", err
	}
	if bound.agent.Provider != tmux.Antigravity {
		return "", boundPane{}, "", controller.ErrBindingChanged
	}
	bound.binding.NativeConversationID = recorded.NativeConversationID
	if bound.binding != recorded {
		return "", boundPane{}, "", controller.ErrBindingChanged
	}
	convID = recorded.NativeConversationID
	if members, err := d.svc.ActiveMembers(ctx); err == nil {
		for _, m := range members {
			if m.Ref == ref && m.ReceiveConversationID != "" {
				convID = m.ReceiveConversationID
				break
			}
		}
	}
	return socket, bound, convID, nil
}

func (d *Daemon) boundAntigravityConversations(ctx context.Context, self controller.SessionRef) map[string]bool {
	exclude := map[string]bool{}
	members, err := d.svc.ActiveMembers(ctx)
	if err != nil {
		return exclude
	}
	for _, m := range members {
		if m.Provider != string(tmux.Antigravity) || m.Ref == self {
			continue
		}
		if m.Binding.NativeConversationID != "" {
			exclude[m.Binding.NativeConversationID] = true
		}
		if m.ReceiveConversationID != "" {
			exclude[m.ReceiveConversationID] = true
		}
	}
	return exclude
}

// antigravityReady checks that the bound Antigravity pane still runs the exact recorded `agy` process,
// is not currently polling `wmux receive`, and is idle (via transcript/ConversationService when known,
// plus a visible-screen check for busy/permission prompts).
func (d *Daemon) antigravityReady(ctx context.Context, t providers.Target) (bool, string, error) {
	return d.agyReady(ctx, t, false)
}

// antigravityReadyWhileBusy is antigravityReady for a user-approved handoff: a running turn is fine (the TUI queues
// the message), a question, a cancellation or a permission/trust prompt is not.
func (d *Daemon) antigravityReadyWhileBusy(ctx context.Context, t providers.Target) (bool, string, error) {
	return d.agyReady(ctx, t, true)
}

func (d *Daemon) agyReady(ctx context.Context, t providers.Target, allowBusy bool) (bool, string, error) {
	ref := controller.SessionRef{SessionID: t.SessionID, Epoch: t.Epoch}
	if d.isAgyReceiveWaiting(ref) {
		return false, "Antigravity 대화에서 wmux receive 수신 대기", nil
	}
	socket, bound, convID, err := d.verifyAntigravityPane(ctx, ref)
	if err != nil {
		return false, "Antigravity pane 확인 실패: " + err.Error(), nil
	}
	if allowBusy && convID == "" {
		// Mid-turn, the screen alone cannot tell a question picker from a running turn, and a turn whose start
		// was not recorded would take the handoff as its own: wait for idle.
		return false, "Antigravity 대화가 아직 결합되지 않아 작업 중에는 보내지 않습니다", nil
	}
	if convID != "" {
		if ep, ok := d.agyEndpoint(ref); ok {
			if runState, err := antigravity.QueryRunState(ctx, ep, convID); err == nil {
				if runState == "RUN_STATE_CANCELLING" || (runState == "RUN_STATE_RUNNING" && !allowBusy) {
					return false, "Antigravity가 작업 중입니다", nil
				}
			}
		}
		if adapter, ok := d.Adapters["antigravity"].(*antigravity.Adapter); ok {
			st, _, err := adapter.CurrentState(convID)
			if err != nil && allowBusy {
				return false, "Antigravity 대화 상태를 읽지 못해 작업 중에는 보내지 않습니다", nil
			}
			if err == nil {
				switch {
				case st.WaitingInput:
					return false, "Antigravity가 질문 응답을 기다리는 중입니다", nil
				case st.Working && !st.ReceiveWait && !allowBusy:
					return false, "Antigravity가 작업 중입니다", nil
				}
			}
		}
	}
	screen, err := tmux.Client{Socket: socket}.Run(ctx, "capture-pane", "-p", "-J", "-t", bound.pane.ID)
	if err != nil {
		return false, "Antigravity 화면 확인 실패: " + err.Error(), nil
	}
	if reason := screenReason(screen, allowBusy); reason != "" {
		return false, reason, nil
	}
	return true, "", nil
}

// screenReason is what on the visible screen blocks a paste: any prompt, and while not delivering mid-turn, a
// running response too.
func screenReason(screen string, allowBusy bool) string {
	// One held message at a time: another paste would join it, and the next user input would start both.
	if reason := antigravity.ScreenQueuedReason(screen); reason != "" {
		return reason
	}
	if allowBusy {
		if reason := antigravity.ScreenPromptReason(screen); reason != "" {
			return reason
		}
		// The user often types the next request while the agent works; a paste would merge into that draft.
		return antigravity.ScreenDraftReason(screen)
	}
	return antigravity.ScreenBusyReason(screen)
}

// antigravityDeliver writes payload into the verified Antigravity tmux pane via a temporary named tmux
// paste buffer (bracketed paste `-p`, deleted immediately `-d`) followed by Enter.
func (d *Daemon) antigravityDeliver(ctx context.Context, t providers.Target, payload string) (string, error) {
	return d.agyDeliver(ctx, t, payload, false)
}

// antigravityDeliverWhileBusy pastes a user-approved handoff while the agent is mid-turn; the TUI queues it.
func (d *Daemon) antigravityDeliverWhileBusy(ctx context.Context, t providers.Target, payload string) (string, error) {
	return d.agyDeliver(ctx, t, payload, true)
}

func (d *Daemon) agyDeliver(ctx context.Context, t providers.Target, payload string, allowBusy bool) (string, error) {
	ref := controller.SessionRef{SessionID: t.SessionID, Epoch: t.Epoch}
	if d.isAgyReceiveWaiting(ref) {
		return "", fmt.Errorf("Antigravity 대화에서 wmux receive 수신 대기")
	}
	socket, bound, _, err := d.verifyAntigravityPane(ctx, ref)
	if err != nil {
		return "", err
	}
	client := tmux.Client{Socket: socket}
	screen, err := client.Run(ctx, "capture-pane", "-p", "-J", "-t", bound.pane.ID)
	if err != nil {
		return "", err
	}
	if reason := screenReason(screen, allowBusy); reason != "" {
		return "", fmt.Errorf("%s", reason)
	}
	bufName := "wmux-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	load := exec.CommandContext(ctx, "tmux", "-S", socket, "load-buffer", "-b", bufName, "-")
	load.Stdin = strings.NewReader(payload)
	if out, err := load.CombinedOutput(); err != nil {
		return "", fmt.Errorf("tmux load-buffer: %v %s", err, strings.TrimSpace(string(out)))
	}
	if _, err := client.Run(ctx, "paste-buffer", "-p", "-d", "-b", bufName, "-t", bound.pane.ID); err != nil {
		_, _ = client.Run(ctx, "delete-buffer", "-b", bufName)
		return "", fmt.Errorf("tmux paste-buffer: %w", err)
	}
	select {
	case <-ctx.Done():
		return "", fmt.Errorf("%w: %v", antigravity.ErrDeliverUncertain, ctx.Err())
	case <-time.After(120 * time.Millisecond):
	}
	if _, err := client.Run(ctx, "send-keys", "-t", bound.pane.ID, "Enter"); err != nil {
		return "", fmt.Errorf("%w: tmux send-keys Enter: %v", antigravity.ErrDeliverUncertain, err)
	}
	return "antigravity-tmux:" + t.SessionID + ":" + strconv.FormatInt(time.Now().UnixNano(), 10), nil
}
