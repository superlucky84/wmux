package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
)

const relayHelp = `  relay status [--tower ID] [--json]
                       관제탑 자동 릴레이·자동 승격 설정과 최근 이력 확인
  relay on [--tower ID] [--threshold 5] [--order A,B] [--auto-promote] [--auto-launch codex,claude]
                       토큰 한도 소진 자동 릴레이 켜기
  relay off [--tower ID]
                       자동 릴레이 끄기
  relay config [--tower ID] [--threshold N] [--drain-timeout S] [--order A,B] [--max-hops N] [--max-duration M] [--max-failures N] [--auto-promote on|off] [--auto-promote-after S] [--auto-launch on|off] [--launch-providers codex,claude]
                       자동 릴레이·자동 승격·회로 차단기 세부 설정
  relay reset [--tower ID]
                       회로 차단기 정지 상태 해제`

func resolveRelayTower(client *transport.Client, towerFlag string) (string, error) {
	if id := strings.TrimSpace(towerFlag); id != "" {
		return id, nil
	}
	var towers []controller.TowerSummary
	if err := callDaemon(client, "tower.list", struct{}{}, &towers); err != nil {
		return "", err
	}
	if len(towers) == 1 {
		return towers[0].ID, nil
	}
	if len(towers) == 0 {
		return "", errors.New("열려 있는 관제탑이 없습니다")
	}
	return "", errors.New("관제탑이 여러 개입니다. --tower ID를 지정해 주세요")
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func runRelay(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		_, err := fmt.Fprintln(out, "사용법:\n"+relayHelp)
		return err
	}
	sub := args[0]
	home, err := store.DefaultHome()
	if err != nil {
		return err
	}
	client, err := connect(home)
	if err != nil {
		return err
	}
	defer client.Close()

	switch sub {
	case "status":
		fs := flag.NewFlagSet("relay status", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		tower := fs.String("tower", "", "관제탑 ID")
		asJSON := fs.Bool("json", false, "JSON 출력")
		limit := fs.Int("limit", 10, "최근 이력 개수")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return errors.New("사용법: wmux relay status [--tower ID] [--json]")
		}
		cid, err := resolveRelayTower(client, *tower)
		if err != nil {
			return err
		}
		var st controller.RelayStatus
		if err := callDaemon(client, "relay.status", map[string]any{"controller_id": cid, "limit": *limit}, &st); err != nil {
			return err
		}
		if *asJSON {
			return writeJSON(out, st)
		}
		return printRelayStatus(out, st)

	case "on":
		fs := flag.NewFlagSet("relay on", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		tower := fs.String("tower", "", "관제탑 ID")
		asJSON := fs.Bool("json", false, "JSON 출력")
		threshold := fs.Int("threshold", 0, "선제 인계 임계값(%, 1~30)")
		order := fs.String("order", "", "릴레이 후보 순서 (쉼표 구분 별칭)")
		autoPromote := fs.Bool("auto-promote", false, "승인 인계 자동 승격 함께 켜기")
		autoLaunch := fs.String("auto-launch", "", "후보 없을 때 자동 기동할 서비스 (쉼표 구분)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return errors.New("사용법: wmux relay on [--tower ID] [--threshold N] [--order A,B] [--auto-promote] [--auto-launch codex,claude] [--json]")
		}
		visited := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { visited[f.Name] = true })
		cid, err := resolveRelayTower(client, *tower)
		if err != nil {
			return err
		}
		params := map[string]any{
			"controller_id": cid,
			"auto_relay":    true,
		}
		if visited["threshold"] {
			params["threshold_pct"] = *threshold
		}
		if visited["order"] {
			params["order"] = splitCSV(*order)
		}
		if visited["auto-promote"] {
			params["auto_promote"] = *autoPromote
		}
		if visited["auto-launch"] {
			providers := splitCSV(*autoLaunch)
			if len(providers) == 0 {
				return errors.New("--auto-launch에는 하나 이상의 서비스를 지정해 주세요 (예: codex,claude)")
			}
			params["auto_launch"] = true
			params["launch_providers"] = providers
		}
		var cfg controller.RelayConfig
		if err := callDaemon(client, "relay.config", params, &cfg); err != nil {
			return err
		}
		if *asJSON {
			return writeJSON(out, cfg)
		}
		_, err = fmt.Fprintf(out, "자동 릴레이를 켰습니다 (임계값 %d%% · 최대 %d회 · 유예 %d초).\n", cfg.ThresholdPct, cfg.MaxHops, cfg.DrainTimeoutSec)
		return err

	case "off":
		fs := flag.NewFlagSet("relay off", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		tower := fs.String("tower", "", "관제탑 ID")
		asJSON := fs.Bool("json", false, "JSON 출력")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return errors.New("사용법: wmux relay off [--tower ID] [--json]")
		}
		cid, err := resolveRelayTower(client, *tower)
		if err != nil {
			return err
		}
		var cfg controller.RelayConfig
		if err := callDaemon(client, "relay.config", map[string]any{
			"controller_id": cid,
			"auto_relay":    false,
		}, &cfg); err != nil {
			return err
		}
		if *asJSON {
			return writeJSON(out, cfg)
		}
		_, err = fmt.Fprintln(out, "자동 릴레이를 껐습니다.")
		return err

	case "config":
		fs := flag.NewFlagSet("relay config", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		tower := fs.String("tower", "", "관제탑 ID")
		asJSON := fs.Bool("json", false, "JSON 출력")
		threshold := fs.Int("threshold", 0, "선제 인계 임계값(%, 1~30)")
		drainTimeout := fs.Int("drain-timeout", 0, "정리 유예 시간(초, 10~300)")
		order := fs.String("order", "", "릴레이 후보 순서 (쉼표 구분, 빈 값이면 자동)")
		maxHops := fs.Int("max-hops", 0, "최대 릴레이 횟수(1~20)")
		maxDuration := fs.Int("max-duration", 0, "최대 릴레이 시간(분, 10~1440)")
		maxFailures := fs.Int("max-failures", 0, "최대 연속 실패 횟수(1~10)")
		autoPromote := fs.String("auto-promote", "", "자동 인계 승격 (on|off)")
		autoPromoteAfter := fs.Int("auto-promote-after", 0, "자동 승격 유휴 대기 시간(초, 5~3600)")
		autoLaunch := fs.String("auto-launch", "", "후보 부재 시 자동 기동 (on|off)")
		launchProviders := fs.String("launch-providers", "", "자동 기동 서비스 목록 (쉼표 구분)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return errors.New("사용법: wmux relay config [--tower ID] [옵션]")
		}
		visited := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { visited[f.Name] = true })
		cid, err := resolveRelayTower(client, *tower)
		if err != nil {
			return err
		}
		params := map[string]any{"controller_id": cid}
		if visited["threshold"] {
			params["threshold_pct"] = *threshold
		}
		if visited["drain-timeout"] {
			params["drain_timeout_sec"] = *drainTimeout
		}
		if visited["order"] {
			params["order"] = splitCSV(*order)
		}
		if visited["max-hops"] {
			params["max_hops"] = *maxHops
		}
		if visited["max-duration"] {
			params["max_duration_min"] = *maxDuration
		}
		if visited["max-failures"] {
			params["max_failures"] = *maxFailures
		}
		if visited["auto-promote"] {
			switch strings.ToLower(strings.TrimSpace(*autoPromote)) {
			case "on", "true":
				params["auto_promote"] = true
			case "off", "false":
				params["auto_promote"] = false
			default:
				return errors.New("--auto-promote는 on 또는 off여야 합니다")
			}
		}
		if visited["auto-promote-after"] {
			params["auto_promote_after_sec"] = *autoPromoteAfter
		}
		if visited["auto-launch"] {
			switch strings.ToLower(strings.TrimSpace(*autoLaunch)) {
			case "on", "true":
				params["auto_launch"] = true
			case "off", "false":
				params["auto_launch"] = false
			default:
				return errors.New("--auto-launch는 on 또는 off여야 합니다")
			}
		}
		if visited["launch-providers"] {
			params["launch_providers"] = splitCSV(*launchProviders)
		}
		var cfg controller.RelayConfig
		if err := callDaemon(client, "relay.config", params, &cfg); err != nil {
			return err
		}
		if *asJSON {
			return writeJSON(out, cfg)
		}
		_, err = fmt.Fprintf(out, "릴레이 설정을 저장했습니다 (릴레이 %s · 임계값 %d%% · 자동 승격 %s %d초 · 최대 %d회/%d분/%d실패).\n",
			onOffLabel(cfg.AutoRelay), cfg.ThresholdPct, onOffLabel(cfg.AutoPromote), cfg.AutoPromoteAfterSec,
			cfg.MaxHops, cfg.MaxDurationMin, cfg.MaxFailures)
		return err

	case "reset":
		fs := flag.NewFlagSet("relay reset", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		tower := fs.String("tower", "", "관제탑 ID")
		asJSON := fs.Bool("json", false, "JSON 출력")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return errors.New("사용법: wmux relay reset [--tower ID] [--json]")
		}
		cid, err := resolveRelayTower(client, *tower)
		if err != nil {
			return err
		}
		var res map[string]any
		if err := callDaemon(client, "relay.reset", map[string]any{"controller_id": cid}, &res); err != nil {
			return err
		}
		if *asJSON {
			return writeJSON(out, res)
		}
		_, err = fmt.Fprintln(out, "자동 릴레이 정지 상태를 해제했습니다.")
		return err

	default:
		return fmt.Errorf("알 수 없는 relay 명령 %q\n%s", sub, relayHelp)
	}
}

