package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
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

// runSetup checks the environment without changing any configuration by default: the private state folder,
// tmux 3.4+, and each agent CLI's version and login state. Logging in stays in each CLI (RQ-43).
// When --apply-codex-rules is explicitly passed, missing Codex allow rules are appended safely to wmux.rules.
func runSetup(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("setup", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	asJSON := flags.Bool("json", false, "JSON 결과")
	applyCodex := flags.Bool("apply-codex-rules", false, "누락된 Codex allow 규칙을 wmux.rules에 자동 추가")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("사용법: wmux setup [--json] [--apply-codex-rules]")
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
	var rules []string
	var appliedRulesPath string
	if _, ok := versions["codex"]; ok {
		var check SetupCheck
		check, rules = codexRulesCheck(codexHome())
		if *applyCodex && len(rules) > 0 {
			p, applyErr := applyCodexRules(codexHome(), rules)
			if applyErr != nil {
				failed = true
				check = SetupCheck{"codex rules", "error", applyErr.Error()}
			} else {
				appliedRulesPath = p
				check, rules = codexRulesCheck(codexHome())
			}
		}
		checks = append(checks, check)
	}
	if *asJSON {
		if err := writeJSON(out, checks); err != nil {
			return err
		}
	} else {
		for _, c := range checks {
			fmt.Fprintf(out, "%-13s %-14s %s\n", c.Name, c.State, c.Detail)
		}
		if appliedRulesPath != "" {
			fmt.Fprintf(out, "\nCodex allow 규칙을 %s에 추가했습니다.\n", appliedRulesPath)
		} else if len(rules) > 0 {
			fmt.Fprintf(out, "\nCodex 샌드박스는 wmux 데몬 소켓을 막아 Codex 세션이 인계·보고할 때마다 승인 창이 뜹니다.\n"+
				"승인 없이 넘기려면 다음 줄을 %s에 넣거나 `wmux setup --apply-codex-rules`를 실행하세요:\n", filepath.Join(codexHome(), "rules", "wmux.rules"))
			for _, r := range rules {
				fmt.Fprintln(out, "  "+r)
			}
		}
		if appliedRulesPath == "" {
			fmt.Fprintln(out, "\n설정 파일은 바꾸지 않았습니다. 로그인은 각 CLI에서 직접 해 주세요.")
		} else {
			fmt.Fprintln(out, "\n로그인은 각 CLI에서 직접 해 주세요.")
		}
	}
	if failed {
		return fmt.Errorf("필수 조건을 만족하지 않습니다")
	}
	return nil
}

// codexAgentCommands are the wmux commands an agent runs from inside its CLI that reach the daemon socket. Codex's
// sandbox blocks the socket, so without an allow rule each one waits for an approval (measured on 0.177.4,
// 2026-12-15: with the rule the command runs outside the sandbox at once, without asking).
var codexAgentCommands = []string{"handoff", "report"}

func codexHome() string {
	if h := strings.TrimSpace(os.Getenv("CODEX_HOME")); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, ".codex")
}

// codexRulesCheck reads Codex's rule files (read only) and returns the allow rules for codexAgentCommands that are
// missing, ready to paste.
func codexRulesCheck(home string) (SetupCheck, []string) {
	var text strings.Builder
	files, _ := filepath.Glob(filepath.Join(home, "rules", "*.rules"))
	for _, f := range files {
		if data, err := os.ReadFile(f); err == nil {
			text.WriteString(strings.Join(strings.Fields(string(data)), "") + "\n")
		}
	}
	var missing []string
	for _, cmd := range codexAgentCommands {
		rule := fmt.Sprintf(`prefix_rule(pattern=["wmux", %q], decision="allow")`, cmd)
		if !strings.Contains(text.String(), strings.Join(strings.Fields(rule), "")) {
			missing = append(missing, rule)
		}
	}
	if len(missing) == 0 {
		return SetupCheck{"codex rules", "ok", "wmux handoff·report는 승인 없이 실행됩니다"}, nil
	}
	return SetupCheck{"codex rules", "missing", "wmux handoff·report마다 Codex 승인 창이 뜹니다 (아래 안내)"}, missing
}

// applyCodexRules safely appends missing wmux allow rules to <codexHome>/rules/wmux.rules (0600, symlink/FIFO-safe, no O_TRUNC).
func applyCodexRules(home string, missing []string) (string, error) {
	if len(missing) == 0 {
		return "", nil
	}
	if strings.TrimSpace(home) == "" || !filepath.IsAbs(home) {
		return "", fmt.Errorf("CODEX_HOME 또는 HOME 경로를 확인할 수 없습니다")
	}
	rulesDir := filepath.Join(home, "rules")
	if fi, err := os.Lstat(rulesDir); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return "", fmt.Errorf("rules 경로가 일반 디렉터리가 아닙니다: %s", rulesDir)
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := os.MkdirAll(rulesDir, 0o700); err != nil {
		return "", err
	}
	target := filepath.Join(rulesDir, "wmux.rules")
	if fi, err := os.Lstat(target); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("심볼릭 링크에는 규칙을 추가할 수 없습니다: %s", target)
		}
		if !fi.Mode().IsRegular() {
			return "", fmt.Errorf("일반 파일이 아닙니다: %s", target)
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	// Open once without O_TRUNC and with O_NOFOLLOW|O_NONBLOCK to avoid FIFO hangs, TOCTOU, and partial-write data loss.
	f, err := os.OpenFile(target, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("일반 파일이 아닙니다: %s", target)
	}
	if err := f.Chmod(0o600); err != nil {
		return "", err
	}
	const maxRulesBytes = 1 << 20
	existingBytes, err := io.ReadAll(io.LimitReader(f, maxRulesBytes+1))
	if err != nil {
		return "", err
	}
	if len(existingBytes) > maxRulesBytes {
		return "", fmt.Errorf("wmux.rules 파일이 너무 큽니다: %s", target)
	}
	var suffix strings.Builder
	if len(existingBytes) > 0 && existingBytes[len(existingBytes)-1] != '\n' {
		suffix.WriteByte('\n')
	}
	for _, rule := range missing {
		suffix.WriteString(rule)
		suffix.WriteByte('\n')
	}
	if _, err := f.WriteString(suffix.String()); err != nil {
		return "", err
	}
	if err := f.Sync(); err != nil {
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return target, nil
}
