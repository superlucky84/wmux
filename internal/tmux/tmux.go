// Package tmux talks to one explicitly named tmux server. It reads pane metadata (IDs, process, working directory)
// but never pane contents, and it never types into a pane.
package tmux

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/superlucky84/wmux/internal/proc"
)

var (
	// ErrPaneGone reports a pane that no longer exists.
	ErrPaneGone = errors.New("pane no longer exists")
	// ErrServerChanged reports that the socket now belongs to a different server process.
	ErrServerChanged = errors.New("tmux server changed")
)

// Client addresses one server by socket path. The user's default server is never used implicitly.
type Client struct {
	Socket string
}

// SocketFromEnv returns the server socket of the current tmux client ($TMUX), if any.
func SocketFromEnv() string {
	value := os.Getenv("TMUX")
	if value == "" {
		return ""
	}
	return strings.SplitN(value, ",", 2)[0]
}

func (c Client) run(ctx context.Context, args ...string) (string, error) {
	if c.Socket == "" || !filepath.IsAbs(c.Socket) {
		return "", fmt.Errorf("tmux server socket must be an absolute path: %q", c.Socket)
	}
	// Without a UTF-8 locale, tmux 3.5a escapes the tabs that delimit metadata fields.
	cmd := exec.CommandContext(ctx, "tmux", append([]string{"-u", "-S", c.Socket}, args...)...)
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "TMUX=") && !strings.HasPrefix(v, "TMUX_PANE=") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("tmux %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// Server identifies a running tmux server: the socket file and the process serving it.
type Server struct {
	Socket  string `json:"socket"`
	Device  uint64 `json:"device"`
	Inode   uint64 `json:"inode"`
	PID     int    `json:"pid"`
	Started string `json:"started"`
	Version string `json:"version"`
}

// Key is the stable identity recorded in a binding.
func (s Server) Key() string {
	return fmt.Sprintf("%s|%d:%d|%d|%s", s.Socket, s.Device, s.Inode, s.PID, s.Started)
}

// Server reads the identity of the server on the socket.
func (c Client) Server(ctx context.Context) (Server, error) {
	out, err := c.run(ctx, "display-message", "-p", "#{pid}\t#{version}")
	if err != nil {
		return Server{}, err
	}
	fields := strings.Split(strings.TrimSpace(out), "\t")
	if len(fields) != 2 {
		return Server{}, fmt.Errorf("unexpected tmux server reply %q", out)
	}
	pid, err := strconv.Atoi(fields[0])
	if err != nil {
		return Server{}, fmt.Errorf("unexpected tmux server pid %q", fields[0])
	}
	info, err := os.Stat(c.Socket)
	if err != nil {
		return Server{}, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return Server{}, fmt.Errorf("socket identity unavailable")
	}
	started := proc.Started(ctx, pid)
	if started == "" {
		return Server{}, ErrServerChanged
	}
	// The identity uses the resolved path: on macOS /tmp is a link to /private/tmp, and $TMUX names the real path.
	real, err := filepath.EvalSymlinks(c.Socket)
	if err != nil {
		return Server{}, err
	}
	return Server{Socket: real, Device: uint64(stat.Dev), Inode: uint64(stat.Ino), PID: pid, Started: started, Version: fields[1]}, nil
}

// SameSocket reports whether two socket paths name the same file (following links such as /tmp -> /private/tmp).
func SameSocket(a, b string) bool {
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return ra == rb
}

// Pane is the minimum metadata wmux reads about a pane. It carries no screen contents.
type Pane struct {
	ID          string `json:"pane_id"`
	SessionID   string `json:"session_id"`
	SessionName string `json:"session_name,omitempty"`
	WindowID    string `json:"window_id"`
	WindowName  string `json:"window_name,omitempty"`
	PID         int    `json:"pane_pid"`
	Started     string `json:"pane_started"`
	CWD         string `json:"cwd"`
	Command     string `json:"command"`
	Dead        bool   `json:"dead"`
}

const paneFormat = "#{pane_id}\t#{session_id}\t#{window_id}\t#{pane_pid}\t#{pane_dead}\t#{pane_current_command}\t#{session_name}\t#{window_name}\t#{pane_current_path}"

func parsePane(line string) (Pane, error) {
	fields := strings.SplitN(line, "\t", 9)
	if len(fields) != 9 || !strings.HasPrefix(fields[0], "%") {
		return Pane{}, fmt.Errorf("unexpected pane line %q", line)
	}
	pid, err := strconv.Atoi(fields[3])
	if err != nil {
		return Pane{}, fmt.Errorf("unexpected pane pid %q", fields[3])
	}
	return Pane{ID: fields[0], SessionID: fields[1], WindowID: fields[2], PID: pid, Dead: fields[4] == "1",
		Command: fields[5], SessionName: fields[6], WindowName: fields[7], CWD: fields[8]}, nil
}

// Panes lists every pane of the server with start times from the process table.
func (c Client) Panes(ctx context.Context, table proc.Table) ([]Pane, error) {
	out, err := c.run(ctx, "list-panes", "-a", "-F", paneFormat)
	if err != nil {
		return nil, err
	}
	var panes []Pane
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if line == "" {
			continue
		}
		p, err := parsePane(line)
		if err != nil {
			return nil, err
		}
		p.Started = table[p.PID].Started
		panes = append(panes, p)
	}
	return panes, nil
}

