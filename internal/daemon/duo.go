//go:build duo

package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers/antigravity"
	"github.com/superlucky84/wmux/internal/providers/codex"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/tmux"
	"github.com/superlucky84/wmux/internal/transport"
)

// Duo is a foreground-only experiment. Never run the normal RPC router or dispatcher here.
type Duo struct {
	*handler
	team             store.EventTeam
	db               *store.Store
	tower            controller.Controller
	root             string
	session, control string
	adapter          *codex.Adapter
	once             sync.Once
	cancel           context.CancelFunc
}
type DuoRole struct {
	Role, Provider, Model, Pane, Code, Reason string
	Connected                                 bool
}

func (x *Duo) Team() store.EventTeam { return x.team }

type duoRoleSpec struct {
	role string
	store.EventModel
}

func (x *Duo) roles() []duoRoleSpec {
	return []duoRoleSpec{{"designer", x.team.Designer}, {"reviewer", x.team.Reviewer}}
}
func (x *Duo) Socket() string { return filepath.Join(x.d.Home, "team.sock") }
func (x *Duo) Close() {
	x.once.Do(func() {
		x.cancel()
		if x.d.server != nil {
			x.d.server.Close()
		}
		x.adapter.Close()
		x.db.Close()
	})
}

func OpenDuo(ctx context.Context, home, root string) (*Duo, error) {
	return openDuo(ctx, home, root, nil)
}
func OpenDuoWithTeam(ctx context.Context, home, root string, team store.EventTeam) (*Duo, error) {
	return openDuo(ctx, home, root, &team)
}
func openDuo(ctx context.Context, home, root string, selection *store.EventTeam) (*Duo, error) {
	if !filepath.IsAbs(home) {
		return nil, errors.New("absolute experiment directory required")
	}
	marker := filepath.Join(home, "duo-project")
	if err := store.EnsurePrivateDir(home); err != nil {
		return nil, err
	}
	fresh := root != ""
	config := filepath.Join(home, "team.json")
	var team store.EventTeam
	if !fresh {
		found, err := store.ReadPrivateJSON(config, &team)
		if err != nil {
			return nil, err
		}
		if !found {
			team = team.Defaults()
		}
		if selection != nil && team != selection.Defaults() {
			return nil, errors.New("저장된 역할별 모델이 일치하지 않습니다")
		}
	} else if selection != nil {
		team = selection.Defaults()
	} else {
		team = team.Defaults()
	}
	if err := team.Validate(); err != nil {
		return nil, err
	}
	if fresh {
		entries, err := os.ReadDir(home)
		if err != nil || len(entries) > 0 {
			return nil, errors.New("empty experiment directory required")
		}
		if err = store.WritePrivateJSON(config, team); err != nil {
			return nil, err
		}
		if err = os.WriteFile(marker, []byte(root), 0600); err != nil {
			return nil, err
		}
	} else {
		b, err := os.ReadFile(marker)
		if err != nil {
			return nil, err
		}
		root = string(b)
	}
	if !filepath.IsAbs(root) {
		return nil, errors.New("absolute project required")
	}
	db, err := store.Open(ctx, home)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	a := codex.New()
	self, _ := os.Executable()
	d := &Daemon{Home: home, AutoPairBin: self, svc: controller.New(db.DB()), Main: func() string { return "locked" }, Adapters: map[string]controller.Adapter{"codex": a}}
	x := &Duo{team: team, handler: &handler{d: d}, root: root, db: db, adapter: a, cancel: cancel}
	ok := false
	defer func() {
		if !ok {
			x.Close()
		}
	}()
	d.server, err = transport.Listen(home, x)
	if err != nil {
		return nil, err
	}
	if fresh {
		// A private server gives both child CLIs their own WMUX_HOME from birth.
		cmd := exec.CommandContext(ctx, "tmux", "-S", x.Socket(), "-f", "/dev/null", "new-session", "-d", "-P", "-F", "#{session_id} #{pane_id}", "-s", "duo", "-n", "control", "-c", root, "/bin/sleep", "604800")
		cmd.Env = append(os.Environ(), "TMUX=", "TMUX_PANE=", "CODEX_THREAD_ID=", "CODEX_SESSION_ID=", "WMUX_HOME="+home)
		b, e := cmd.CombinedOutput()
		if e != nil {
			return nil, fmt.Errorf("tmux: %w %s", e, b)
		}
		x.session, x.control, _ = strings.Cut(strings.TrimSpace(string(b)), " ")
		if x.session == "" || x.control == "" {
			return nil, errors.New("missing tmux identity")
		}
		if err = os.WriteFile(filepath.Join(home, "session.id"), b, 0600); err != nil {
			return nil, err
		}
		srv, e := (tmux.Client{Socket: x.Socket()}).Server(ctx)
		if e != nil {
			return nil, e
		}
		if err = os.WriteFile(filepath.Join(home, "server.id"), []byte(srv.Key()), 0600); err != nil {
			return nil, err
		}
		x.tower, err = d.svc.CreateController(ctx, controller.Controller{Name: "Doc-Driven Duo", TmuxServer: x.Socket()})
		if err != nil {
			return nil, err
		}
		if _, e = (tmux.Client{Socket: x.Socket()}).Run(ctx, "set-option", "-t", x.session, "@duo_owner", x.tower.ID); e != nil {
			return nil, e
		}
	} else {
		b, err := os.ReadFile(filepath.Join(home, "session.id"))
		if err != nil {
			return nil, err
		}
		x.session, x.control, _ = strings.Cut(strings.TrimSpace(string(b)), " ")
		ts, e := d.svc.Towers(ctx)
		if e != nil || len(ts) != 1 {
			return nil, errors.New("cannot identify team")
		}
		x.tower = ts[0].Controller
		if err = x.verify(ctx); err != nil {
			return nil, err
		}
	}
	go d.server.Serve(ctx)
	ok = true
	return x, nil
}
func (x *Duo) verify(ctx context.Context) error {
	s, err := (tmux.Client{Socket: x.Socket()}).Server(ctx)
	key, e := os.ReadFile(filepath.Join(x.d.Home, "server.id"))
	if err != nil || e != nil || s.Key() != string(key) || x.Socket() != x.tower.TmuxServer {
		return errors.New("실험 tmux 서버를 확인할 수 없습니다")
	}
	owner, err := (tmux.Client{Socket: x.Socket()}).Run(ctx, "display-message", "-p", "-t", x.session, "#{session_id} #{@duo_owner}")
	if err != nil || strings.TrimSpace(owner) != x.session+" "+x.tower.ID {
		return errors.New("실험 세션 소유권 확인 실패")
	}
	return nil
}
func (x *Duo) owned(ctx context.Context) error {
	if err := x.verify(ctx); err != nil {
		return err
	}
	panes, err := (tmux.Client{Socket: x.Socket()}).Run(ctx, "list-panes", "-s", "-t", x.session, "-F", "#{pane_id} #{@wmux_launch}")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(strings.TrimSpace(panes), "\n") {
		pane, mark, _ := strings.Cut(line, " ")
		if pane == x.control {
			continue
		}
		var count int
		err = x.db.DB().QueryRowContext(ctx, "SELECT count(*) FROM launches WHERE controller_id=? AND launch_id=? AND (pane_id=? OR (state='requested' AND pane_id IS NULL))", x.tower.ID, mark, pane).Scan(&count)
		if err != nil || count != 1 {
			return fmt.Errorf("실험 소유가 확인되지 않은 pane %s · 작업 거부", pane)
		}
	}
	return nil
}
func (x *Duo) Stop(ctx context.Context) error {
	if err := x.owned(ctx); err != nil {
		return err
	}
	_, err := (tmux.Client{Socket: x.Socket()}).Run(ctx, "kill-session", "-t", x.session)
	return err
}

