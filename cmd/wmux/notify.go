package main

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/superlucky84/wmux/internal/store"
)

const notifyHelp = `  notify [status] [--json]
                       알림 설정 확인 (tmux · macOS · 사건 필터)
  notify on|off [대상...] [--json]
                       전체 알림 또는 채널(tmux·macos)·사건(waiting·response·report·error·unknown·all) 켜기·끄기
  notify reset [--json]
                       알림 설정을 기본값으로 복원`

func runNotify(args []string, out io.Writer) error {
	asJSON := false
	var pos []string
	for _, a := range args {
		switch {
		case a == "--json":
			asJSON = true
		case a == "-h" || a == "--help" || (a == "help" && len(pos) == 0):
			_, err := fmt.Fprintln(out, notifyHelp)
			return err
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("알 수 없는 옵션: %s (wmux notify help를 확인해 주세요)", a)
		default:
			pos = append(pos, a)
		}
	}
	home, err := store.DefaultHome()
	if err != nil {
		return err
	}
	action := "status"
	var targets []string
	if len(pos) > 0 {
		action = strings.ToLower(pos[0])
		targets = pos[1:]
	}
	switch action {
	case "status":
		if len(targets) > 0 {
			return fmt.Errorf("notify status는 추가 인자를 받지 않습니다")
		}
		s, stored, err := store.LoadNotifySettings(home)
		if err != nil {
			return err
		}
		if asJSON {
			return writeJSON(out, s)
		}
		printNotifySettings(out, home, s, stored)
		return nil
	case "on", "off":
		cur, _, err := store.LoadNotifySettings(home)
		if err != nil {
			return err
		}
		next, err := store.ApplyNotifyToggle(cur, action == "on", targets)
		if err != nil {
			return err
		}
		saved, err := store.SaveNotifySettings(home, next)
		if err != nil {
			return err
		}
		if asJSON {
			return writeJSON(out, saved)
		}
		printNotifySettings(out, home, saved, true)
		return nil
	case "reset":
		if len(targets) > 0 {
			return fmt.Errorf("notify reset은 추가 인자를 받지 않습니다")
		}
		saved, err := store.SaveNotifySettings(home, store.DefaultNotifySettings())
		if err != nil {
			return err
		}
		if asJSON {
			return writeJSON(out, saved)
		}
		fmt.Fprintln(out, "알림 설정을 기본값으로 복원했습니다.")
		printNotifySettings(out, home, saved, true)
		return nil
	default:
		return fmt.Errorf("알 수 없는 notify 명령: %s (status, on, off, reset 중 하나를 지정해 주세요)", action)
	}
}

func printNotifySettings(out io.Writer, home string, s store.NotifySettings, stored bool) {
	onOff := func(v bool) string {
		if v {
			return "켬"
		}
		return "끔"
	}
	fmt.Fprintf(out, "알림: %s\n", onOff(s.Enabled))
	fmt.Fprintf(out, "채널: tmux %s · macOS %s\n", onOff(s.Tmux), onOff(s.MacOS))
	parts := make([]string, 0, len(store.NotifyEventKinds))
	for _, k := range store.NotifyEventKinds {
		parts = append(parts, fmt.Sprintf("%s(%s)", k, onOff(slices.Contains(s.Events, k))))
	}
	fmt.Fprintf(out, "사건: %s\n", strings.Join(parts, " · "))
	source := "기본값 사용 중"
	if stored {
		source = "저장됨"
	}
	fmt.Fprintf(out, "설정: %s (%s)\n", store.SettingsPath(home), source)
	if !s.Enabled {
		fmt.Fprintln(out, "참고: 전체 알림이 꺼져 있습니다. 켜려면 wmux notify on 을 실행하세요.")
	} else if !s.Tmux && !s.MacOS {
		fmt.Fprintln(out, "참고: 켜진 알림 채널이 없습니다. wmux notify on tmux 또는 wmux notify on macos 로 켜세요.")
	}
}
