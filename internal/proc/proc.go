// Package proc reads the process table (PID, parent, start time, executable) without touching any process. Start
// times make a PID comparison safe against reuse.
package proc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Process is one row of the process table.
type Process struct {
	PID     int    `json:"pid"`
	PPID    int    `json:"ppid"`
	Started string `json:"started"` // ps lstart in the C locale; compared for equality and parsed by StartTime
	Exe     string `json:"exe"`     // ps comm: the executable path or name
}

// Name is the executable base name.
func (p Process) Name() string { return filepath.Base(strings.TrimPrefix(p.Exe, "-")) }

// StartTime parses the C-locale ps lstart timestamp in the local timezone.
// Returns the zero time and false when Started is empty or synthetic (e.g. in tests).
func (p Process) StartTime() (time.Time, bool) {
	if p.Started == "" {
		return time.Time{}, false
	}
	// Normalize multiple spaces (e.g. single-digit day "Dec  5") for time.ANSIC.
	fields := strings.Fields(p.Started)
	if len(fields) != 5 {
		return time.Time{}, false
	}
	if len(fields[2]) == 1 {
		fields[2] = " " + fields[2]
	}
	t, err := time.ParseInLocation(time.ANSIC, strings.Join(fields, " "), time.Local)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// Table is a snapshot of the process table.
type Table map[int]Process

// Snapshot reads every process with ps.
func Snapshot(ctx context.Context) (Table, error) {
	cmd := exec.CommandContext(ctx, "ps", "-axww", "-o", "pid=,ppid=,lstart=,comm=")
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	return Parse(string(out))
}

// Parse reads `ps -o pid=,ppid=,lstart=,comm=` output. lstart is five words in the C locale.
func Parse(out string) (Table, error) {
	table := Table{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) < 8 {
			return nil, fmt.Errorf("unexpected ps line %q", line)
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("unexpected ps line %q", line)
		}
		// comm may contain spaces (for example "Application Support"): keep the rest of the line after lstart.
		rest := line
		for i := 0; i < 7; i++ {
			rest = strings.TrimLeft(rest, " \t")
			rest = rest[strings.IndexAny(rest+" ", " \t"):]
		}
		table[pid] = Process{PID: pid, PPID: ppid, Started: strings.Join(fields[2:7], " "), Exe: strings.TrimSpace(rest)}
	}
	return table, nil
}

// Ancestors returns the parent chain of pid, nearest first, ending before PID 1 or a missing parent.
func (t Table) Ancestors(pid int) []Process {
	var chain []Process
	seen := map[int]bool{}
	for p, ok := t[pid]; ok && p.PPID > 1 && !seen[p.PPID]; p, ok = t[p.PPID] {
		seen[p.PPID] = true
		parent, found := t[p.PPID]
		if !found {
			break
		}
		chain = append(chain, parent)
	}
	return chain
}

// Descendants returns every process below pid, breadth first.
func (t Table) Descendants(pid int) []Process {
	children := map[int][]Process{}
	for _, p := range t {
		children[p.PPID] = append(children[p.PPID], p)
	}
	var out []Process
	queue := []int{pid}
	seen := map[int]bool{pid: true}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		for _, child := range children[next] {
			if !seen[child.PID] {
				seen[child.PID] = true
				out = append(out, child)
				queue = append(queue, child.PID)
			}
		}
	}
	return out
}

// IsDescendant reports whether pid runs below ancestor (with the ancestor's start time unchanged).
func (t Table) IsDescendant(pid int, ancestor Process) bool {
	for _, p := range t.Ancestors(pid) {
		if p.PID == ancestor.PID {
			return p.Started == ancestor.Started
		}
	}
	return false
}

// Started reads one process's start time, or "" when it is gone or could not be read. Decisions that act on a
// process being gone use StartTime, which tells the two apart.
func Started(ctx context.Context, pid int) string {
	started, _, _ := StartTime(ctx, pid)
	return started
}

// StartTime reads one process's start time. found is false with a nil error only when ps ran and reported no such
// process. An error means ps itself did not answer (for example a failed fork, or the context ending), which says
// nothing about the process: it must not be taken as "gone".
func StartTime(ctx context.Context, pid int) (started string, found bool, err error) {
	cmd := exec.CommandContext(ctx, "ps", "-p", strconv.Itoa(pid), "-o", "lstart=")
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	out, err := cmd.Output()
	started = strings.Join(strings.Fields(string(out)), " ")
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return "", false, fmt.Errorf("read start time of %d: %w", pid, ctx.Err())
	case err == nil && started != "":
		return started, true, nil
	case (err == nil || errors.As(err, &exit) && exit.ExitCode() == 1) && started == "":
		return "", false, nil
	case err == nil:
		return "", false, fmt.Errorf("read start time of %d: unexpected output", pid)
	default:
		return "", false, fmt.Errorf("read start time of %d: %w", pid, err)
	}
}