// Call is an allowlist. A pairing claim still needs the matching user shell record.
func (x *Duo) Call(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	switch method {
	case "snapshot":
		return x.snapshot(ctx)
	case "duo.join":
		var p struct{ Code, Thread string }
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		if err := x.verify(ctx); err != nil {
			return nil, err
		}
		ts, err := x.d.svc.Towers(ctx)
		if err != nil {
			return nil, err
		}
		for _, t := range ts {
			for _, s := range t.Sessions {
				if s.Provider == "codex" && s.PairingPending && s.PairingCode == p.Code && p.Code != "" {
					return x.claim(ctx, sessionParams{Code: p.Code, NativeEnv: map[string]string{codex.ThreadEnv: p.Thread}})
				}
			}
		}
		return nil, controller.ErrPairing
	default:
		return nil, errors.New("자율 협업 실험에서는 일반 명령을 사용할 수 없습니다")
	}
}

func (x *Duo) Start(ctx context.Context) error {
	if err := x.owned(ctx); err != nil {
		return err
	}
	if err := x.recoverLaunches(ctx); err != nil {
		return err
	}
	var failures []error
	for _, r := range x.roles() {
		var state string
		if err := x.db.DB().QueryRowContext(ctx, "SELECT coalesce(max(state),'') FROM launches WHERE controller_id=? AND alias=?", x.tower.ID, r.role).Scan(&state); err != nil {
			return err
		}
		// Even a failed mark may leave a live process. Never respawn an ambiguous launch.
		if state != "" {
			if state != "bound" {
				failures = append(failures, fmt.Errorf("%s 실행 여부 불명 · 재실행 차단", r.role))
			}
			continue
		}
		bin, err := exec.LookPath(r.Executable())
		if err != nil {
			failures = append(failures, err)
			continue
		}
		// Give tmux a multi-argument command with the binary checked by the parent.
		// This avoids a login shell resolving a different CLI on its own PATH.
		prior := x.d.Launch
		if prior == nil {
			x.d.Launch = func(provider, nativeID string, resume bool) []string {
				args := defaultLaunch(provider, nativeID, resume)
				if r.Model != "" {
					args = append(args, "--model", r.Model)
				}
				return append([]string{"/usr/bin/env", bin}, args[1:]...)
			}

		}
		_, err = x.launch(ctx, launchParams{ControllerID: x.tower.ID, Provider: r.Provider, Alias: r.role, ProjectRoot: x.root, Target: x.session, TmuxSocket: x.Socket()})
		x.d.Launch = prior
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", r.role, err))
		}
	}
	return errors.Join(failures...)
}

