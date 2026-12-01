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

// JumpHintPath is where JumpTo leaves the row ID that the next key-binding
// invocation should move to directly without opening the list popup (DESIGN 11.4, DC-50).
func JumpHintPath(home string, clientPID int) string {
	return filepath.Join(home, "routes", "jump-"+strconv.Itoa(clientPID))
}

// GoTo opens the list layer on the tmux client that shows pane, with the session selected: it presses that client's
// wmux key for it (prefix + key, `send-keys -K`). The move then runs through the guarded route of a key press when
// the user presses Enter; GoTo itself moves nothing (DESIGN 12.10, DC-48).
func GoTo(ctx context.Context, socket, pane, home, sessionID string) error {
	return triggerKeyWithHint(ctx, socket, pane, func(pid int) string { return SelectHintPath(home, pid) }, sessionID)
}

// JumpTo moves the tmux client showing pane directly to a picker row through the client's installed wmux
// key binding without opening a popup unless a
// safety hold requires confirmation (DESIGN 11.4, DC-50).
func JumpTo(ctx context.Context, socket, pane, home, target string) error {
	return triggerKeyWithHint(ctx, socket, pane, func(pid int) string { return JumpHintPath(home, pid) }, jumpRowID(target))
}

func jumpRowID(target string) string {
	if target == "" || strings.HasPrefix(target, "session:") || strings.HasPrefix(target, "tower:") ||
		strings.HasPrefix(target, agentRowPrefix) {
		return target
	}
	return "session:" + target
}

func triggerKeyWithHint(ctx context.Context, socket, pane string, hintPath func(int) string, value string) error {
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
	path := hintPath(viewer.PID)
	if err := store.WritePrivateFile(path, []byte(value)); err != nil {
		return err
	}
	if err := c.PressKeys(ctx, viewer.Name, prefix, key); err != nil {
		os.Remove(path)
		return fmt.Errorf("wmux 키를 대신 누르지 못했습니다(tmux 3.4 이상의 send-keys -K): %w", err)
	}
	return nil
}

// TakeSelectHint reads and removes the session a GoTo left for this client's list layer; a hint older than a
// minute is dropped (the key it pressed was not handled).
func TakeSelectHint(home string, clientPID int) string {
	return takeHint(SelectHintPath(home, clientPID))
}

// TakeJumpHint reads and removes the direct jump target a JumpTo left for this client; a hint older than a minute
// is dropped.
func TakeJumpHint(home string, clientPID int) string {
	return takeHint(JumpHintPath(home, clientPID))
}

func takeHint(path string) string {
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

// goTo and jumpTo are GoTo and JumpTo; tests replace them so that no key is ever pressed on a real tmux client.
var (
	goTo   = GoTo
	jumpTo = JumpTo
)

type lastTowerState struct {
	TowerID string `json:"tower_id"`
}

func lastTowerPath(home string) string {
	return filepath.Join(home, "last-tower.json")
}

// SaveLastTower records the most recently entered tower ID in a private (0600) state file so
// reopening wmux ui or the picker defaults back to the user's last tower (DESIGN 11.4, DC-50).
func SaveLastTower(home, towerID string) {
	if home == "" || towerID == "" {
		return
	}
	store.WritePrivateJSON(lastTowerPath(home), lastTowerState{TowerID: towerID})
}

// LoadLastTower returns the last entered tower ID, or "" if none was recorded yet.
func LoadLastTower(home string) string {
	if home == "" {
		return ""
	}
	var st lastTowerState
	if found, err := store.ReadPrivateJSON(lastTowerPath(home), &st); err != nil || !found {
		return ""
	}
	return strings.TrimSpace(st.TowerID)
}

// ClearLastTower removes last-tower.json if it currently points at towerID.
func ClearLastTower(home, towerID string) {
	if home == "" || towerID == "" {
		return
	}
	if LoadLastTower(home) == towerID {
		os.Remove(lastTowerPath(home))
	}
}

// tagPaneTower updates @wmux_tower on the current tmux pane; tests replace it so unit tests never mutate a user's tmux pane.
var tagPaneTower = tagCurrentPaneTower

// tagCurrentPaneTower updates @wmux_tower on the current tmux pane when switching towers inside wmux ui
// so prefix+v and 1-step jump always know which tower this pane is currently showing.
func tagCurrentPaneTower(towerID string) {
	socket, pane := CurrentPane()
	if socket == "" || pane == "" || towerID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	(tmux.Client{Socket: socket}).Run(ctx, "set-option", "-p", "-t", pane, "@wmux_tower", towerID)
}