// Pane reads one pane exactly by ID. A missing pane is ErrPaneGone (tmux never falls back to another pane here
// because the ID is checked in the reply).
func (c Client) Pane(ctx context.Context, id string) (Pane, error) {
	if !strings.HasPrefix(id, "%") || strings.ContainsAny(id, " \t;") {
		return Pane{}, fmt.Errorf("invalid pane id %q", id)
	}
	out, err := c.run(ctx, "display-message", "-p", "-t", id, paneFormat)
	if err != nil {
		if strings.Contains(err.Error(), "can't find pane") {
			return Pane{}, ErrPaneGone
		}
		return Pane{}, err
	}
	line := strings.TrimRight(out, "\n")
	// tmux 3.5a answers an unknown target with empty fields rather than an error.
	if strings.HasPrefix(line, "\t") || line == "" {
		return Pane{}, ErrPaneGone
	}
	p, err := parsePane(line)
	if err != nil {
		return Pane{}, err
	}
	if p.ID != id {
		return Pane{}, ErrPaneGone
	}
	p.Started = proc.Started(ctx, p.PID)
	if p.Started == "" {
		return Pane{}, ErrPaneGone
	}
	return p, nil
}

// Provider names a supported agent CLI found in a pane.
type Provider string

const (
	Codex       Provider = "codex"
	Claude      Provider = "claude"
	Antigravity Provider = "antigravity"
)

var executables = map[string]Provider{"codex": Codex, "claude": Claude, "agy": Antigravity, "antigravity": Antigravity}

// AgentProcess is the agent CLI process running in a pane.
type AgentProcess struct {
	Provider Provider     `json:"provider"`
	Process  proc.Process `json:"process"`
}

// Detect finds the agent CLI in a pane: the pane process itself or the shallowest descendant whose executable is
// a known CLI. Helper processes spawned beneath wmux (such as `codex app-server` under `wmux daemon run`) are
// ignored so wmux's own panes are never misidentified as agent sessions. Two different CLIs in one pane are
// reported as ambiguous, never guessed.
func Detect(table proc.Table, pane Pane) (AgentProcess, bool, error) {
	root, ok := table[pane.PID]
	if pane.PID <= 1 || !ok {
		return AgentProcess{}, false, fmt.Errorf("%w: pane %s process %d", ErrPaneGone, pane.ID, pane.PID)
	}
	candidates := nonWmuxSubtree(table, root)
	var found []AgentProcess
	for _, p := range candidates {
		if provider, ok := executables[p.Name()]; ok {
			found = append(found, AgentProcess{Provider: provider, Process: p})
		}
	}
	if len(found) == 0 {
		return AgentProcess{}, false, nil
	}
	for _, f := range found[1:] {
		// A CLI may run helpers of its own kind below it; another kind is ambiguous.
		if f.Provider != found[0].Provider {
			return AgentProcess{}, false, fmt.Errorf("pane %s runs more than one agent CLI", pane.ID)
		}
	}
	return found[0], true, nil
}

// nonWmuxSubtree walks root and its descendants breadth-first without descending into wmux processes.
func nonWmuxSubtree(table proc.Table, root proc.Process) []proc.Process {
	children := map[int][]proc.Process{}
	for _, p := range table {
		children[p.PPID] = append(children[p.PPID], p)
	}
	isWmux := func(name string) bool {
		return name == "wmux" || name == "wmux-tui"
	}
	if isWmux(root.Name()) {
		return nil
	}
	out := []proc.Process{root}
	queue := []int{root.PID}
	seen := map[int]bool{root.PID: true}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, ch := range children[cur] {
			if seen[ch.PID] {
				continue
			}
			seen[ch.PID] = true
			if isWmux(ch.Name()) {
				continue
			}
			out = append(out, ch)
			queue = append(queue, ch.PID)
		}
	}
	return out
}

// Run runs a tmux command on this server (for creating panes wmux owns and setting their options).
func (c Client) Run(ctx context.Context, args ...string) (string, error) { return c.run(ctx, args...) }
