// Package claude adapts Claude Code. It reads only the PID registry entry of a joined session's own process (never
// the messaging key) and that session's transcript.
package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/superlucky84/wmux/internal/proc"
)

// ErrIdentity reports a registry entry that does not prove which conversation the process runs.
var ErrIdentity = errors.New("claude session identity not verified")

// Root returns the Claude config directory ($CLAUDE_CONFIG_DIR or ~/.claude).
func Root() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

// Identity is what the registry says about one running Claude Code process.
type Identity struct {
	SessionID     string `json:"session_id"`
	CWD           string `json:"cwd"`
	Version       string `json:"version,omitempty"`
	Status        string `json:"status,omitempty"`
	PeerProtocol  int    `json:"peer_protocol"`
	MessagingPath string `json:"messaging_path"`
}

type registryEntry struct {
	PID                 int    `json:"pid"`
	SessionID           string `json:"sessionId"`
	CWD                 string `json:"cwd"`
	Version             string `json:"version"`
	Status              string `json:"status"`
	PeerProtocol        int    `json:"peerProtocol"`
	MessagingSocketPath string `json:"messagingSocketPath"`
}

// ReadIdentity reads sessions/<pid>.json for exactly this process and checks that it belongs to it: same PID, the
// working directory of the pane, and a messaging socket this user owns and the process holds open.
func ReadIdentity(ctx context.Context, root string, agent proc.Process, cwd string) (Identity, error) {
	path := filepath.Join(root, "sessions", strconv.Itoa(agent.PID)+".json")
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: registry: %v", ErrIdentity, err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return Identity{}, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || !ok || int(stat.Uid) != os.Getuid() || info.Size() > 64*1024 {
		return Identity{}, fmt.Errorf("%w: registry file is not a small private file", ErrIdentity)
	}
	data, err := io.ReadAll(io.LimitReader(file, 64*1024+1))
	if err != nil {
		return Identity{}, err
	}
	var entry registryEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		return Identity{}, fmt.Errorf("%w: registry: %v", ErrIdentity, err)
	}
	if entry.PID != agent.PID || entry.SessionID == "" {
		return Identity{}, fmt.Errorf("%w: registry names pid %d", ErrIdentity, entry.PID)
	}
	if !sameDir(entry.CWD, cwd) {
		return Identity{}, fmt.Errorf("%w: registry cwd differs from the pane", ErrIdentity)
	}
	if entry.PeerProtocol != 1 || !filepath.IsAbs(entry.MessagingSocketPath) {
		return Identity{}, fmt.Errorf("%w: peer protocol %d not supported", ErrIdentity, entry.PeerProtocol)
	}
	socket, err := os.Lstat(entry.MessagingSocketPath)
	if err != nil || socket.Mode()&os.ModeSocket == 0 {
		return Identity{}, fmt.Errorf("%w: messaging endpoint is not a socket", ErrIdentity)
	}
	if sockStat, ok := socket.Sys().(*syscall.Stat_t); !ok || int(sockStat.Uid) != os.Getuid() {
		return Identity{}, fmt.Errorf("%w: messaging endpoint owned by another user", ErrIdentity)
	}
	if !holdsSocket(ctx, agent.PID, entry.MessagingSocketPath) {
		return Identity{}, fmt.Errorf("%w: the process does not hold its messaging endpoint", ErrIdentity)
	}
	return Identity{SessionID: entry.SessionID, CWD: entry.CWD, Version: entry.Version, Status: entry.Status,
		PeerProtocol: entry.PeerProtocol, MessagingPath: entry.MessagingSocketPath}, nil
}

func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

// holdsSocket checks with lsof that pid has the Unix socket open.
func holdsSocket(ctx context.Context, pid int, path string) bool {
	out, err := exec.CommandContext(ctx, "lsof", "-a", "-p", strconv.Itoa(pid), "-U", "-Fn").Output()
	if err != nil {
		return false
	}
	want, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if !strings.HasPrefix(line, "n") {
			continue
		}
		if got, err := filepath.EvalSymlinks(line[1:]); err == nil && got == want {
			return true
		}
	}
	return false
}
