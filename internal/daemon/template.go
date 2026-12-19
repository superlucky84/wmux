package daemon

import (
	"context"
	"fmt"
	"strings"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/templates"
)

type templateListParams struct {
	ProjectDir string `json:"project_dir,omitempty"`
}

type templateGetParams struct {
	Name       string `json:"name"`
	ProjectDir string `json:"project_dir,omitempty"`
}

type templateRunParams struct {
	towerParams
	Name        string            `json:"name"`
	ProjectDir  string            `json:"project_dir,omitempty"`
	DefaultRoot string            `json:"default_root,omitempty"`
	TmuxSocket  string            `json:"tmux_socket,omitempty"`
	Vars        map[string]string `json:"vars,omitempty"`
	DryRun      bool              `json:"dry_run,omitempty"`
}

type templateLaunchedSession struct {
	Alias       string `json:"alias"`
	Provider    string `json:"provider"`
	Role        string `json:"role,omitempty"`
	SessionID   string `json:"session_id"`
	Epoch       int    `json:"epoch"`
	PairingCode string `json:"pairing_code,omitempty"`
}

type templateLaunchResult struct {
	ToLaunch []templates.SessionSpec   `json:"to_launch,omitempty"`
	Launched []templateLaunchedSession `json:"launched,omitempty"`
	Skipped  []string                  `json:"skipped,omitempty"`
	Failed   []string                  `json:"failed,omitempty"`
}

func (h *handler) findTower(ctx context.Context, towerID string) (controller.TowerSummary, error) {
	towers, err := h.d.svc.Towers(ctx)
	if err != nil {
		return controller.TowerSummary{}, err
	}
	for _, tw := range towers {
		if tw.ID == towerID {
			return tw, nil
		}
	}
	return controller.TowerSummary{}, fmt.Errorf("%w: controller %q", controller.ErrNotFound, towerID)
}

func inferTowerProjectDir(tw controller.TowerSummary, explicit string) string {
	if p := strings.TrimSpace(explicit); p != "" {
		return p
	}
	for _, s := range tw.Sessions {
		if s.Epoch > 0 && strings.TrimSpace(s.ProjectRoot) != "" {
			return s.ProjectRoot
		}
	}
	return ""
}

func (h *handler) templatePropose(ctx context.Context, p templateRunParams) (*controller.Proposal, error) {
	tw, err := h.findTower(ctx, p.ControllerID)
	if err != nil {
		return nil, err
	}
	projDir := inferTowerProjectDir(tw, p.ProjectDir)
	tmpl, err := templates.Get(h.d.Home, projDir, p.Name)
	if err != nil {
		return nil, err
	}
	plan, err := templates.BuildPlan(tmpl, p.Vars, tw.Sessions)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", controller.ErrInvalid, err)
	}
	outcome, err := h.d.svc.Propose(ctx, p.ControllerID, plan)
	if err != nil {
		return nil, err
	}
	if len(outcome.Problems) > 0 {
		return nil, fmt.Errorf("%w: %s", controller.ErrInvalid, strings.Join(outcome.Problems, "; "))
	}
	if outcome.Proposal == nil {
		return nil, fmt.Errorf("%w: 프리셋 %q에서 실행 가능한 제안을 만들지 못했습니다", controller.ErrInvalid, tmpl.Name)
	}
	_, _ = h.d.svc.AddMainMessage(ctx, p.ControllerID, "main", plan.Reply, outcome.Proposal.ID)
	return outcome.Proposal, nil
}

func (h *handler) templateLaunchSessions(ctx context.Context, p templateRunParams) (templateLaunchResult, error) {
	tw, err := h.findTower(ctx, p.ControllerID)
	if err != nil {
		return templateLaunchResult{}, err
	}
	projDir := inferTowerProjectDir(tw, p.ProjectDir)
	tmpl, err := templates.Get(h.d.Home, projDir, p.Name)
	if err != nil {
		return templateLaunchResult{}, err
	}
	if len(tmpl.Sessions) == 0 {
		return templateLaunchResult{}, nil
	}
	defaultRoot := strings.TrimSpace(p.DefaultRoot)
	if defaultRoot == "" {
		defaultRoot = projDir
	}
	toLaunch, skipped, err := templates.ResolveSessions(tmpl, p.Vars, tw.Sessions, defaultRoot)
	if err != nil {
		return templateLaunchResult{}, fmt.Errorf("%w: %v", controller.ErrInvalid, err)
	}
	if p.DryRun {
		return templateLaunchResult{ToLaunch: toLaunch, Skipped: skipped}, nil
	}
	res := templateLaunchResult{Skipped: skipped}
	for _, spec := range toLaunch {
		attached, launchErr := h.launch(ctx, launchParams{
			ControllerID: p.ControllerID,
			Provider:     spec.Provider,
			ProjectRoot:  spec.ProjectRoot,
			Alias:        spec.Alias,
			TmuxSocket:   p.TmuxSocket,
			Placement:    spec.Placement,
		})
		if launchErr != nil {
			res.Failed = append(res.Failed, fmt.Sprintf("%s(%s): %v", spec.Alias, spec.Provider, launchErr))
			continue
		}
		appliedRole := ""
		if spec.Role != "" {
			_, normRole, roleErr := h.d.svc.SetSessionRole(ctx, p.ControllerID, attached.SessionID, spec.Role)
			if roleErr != nil {
				res.Failed = append(res.Failed, fmt.Sprintf("%s 역할 설정 실패: %v", spec.Alias, roleErr))
			} else {
				appliedRole = normRole
			}
		}
		res.Launched = append(res.Launched, templateLaunchedSession{
			Alias:       spec.Alias,
			Provider:    spec.Provider,
			Role:        appliedRole,
			SessionID:   attached.SessionID,
			Epoch:       attached.Epoch,
			PairingCode: attached.PairingCode,
		})
	}
	return res, nil
}
