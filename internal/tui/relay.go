package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/superlucky84/wmux/internal/controller"
)

type autoRelayMsg struct {
	status controller.RelayStatus
	err    error
}

type autoRelayUpdatedMsg struct {
	cfg   controller.RelayConfig
	reset bool
	err   error
}

func (t *Tower) openAutoRelay() tea.Cmd {
	t.overlay = overlayAutoRelay
	t.scroll = 0
	t.autoRelayErr = ""
	return t.loadAutoRelay()
}

func (t *Tower) loadAutoRelay() tea.Cmd {
	b, cid := t.backend, t.towerID
	return func() tea.Msg {
		var st controller.RelayStatus
		err := call(b, 10*time.Second, "relay.status", map[string]any{"controller_id": cid, "limit": 8}, &st)
		return autoRelayMsg{status: st, err: err}
	}
}

func (t *Tower) updateAutoRelay(params map[string]any) tea.Cmd {
	b, cid := t.backend, t.towerID
	params["controller_id"] = cid
	return func() tea.Msg {
		var cfg controller.RelayConfig
		err := call(b, 10*time.Second, "relay.config", params, &cfg)
		return autoRelayUpdatedMsg{cfg: cfg, err: err}
	}
}

func (t *Tower) resetAutoRelay() tea.Cmd {
	b, cid := t.backend, t.towerID
	return func() tea.Msg {
		err := call(b, 10*time.Second, "relay.reset", map[string]any{"controller_id": cid}, nil)
		return autoRelayUpdatedMsg{reset: true, err: err}
	}
}

func (t *Tower) onAutoRelay(msg autoRelayMsg) {
	if msg.err != nil {
		t.autoRelayErr = msg.err.Error()
		return
	}
	t.autoRelayErr = ""
	t.autoRelay = msg.status
	t.autoRelayLoaded = true
}

func (t *Tower) onAutoRelayUpdated(msg autoRelayUpdatedMsg) tea.Cmd {
	if msg.err != nil {
		t.autoRelayErr = msg.err.Error()
		t.setNotice("릴레이 설정 실패: "+msg.err.Error(), true)
		return nil
	}
	t.autoRelayErr = ""
	if msg.reset {
		t.setNotice("자동 릴레이 정지 상태를 해제했습니다.", false)
	} else {
		t.autoRelay.Config = msg.cfg
		t.autoRelayLoaded = true
		t.setNotice(fmt.Sprintf("릴레이 설정을 저장했습니다 (릴레이 %s · 임계값 %d%% · 자동 승격 %s).",
			onOffKorean(msg.cfg.AutoRelay), msg.cfg.ThresholdPct, onOffKorean(msg.cfg.AutoPromote)), false)
	}
	return tea.Batch(t.loadAutoRelay(), loadSnapshot(t.backend))
}

func onOffKorean(v bool) string {
	if v {
		return "ON"
	}
	return "OFF"
}

func (t *Tower) effectiveAutoRelayConfig() controller.RelayConfig {
	if t.autoRelayLoaded {
		return t.autoRelay.Config
	}
	pct := t.tower.RelayThresholdPct
	if pct <= 0 {
		pct = controller.DefaultRelayThresholdPct
	}
	return controller.RelayConfig{
		AutoRelay:           t.tower.AutoRelay,
		ThresholdPct:        pct,
		DrainTimeoutSec:     controller.DefaultRelayDrainTimeoutSec,
		MaxHops:             controller.DefaultRelayMaxHops,
		MaxDurationMin:      controller.DefaultRelayMaxDurationMin,
		MaxFailures:         controller.DefaultRelayMaxFailures,
		AutoPromote:         t.tower.AutoPromote,
		AutoPromoteAfterSec: controller.DefaultAutoPromoteAfterSec,
		HaltedReason:        t.tower.RelayHaltedReason,
	}
}

func (t *Tower) autoRelayKey(s string) tea.Cmd {
	cfg := t.effectiveAutoRelayConfig()
	switch s {
	case "esc", "q", "ㅂ":
		t.overlay = overlayNone
		return nil
	case "a", "ㅁ":
		return t.updateAutoRelay(map[string]any{"auto_relay": !cfg.AutoRelay})
	case "p", "ㅔ":
		return t.updateAutoRelay(map[string]any{"auto_promote": !cfg.AutoPromote})
	case "l", "ㅣ":
		if !t.autoRelayLoaded {
			t.setNotice("릴레이 설정을 불러오는 중입니다. 잠시 후 다시 눌러 주세요.", false)
			return t.loadAutoRelay()
		}
		return t.updateAutoRelay(map[string]any{"auto_launch": !cfg.AutoLaunch})
	case "+", "=":
		next := min(controller.MaxRelayThresholdPct, max(controller.MinRelayThresholdPct, cfg.ThresholdPct+1))
		return t.updateAutoRelay(map[string]any{"threshold_pct": next})
	case "-", "_":
		next := max(controller.MinRelayThresholdPct, cfg.ThresholdPct-1)
		return t.updateAutoRelay(map[string]any{"threshold_pct": next})
	case "r", "ㄱ":
		if cfg.HaltedReason != "" {
			return t.resetAutoRelay()
		}
		return t.loadAutoRelay()
	}
	return nil
}

const relaySlashUsage = "사용법: /relay [on [임계값%]|off|order A,B|order auto|promote [on|off]|reset]"

