package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/superlucky84/wmux/internal/probe"
	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/claude"
	"github.com/superlucky84/wmux/internal/providers/codex"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/tmux"
)

// SetupCheck is one line of `wmux setup`.
type SetupCheck struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
}

// runSetup checks the environment without changing any configuration: the private state folder, tmux 3.4+, and
// each agent CLI's version and login state. Logging in stays in each CLI (RQ-43).
func runSetup(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("setup", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	asJSON := flags.Bool("json", false, "JSON 결과")
	if err := flags.Parse(args); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var checks []SetupCheck
	failed := false
	home, err := store.DefaultHome()
	if err == nil {
		var s *store.Store
		if s, err = store.Open(ctx, home); err == nil {
			s.Close()
		}
	}
	if err != nil {
		failed = true
		checks = append(checks, SetupCheck{"state folder", "error", err.Error()})
	} else {
		checks = append(checks, SetupCheck{"state folder", "ok", home})
	}
	if version, err := tmux.CheckInstalled(ctx); err != nil {
		failed = true
		checks = append(checks, SetupCheck{"tmux", "error", err.Error()})
	} else {
		checks = append(checks, SetupCheck{"tmux", "ok", version})
	}
	versions := map[string]string{}
	for _, tool := range probe.Doctor(ctx, probe.ExecRunner{}).Tools {
		if tool.Status == "available" {
			versions[tool.Name] = tool.Version
		}
	}
	logins := map[string]func() (providers.LoginState, string){
		"codex": func() (providers.LoginState, string) {
			state, detail := codex.CheckLogin(ctx, "codex")
			if state != providers.LoggedIn {
				return state, detail
			}
			if app, err := codex.StartAppServer(ctx, "codex", os.TempDir()); err == nil {
				defer app.Close()
				if usage, err := codex.ReadUsage(ctx, app); err == nil && !usage.Allowed {
					return providers.UsageLimited, codex.UsageDetail(usage)
				}
			}
			return state, detail
		},
		"claude": func() (providers.LoginState, string) { return claude.CheckLogin(ctx, "claude") },
		"agy": func() (providers.LoginState, string) {
			return providers.LoginUnknown, "Antigravity has no login status command; check it in the CLI"
		},
	}
	for _, name := range []string{"codex", "claude", "agy"} {
		version, ok := versions[name]
		if !ok {
			checks = append(checks, SetupCheck{name, string(providers.NotInstalled), "not on PATH"})
			continue
		}
		state, detail := logins[name]()
		checks = append(checks, SetupCheck{name, string(state), version + " · " + detail})
	}
	if *asJSON {
		if err := writeJSON(out, checks); err != nil {
			return err
		}
	} else {
		for _, c := range checks {
			fmt.Fprintf(out, "%-13s %-14s %s\n", c.Name, c.State, c.Detail)
		}
		fmt.Fprintln(out, "\n설정 파일은 바꾸지 않았습니다. 로그인은 각 CLI에서 직접 해 주세요.")
	}
	if failed {
		return fmt.Errorf("필수 조건을 만족하지 않습니다")
	}
	return nil
}
