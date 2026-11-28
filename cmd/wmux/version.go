package main

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
)

// Set by the release build (scripts/release.sh) with -ldflags "-X main.version=... -X main.commit=... -X main.date=...".
var (
	version = "dev"
	commit  = ""
	date    = ""
)

// SupportedEnvironment is what this build is tested for (DESIGN 5.9, DC-13).
const SupportedEnvironment = "macOS · tmux 3.4 이상 · 선택: Codex CLI, Claude Code, Antigravity CLI"

// buildInfo fills the commit and date from Go's build record when the release build did not set them.
func buildInfo() (string, string, bool) {
	c, d, modified := commit, date, false
	if c == "" {
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, s := range info.Settings {
				switch s.Key {
				case "vcs.revision":
					c = s.Value
				case "vcs.time":
					if d == "" {
						d = s.Value
					}
				case "vcs.modified":
					modified = s.Value == "true"
				}
			}
		}
	}
	if len(c) > 12 {
		c = c[:12]
	}
	return c, d, modified
}

func versionText(short bool) string {
	if short {
		return version
	}
	c, d, modified := buildInfo()
	var parts []string
	if c != "" {
		if modified {
			c += "+수정됨"
		}
		parts = append(parts, "commit "+c)
	}
	if d != "" {
		parts = append(parts, "built "+d)
	}
	parts = append(parts, runtime.Version(), runtime.GOOS+"/"+runtime.GOARCH)
	return fmt.Sprintf("wmux %s\n  %s\n  지원 환경: %s", version, strings.Join(parts, " · "), SupportedEnvironment)
}
