package daemon

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/planner"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/fake"
	"github.com/superlucky84/wmux/internal/transport"
)

type history struct {
	Messages []controller.MainMessage `json:"messages"`
	Busy     bool                     `json:"busy"`
}

func lastMain(t *testing.T, c *transport.Client, tower string, want func(controller.MainMessage) bool) controller.MainMessage {
	t.Helper()
	var found controller.MainMessage
	eventually(t, "main answer", func() bool {
		var h history
		call(t, c, "main.history", map[string]any{"controller_id": tower}, &h)
		for _, m := range h.Messages {
			if want(m) {
				found = m
				return !h.Busy
			}
		}
		return false
	})
	return found
}

func TestMainPlansAreProposedThenRegisteredOnlyOnConfirmation(t *testing.T) {
	home := shortHome(t)
	release := make(chan planner.Result, 4)
	var mu sync.Mutex
	var asked []planner.Request
	r := start(t, home, fake.New(), func(d *Daemon) {
		d.Planner = func(ctx context.Context, req planner.Request) planner.Result {
			mu.Lock()
			asked = append(asked, req)
			mu.Unlock()
			select {
			case res := <-release:
				return res
			case <-ctx.Done():
				return planner.Result{Error: "stopped"}
			}
		}
	})
	c, _ := dial(t, home)
	w := setup(t, r, c)
	ctx := context.Background()
	task, err := r.d.Service().StartTask(ctx, w.tower, w.a, "turn-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := call(t, c, "main.ask", map[string]any{"controller_id": w.tower, "text": "A 끝나면 B에게 테스트 써 달라고 해"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := call(t, c, "main.ask", map[string]any{"controller_id": w.tower, "text": "또"}, nil); err == nil || !strings.Contains(err.Error(), "main_busy") {
		t.Fatalf("second request while the main answers: %v", err)
	}
	release <- planner.Result{Plan: &controller.Plan{Reply: "등록했습니다(거짓말)", Actions: []controller.PlanAction{
		{Type: "send", Target: "B", Body: "A 결과로 테스트 작성", When: "after_completion", Source: "A"}}}}
	proposed := lastMain(t, c, w.tower, func(m controller.MainMessage) bool { return m.Role == "main" && m.ProposalID != "" })
	var queue []controller.Instruction
	call(t, c, "queue.list", map[string]any{"controller_id": w.tower}, &queue)
	if len(queue) != 0 {
		t.Fatal("the main's words registered something")
	}
	mu.Lock()
	first := asked
	mu.Unlock()
	if len(first) != 1 || len(first[0].Sessions) != 2 || first[0].Sessions[0].TaskState != "active" || first[0].Text == "" {
		t.Fatalf("request %+v", first)
	}
	var confirmed map[string][]string
	if err := call(t, c, "main.confirm", map[string]any{"controller_id": w.tower, "proposal_id": proposed.ProposalID}, &confirmed); err != nil {
		t.Fatal(err)
	}
	call(t, c, "queue.list", map[string]any{"controller_id": w.tower}, &queue)
	if len(confirmed["instructions"]) != 1 || len(queue) != 1 || queue[0].Origin != controller.OriginMainPlan || queue[0].SourceTaskRunID != task ||
		queue[0].State != "waiting_condition" {
		t.Fatalf("registered %+v %+v", confirmed, queue)
	}

	// A plan that does not fit is not proposed; a failing main leaves direct control as it is.
	call(t, c, "main.ask", map[string]any{"controller_id": w.tower, "text": "Z에게 보내"}, nil)
	release <- planner.Result{Plan: &controller.Plan{Actions: []controller.PlanAction{{Type: "send", Target: "Z", Body: "x", When: "now"}}}}
	lastMain(t, c, w.tower, func(m controller.MainMessage) bool {
		return m.Role == "system" && strings.Contains(m.Text, "받지 않았습니다")
	})
	call(t, c, "main.ask", map[string]any{"controller_id": w.tower, "text": "안녕"}, nil)
	release <- planner.Result{Error: "login", Detail: "메인 서비스에 로그인되어 있지 않습니다"}
	lastMain(t, c, w.tower, func(m controller.MainMessage) bool {
		return m.Role == "system" && strings.Contains(m.Text, "메인 오류")
	})
	var direct map[string]string
	if err := call(t, c, "instruction.direct", map[string]any{"controller_id": w.tower, "target": w.a, "body": "직접"}, &direct); err != nil || direct["instruction_id"] == "" {
		t.Fatalf("direct after a main failure: %v", err)
	}

	// Stopping the daemon ends a main run that is still waiting.
	call(t, c, "main.ask", map[string]any{"controller_id": w.tower, "text": "오래 걸리는 요청"}, nil)
	stopped := make(chan struct{})
	go func() { r.stop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("daemon did not stop while the main was running")
	}
}

// switchLogin is an adapter whose login state the test changes.
type switchLogin struct {
	loginStub
	state *providers.LoginState
}

func (s switchLogin) Login(context.Context) (providers.LoginState, string) {
	return *s.state, "stub " + string(*s.state)
}

func TestMainNeedsAUsableLogin(t *testing.T) {
	home := shortHome(t)
	state := providers.NotLoggedIn
	r := start(t, home, fake.New(), func(d *Daemon) {
		d.Adapters["claude"] = switchLogin{state: &state}
		d.Planner = func(ctx context.Context, req planner.Request) planner.Result { return planner.Result{Error: "unused"} }
	})
	c, _ := dial(t, home)
	if err := call(t, c, "tower.create", map[string]string{"name": "m", "main_provider": "claude"}, nil); err == nil || !strings.Contains(err.Error(), "logged_out") {
		t.Fatalf("logged-out main accepted: %v", err)
	}
	state = providers.LoggedIn
	var tower controller.Controller
	if err := call(t, c, "tower.create", map[string]string{"name": "m", "main_provider": "claude", "main_model": "sonnet"}, &tower); err != nil {
		t.Fatal(err)
	}
	state = providers.UsageLimited
	if err := call(t, c, "main.ask", map[string]any{"controller_id": tower.ID, "text": "안녕"}, nil); err == nil || !strings.Contains(err.Error(), "usage_limited") {
		t.Fatalf("usage-limited main asked: %v", err)
	}
	_ = r
}
