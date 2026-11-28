package tui

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// isSubmitKey reports F5 or Ctrl+S (also when a Korean layout reports the S key as ㄴ).
func isSubmitKey(key tea.KeyPressMsg) bool {
	if key.Mod == 0 && key.Code == tea.KeyF5 {
		return true
	}
	if key.Mod != tea.ModCtrl {
		return false
	}
	if key.Code == tea.KeyEnter || key.Code == 's' || key.Code == 'S' {
		return true
	}
	if key.BaseCode != 0 {
		return key.BaseCode == 's' || key.BaseCode == 'S'
	}
	return key.Code == 'ㄴ' || key.Code == 'ᄂ'
}

// Copier writes text to the clipboards (DESIGN 11.2): the tmux buffer without OSC 52, and the macOS clipboard.
var Copier = func(ctx context.Context, text string) (string, error) {
	var done []string
	var failed []error
	if err := exec.CommandContext(ctx, "tmux", "set-buffer", "--", text).Run(); err == nil {
		done = append(done, "tmux 버퍼")
	} else {
		failed = append(failed, err)
	}
	if path, err := exec.LookPath("pbcopy"); err == nil {
		cmd := exec.CommandContext(ctx, path)
		cmd.Stdin = strings.NewReader(text)
		if err := cmd.Run(); err == nil {
			done = append(done, "macOS 클립보드")
		} else {
			failed = append(failed, err)
		}
	}
	if len(done) == 0 {
		return "", errors.Join(append(failed, errors.New("no clipboard available"))...)
	}
	return strings.Join(done, "·"), nil
}

func copyText(text string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		where, err := Copier(ctx, text)
		return doneMsg{notice: "답변을 복사했습니다(" + where + ")", err: err}
	}
}