func (t *Tower) quickRelayCmd(args []string) tea.Cmd {
	if len(args) == 0 {
		return t.openAutoRelay()
	}
	sub := strings.ToLower(args[0])
	switch sub {
	case "on", "켬":
		if len(args) > 2 {
			t.setNotice(relaySlashUsage, true)
			return nil
		}
		params := map[string]any{"auto_relay": true}
		if len(args) == 2 {
			n, err := strconv.Atoi(strings.TrimSuffix(args[1], "%"))
			if err != nil {
				t.setNotice("임계값은 1~30 사이 정수(%)여야 합니다. "+relaySlashUsage, true)
				return nil
			}
			params["threshold_pct"] = n
		}
		return t.updateAutoRelay(params)
	case "off", "끔":
		if len(args) > 1 {
			t.setNotice(relaySlashUsage, true)
			return nil
		}
		return t.updateAutoRelay(map[string]any{"auto_relay": false})
	case "reset", "해제":
		if len(args) > 1 {
			t.setNotice(relaySlashUsage, true)
			return nil
		}
		return t.resetAutoRelay()
	case "promote", "승격":
		if len(args) > 2 {
			t.setNotice(relaySlashUsage, true)
			return nil
		}
		if len(args) == 2 {
			switch strings.ToLower(args[1]) {
			case "on", "켬":
				return t.updateAutoRelay(map[string]any{"auto_promote": true})
			case "off", "끔":
				return t.updateAutoRelay(map[string]any{"auto_promote": false})
			default:
				t.setNotice("promote 옵션은 on 또는 off여야 합니다. "+relaySlashUsage, true)
				return nil
			}
		}
		return t.updateAutoRelay(map[string]any{"auto_promote": !t.tower.AutoPromote})
	case "order", "순서":
		if len(args) != 2 {
			t.setNotice(relaySlashUsage, true)
			return nil
		}
		raw := strings.TrimSpace(args[1])
		switch strings.ToLower(raw) {
		case "auto", "clear", "자동", "초기화":
			return t.updateAutoRelay(map[string]any{"order": []string{}})
		}
		parts := strings.Split(raw, ",")
		order := make([]string, 0, len(parts))
		for _, p := range parts {
			if s := strings.TrimSpace(p); s != "" {
				order = append(order, s)
			}
		}
		if len(order) == 0 {
			t.setNotice(relaySlashUsage, true)
			return nil
		}
		return t.updateAutoRelay(map[string]any{"order": order})
	default:
		t.setNotice(relaySlashUsage, true)
		return nil
	}
}

func (t *Tower) autoRelayText() string {
	cfg := t.effectiveAutoRelayConfig()
	var lines []string
	if t.autoRelayErr != "" {
		lines = append(lines, lipgloss.NewStyle().Foreground(red).Render("오류: "+t.autoRelayErr), "")
	}
	stateLine := lipgloss.NewStyle().Foreground(green).Render("정상")
	if cfg.HaltedReason != "" {
		stateLine = lipgloss.NewStyle().Foreground(red).Bold(true).Render("⚠ 정지됨: " + cfg.HaltedReason + "  (r 키로 해제)")
	} else if t.autoRelay.ActiveDraining > 0 {
		stateLine = lipgloss.NewStyle().Foreground(gold).Render(fmt.Sprintf("선제 정리 중 (%d건)", t.autoRelay.ActiveDraining))
	} else if t.autoRelay.ActiveLaunching > 0 {
		stateLine = lipgloss.NewStyle().Foreground(cyan).Render(fmt.Sprintf("후보 기동 중 (%d건)", t.autoRelay.ActiveLaunching))
	}
	order := "자동 (역할 → 프로젝트 → 유휴순)"
	if len(cfg.Order) > 0 {
		order = strings.Join(cfg.Order, " → ")
	}
	launch := "OFF"
	if cfg.AutoLaunch {
		if len(cfg.LaunchProviders) > 0 {
			launch = "ON (" + strings.Join(cfg.LaunchProviders, ", ") + ")"
		} else {
			launch = "ON (서비스 미지정 · wmux relay config --launch-providers)"
		}
	}
	lines = append(lines,
		fmt.Sprintf("상태:        %s", stateLine),
		fmt.Sprintf("[a] 자동 릴레이: %s  ·  [+/-] 임계값: %d%%  (유예 %d초)", onOffKorean(cfg.AutoRelay), cfg.ThresholdPct, cfg.DrainTimeoutSec),
		fmt.Sprintf("[p] 자동 승격:   %s  (승인 체인 유휴 %d초 후 · 질문 대기 제외)", onOffKorean(cfg.AutoPromote), cfg.AutoPromoteAfterSec),
		fmt.Sprintf("[l] 자동 기동:   %s", launch),
		fmt.Sprintf("릴레이 순서:     %s", order),
		fmt.Sprintf("회로 차단기:     최대 %d회 · %d분 · 연속 실패 %d회", cfg.MaxHops, cfg.MaxDurationMin, cfg.MaxFailures),
	)
	if len(t.autoRelay.RecentRuns) > 0 {
		lines = append(lines, "", lipgloss.NewStyle().Foreground(muted).Render("최근 릴레이 이력"))
		for _, r := range t.autoRelay.RecentRuns {
			line := fmt.Sprintf("  [%s] #%d %s · %s", r.State, r.HopNumber, r.TriggerKind, r.TriggerDetail)
			if r.HaltReason != "" {
				line += " (" + r.HaltReason + ")"
			}
			lines = append(lines, line)
		}
	}
	lines = append(lines, "", keyHint("a", "릴레이 토글", "p", "자동승격 토글", "l", "자동기동 토글", "+/-", "임계값", "r", "새로고침/해제", "Esc", "닫기"))
	return strings.Join(lines, "\n")
}