func onOffLabel(v bool) string {
	if v {
		return "ON"
	}
	return "OFF"
}

func printRelayStatus(out io.Writer, st controller.RelayStatus) error {
	cfg := st.Config
	order := "자동 (역할 → 프로젝트 → 유휴순)"
	if len(cfg.Order) > 0 {
		order = strings.Join(cfg.Order, " → ")
	}
	launch := "OFF"
	if cfg.AutoLaunch {
		if len(cfg.LaunchProviders) > 0 {
			launch = "ON (" + strings.Join(cfg.LaunchProviders, ", ") + ")"
		} else {
			launch = "ON (서비스 미지정)"
		}
	}
	fmt.Fprintf(out, "관제탑: %s\n", st.ControllerID)
	fmt.Fprintf(out, "자동 릴레이: %s  (임계값 %d%% · 정리 유예 %d초)\n", onOffLabel(cfg.AutoRelay), cfg.ThresholdPct, cfg.DrainTimeoutSec)
	fmt.Fprintf(out, "릴레이 순서: %s\n", order)
	fmt.Fprintf(out, "자동 승격:   %s  (유휴 %d초 후)\n", onOffLabel(cfg.AutoPromote), cfg.AutoPromoteAfterSec)
	fmt.Fprintf(out, "자동 기동:   %s\n", launch)
	fmt.Fprintf(out, "회로 차단기: 최대 %d회 · %d분 · 연속 실패 %d회\n", cfg.MaxHops, cfg.MaxDurationMin, cfg.MaxFailures)
	if cfg.HaltedReason != "" {
		fmt.Fprintf(out, "상태:        ⚠ 정지됨 (%s) — wmux relay reset으로 해제\n", cfg.HaltedReason)
	} else if st.ActiveDraining > 0 {
		fmt.Fprintf(out, "상태:        정리 중 (%d건)\n", st.ActiveDraining)
	} else if st.ActiveLaunching > 0 {
		fmt.Fprintf(out, "상태:        후보 세션 기동 중 (%d건)\n", st.ActiveLaunching)
	} else {
		fmt.Fprintln(out, "상태:        정상")
	}
	if len(st.RecentRuns) > 0 {
		fmt.Fprintln(out, "\n최근 릴레이 이력:")
		for _, r := range st.RecentRuns {
			fmt.Fprintf(out, "  - [%s] %s #%d (%s) %s", r.State, r.RelayID, r.HopNumber, r.TriggerKind, r.TriggerDetail)
			if r.HaltReason != "" {
				fmt.Fprintf(out, " · 정지=%s", r.HaltReason)
			}
			fmt.Fprintln(out)
		}
	}
	return nil
}
