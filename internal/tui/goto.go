package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/tmux"
)

// ErrNoPopupKey reports that the wmux list-layer key is not installed in this tmux server.
var ErrNoPopupKey = errors.New("wmux 키가 설치되어 있지 않습니다 (wmux keys install)")

// SelectHintPath is where GoTo leaves the session the next list layer of a client should select.
func SelectHintPath(home string, clientPID int) string {
	return filepath.Join(home, "routes", "select-"+strconv.Itoa(clientPID))
}

// GoTo opens the list layer on the tmux client that shows pane, with the session selected: it presses that client's
// wmux key for it (prefix + key, `send-keys -K`). The move then runs through the guarded route of a key press when
// the user presses Enter; GoTo itself moves nothing (DESIGN 12.10, DC-48).
func GoTo(ctx context.Context, socket, pane, home, sessionID string) error {
	c := tmux.Client{Socket: socket}
	key, err := c.PopupKey(ctx)
	if err != nil {
		return err
	}
	if key == "" {
		return ErrNoPopupKey
	}
	prefix, err := c.Prefix(ctx)
	if err != nil || prefix == "" || prefix == "None" {
		return fmt.Errorf("tmux prefix 키를 읽지 못했습니다: %v", err)
	}
	viewer, err := c.ViewerOf(ctx, pane)
	if err != nil {
		return err
	}
	if viewer.Name == "" {
		return fmt.Errorf("pane %s을 보는 tmux 클라이언트를 찾지 못했습니다", pane)
	}
	if err := store.WritePrivateFile(SelectHintPath(home, viewer.PID), []byte(sessionID)); err != nil {
		return err
	}
	if err := c.PressKeys(ctx, viewer.Name, prefix, key); err != nil {
		os.Remove(SelectHintPath(home, viewer.PID))
		return fmt.Errorf("wmux 키를 대신 누르지 못했습니다(tmux 3.4 이상의 send-keys -K): %w", err)
	}
	return nil
}

// TakeSelectHint reads and removes the session a GoTo left for this client's list layer; a hint older than a
// minute is dropped (the key it pressed was not handled).
func TakeSelectHint(home string, clientPID int) string {
	path := SelectHintPath(home, clientPID)
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	defer os.Remove(path)
	if time.Since(info.ModTime()) > time.Minute {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// CurrentPane is the tmux server socket and pane of this process, from TMUX and TMUX_PANE ("" outside tmux).
func CurrentPane() (socket, pane string) {
	tmuxEnv, pane := os.Getenv("TMUX"), os.Getenv("TMUX_PANE")
	if tmuxEnv == "" || pane == "" {
		return "", ""
	}
	return strings.SplitN(tmuxEnv, ",", 2)[0], pane
}

// goTo is GoTo; tests replace it so that no key is ever pressed on a real tmux client.
var goTo = GoTo