func (x *Duo) Status(ctx context.Context) ([]DuoRole, error) {
	if err := x.verify(ctx); err != nil {
		return nil, err
	}
	if _, err := x.d.settlePairings(ctx); err != nil {
		return nil, err
	}
	ts, err := x.d.svc.Towers(ctx)
	if err != nil || len(ts) != 1 {
		return nil, errors.New("team unavailable")
	}
	var roles []DuoRole
	for _, r := range x.roles() {
		out := DuoRole{Role: r.role, Provider: r.Provider, Model: r.Model, Reason: "미연결"}
		for _, s := range ts[0].Sessions {
			if s.Alias != r.role || s.Provider != r.Provider {
				continue
			}
			if s.Role != r.role {
				if _, _, err = x.d.svc.SetSessionRole(ctx, x.tower.ID, s.SessionID, r.role); err != nil {
					return nil, err
				}
			}
			if err = x.identify(ctx, s, &out); err != nil {
				out.Reason = err.Error()
			}
		}
		roles = append(roles, out)
	}
	return roles, nil
}
func (x *Duo) identify(ctx context.Context, s controller.SessionSummary, out *DuoRole) error {
	ref := controller.SessionRef{SessionID: s.SessionID, Epoch: s.Epoch}
	b, err := x.d.svc.RecordedBinding(ctx, ref)
	if err != nil {
		return err
	}
	out.Pane = b.PaneID
	pane, err := bindPane(ctx, x.Socket(), b.PaneID)
	if err != nil {
		return err
	}
	expected := b
	expected.NativeConversationID = ""
	if pane.binding != expected || pane.pane.CWD != x.root || string(pane.agent.Provider) != s.Provider {
		return controller.ErrBindingChanged
	}
	var launch, native string
	if err = x.db.DB().QueryRowContext(ctx, "SELECT launch_id,coalesce(native_id,'') FROM launches WHERE session_id=? AND state='bound'", s.SessionID).Scan(&launch, &native); err != nil {
		return err
	}
	mark, err := (tmux.Client{Socket: x.Socket()}).Run(ctx, "display-message", "-p", "-t", b.PaneID, "#{@wmux_launch}")
	if err != nil || strings.TrimSpace(mark) != launch {
		return controller.ErrBindingChanged
	}
	// A fresh agy shell has no transcript. Workers never send it prompts or use its history.
	if s.Provider == "antigravity" {
		screen, e := (tmux.Client{Socket: x.Socket()}).Run(ctx, "capture-pane", "-p", "-J", "-t", b.PaneID)
		if e != nil {
			return e
		}
		if reason := screenReason(screen, false); reason != "" {
			return errors.New(reason)
		}
		if reason := antigravity.ScreenDraftReason(screen); reason != "" {
			return errors.New(reason)
		}
		out.Connected = true
		out.Reason = "연결 창 확인 · 별도 작업"
		return nil
	}
	id := b.NativeConversationID
	if s.Provider == "codex" && id != "" {
		screen, e := (tmux.Client{Socket: x.Socket()}).Run(ctx, "capture-pane", "-p", "-J", "-t", b.PaneID)
		current, ok := codex.MatchScreenThread(x.adapter.Home, x.root, screen, nil)
		if e != nil || !ok {
			return errors.New("Codex 현재 대화 재확인 대기")
		}
		if current != id {
			return controller.ErrBindingChanged
		}
	}
	if s.Provider == "claude" || id == "" {
		id, err = x.nativeID(ctx, pane, nil, false)
		if err != nil || id == "" {
			if s.Provider == "codex" {
				out.Code = s.PairingCode
				if out.Code == "" {
					out.Code, err = x.d.svc.IssuePairing(ctx, x.tower.ID, ref)
					if err != nil {
						return err
					}
				}
			}
			return errors.New("대화 식별 대기")
		}
		if native != "" && id != native {
			return controller.ErrBindingChanged
		}
		if b.NativeConversationID == "" {
			if err = x.d.svc.BindNativeConversation(ctx, x.tower.ID, ref, id); err != nil {
				return err
			}
		}
	}
	out.Connected = true
	out.Reason = "연결 확인"
	return nil
}

func (x *Duo) Project() string { return x.root }

// RetryPair lets the operator retry the guarded local shell pairing after clearing
// an interactive CLI trust prompt. No model instruction is submitted.
func (x *Duo) RetryPair(ctx context.Context) error {
	if err := x.owned(ctx); err != nil {
		return err
	}
	members, err := x.d.svc.ActiveMembers(ctx)
	if err != nil {
		return err
	}
	for _, m := range members {
		if m.Provider != "codex" || m.ControllerID != x.tower.ID || m.Binding.NativeConversationID != "" {
			continue
		}
		b, e := bindPane(ctx, x.Socket(), m.Binding.PaneID)
		if e != nil || b.binding != m.Binding || b.pane.CWD != x.root {
			return controller.ErrBindingChanged
		}
		code, e := x.d.svc.IssuePairing(ctx, x.tower.ID, m.Ref)
		if e != nil {
			return e
		}
		if !x.tryAutoPairCodex(ctx, x.tower.ID, m.Ref, b, code) {
			return errors.New("Codex의 확인 창을 처리하고 입력란을 비운 뒤 다시 연결하세요")
		}
	}
	return nil
}
