package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/superlucky84/wmux/internal/desknotify"
	"github.com/superlucky84/wmux/internal/store"
)

const notifyHelp = `  notify [status] [--json]
                       알림 설정 확인 (tmux · macOS · 사건 필터)
  notify on|off [대상...] [--json]
                       전체 알림 또는 채널(tmux·macos)·사건(waiting·response·report·error·unknown·all) 켜기·끄기
  notify reset [--json]
                       알림 설정을 기본값으로 복원
  notify test          데스크톱 알림 한 건 보내기 (처음이면 macOS가 wmux 알림 허용을 묻습니다)`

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
	case "test":
		if len(targets) > 0 || asJSON {
			return fmt.Errorf("notify test는 추가 인자를 받지 않습니다")
		}
		return runNotifyTest(out)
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
		return fmt.Errorf("알 수 없는 notify 명령: %s (status, on, off, reset, test 중 하나를 지정해 주세요)", action)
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
	if backend, path := desknotify.Describe(); s.MacOS || backend == desknotify.BackendApp {
		fmt.Fprintf(out, "데스크톱 알림 방식: %s\n", describeBackend(backend, path))
	}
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

func describeBackend(b desknotify.Backend, path string) string {
	switch b {
	case desknotify.BackendApp:
		return "wmux 앱 (" + path + ")"
	case desknotify.BackendOSAScript:
		return "osascript (알림에 '스크립트 편집기'로 표시됩니다)"
	case desknotify.BackendNotifySend:
		return "notify-send"
	}
	return "없음"
}

// runNotifyTest posts one desktop notice and waits for the result, so the first run can answer macOS's permission
// request for wmux. It does not depend on the notification settings.
func runNotifyTest(out io.Writer) error {
	backend, path := desknotify.Describe()
	fmt.Fprintf(out, "데스크톱 알림 방식: %s\n", describeBackend(backend, path))
	if backend == desknotify.BackendApp {
		fmt.Fprintln(out, "처음이면 macOS가 wmux 알림 허용을 묻습니다. 허용을 눌러 주세요 (최대 2분 기다립니다).")
	}
	ctx, cancel := context.WithTimeout(context.Background(), desknotify.AppWait)
	defer cancel()
	_, err := desknotify.SendWait(ctx, "wmux", "알림 테스트 · 이 알림이 보이면 설정이 끝났습니다", "wmux-test")
	switch {
	case errors.Is(err, desknotify.ErrNotAllowed):
		return fmt.Errorf("macOS가 wmux 알림을 허용하지 않았습니다. 시스템 설정 → 알림 → wmux에서 알림 허용을 켜 주세요")
	case errors.Is(err, desknotify.ErrNoBackend):
		return fmt.Errorf("이 시스템에는 데스크톱 알림을 보낼 방법이 없습니다 (Linux는 notify-send 필요)")
	case err != nil:
		return err
	}
	fmt.Fprintln(out, "알림을 보냈습니다. 화면 오른쪽 위에 보이지 않으면 시스템 설정 → 알림에서 스타일과 집중 모드를 확인해 주세요.")
	return nil
}
