package tmux

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// MinMajor and MinMinor are the oldest supported tmux (DC-13: 3.4).
const (
	MinMajor = 3
	MinMinor = 4
)

var versionPattern = regexp.MustCompile(`(\d+)\.(\d+)`)

// ParseVersion reads `tmux -V` output such as "tmux 3.5a" or "tmux next-3.9".
func ParseVersion(out string) (major, minor int, err error) {
	m := versionPattern.FindStringSubmatch(out)
	if m == nil {
		return 0, 0, fmt.Errorf("unrecognized tmux version %q", strings.TrimSpace(out))
	}
	major, _ = strconv.Atoi(m[1])
	minor, _ = strconv.Atoi(m[2])
	return major, minor, nil
}

// Supported reports whether a version is at least 3.4.
func Supported(major, minor int) bool {
	return major > MinMajor || (major == MinMajor && minor >= MinMinor)
}

// CheckInstalled runs `tmux -V` and refuses a version below 3.4.
func CheckInstalled(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "tmux", "-V").Output()
	if err != nil {
		return "", fmt.Errorf("tmux not found: %w", err)
	}
	version := strings.TrimSpace(string(out))
	major, minor, err := ParseVersion(version)
	if err != nil {
		return version, err
	}
	if !Supported(major, minor) {
		return version, fmt.Errorf("%s is older than the supported tmux %d.%d", version, MinMajor, MinMinor)
	}
	return version, nil
}
