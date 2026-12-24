package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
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
// The --apply-…-statusline and --remove-…-statusline options change only the statusLine of that CLI's user settings.
func runSetup(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("setup", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	asJSON := flags.Bool("json", false, "JSON 결과")
	applyCodex := flags.Bool("apply-codex-rules", false, "누락된 Codex allow 규칙을 wmux.rules에 자동 추가")
	type lineOption struct {
		host          statusLineHost
		tool          string
		apply, remove *bool
	}
	lines := []lineOption{{host: claudeStatusLine, tool: "claude"}, {host: agyStatusLine, tool: "agy"}}
	for i := range lines {
		l := &lines[i]
		l.apply = flags.Bool("apply-"+l.host.command, false, l.host.name+" 상태줄에 wmux를 등록해 세션별 남은 한도 받기")
		l.remove = flags.Bool("remove-"+l.host.command, false, "등록한 상태줄 빼기")
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	both := slices.ContainsFunc(lines, func(l lineOption) bool { return *l.apply && *l.remove })
	if flags.NArg() != 0 || both {
		return fmt.Errorf("사용법: wmux setup [--json] [--apply-codex-rules] [--apply-claude-statusline|--remove-claude-statusline] [--apply-antigravity-statusline|--remove-antigravity-statusline]")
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
	var claudeRes claudeCheckResult
	if _, ok := versions["claude"]; ok {
		claudeRes = claudeRulesCheck(claudeHome())
		checks = append(checks, claudeRes.check)
	}
	var changedLines, lineHints []string
	for _, l := range lines {
		if _, ok := versions[l.tool]; !ok && !*l.remove { // turning it off works without the CLI
			if *l.apply {
				failed = true
				checks = append(checks, SetupCheck{l.host.check, "error", l.host.name + "가 설치되어 있지 않아 등록하지 않았습니다"})
			}
			continue
		}
		var message string
		var lineErr error
		if *l.apply {
			message, lineErr = l.host.apply(l.host.root(), home, l.host.registered(home))
		} else if *l.remove {
			message, lineErr = l.host.remove(l.host.root(), home)
		}
		check, hint := l.host.status()
		if lineErr != nil {
			failed = true
			check = SetupCheck{check.Name, "error", lineErr.Error()}
		}
		checks = append(checks, check)
		if message != "" {
			changedLines = append(changedLines, message)
		}
		if hint != "" {
			lineHints = append(lineHints, hint)
		}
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
		if len(claudeRes.missingAllow) > 0 || len(claudeRes.denied) > 0 || len(claudeRes.asked) > 0 {
			settingsPath := "~/.claude/settings.json"
			if ch := claudeHome(); ch != "" {
				settingsPath = filepath.Join(ch, "settings.json")
			}
			fmt.Fprintf(out, "\nClaude Code는 셸 명령 실행 시 매번 권한 승인을 물을 수 있습니다.\n")
			if len(claudeRes.denied) > 0 {
				fmt.Fprintf(out, "먼저 %s(또는 settings.local.json)의 permissions.deny에서 wmux %s 차단 규칙을 제거하세요.\n", settingsPath, strings.Join(claudeRes.denied, "·"))
			}
			if len(claudeRes.asked) > 0 {
				fmt.Fprintf(out, "먼저 %s(또는 settings.local.json)의 permissions.ask에서 wmux %s 확인 규칙을 제거하세요.\n", settingsPath, strings.Join(claudeRes.asked, "·"))
			}
			if len(claudeRes.missingAllow) > 0 {
				fmt.Fprintf(out, "승인 없이 인계·보고하려면 %s의 permissions.allow에 다음 항목을 추가하세요:\n", settingsPath)
				fmt.Fprintln(out, formatClaudeAllowSnippet(claudeRes.missingAllow))
				fmt.Fprintln(out, `  (공유 명령 wmux peers·inbox·tell도 승인 없이 쓰려면 "Bash(wmux peers:*)", "Bash(wmux inbox:*)", "Bash(wmux tell:*)"를 함께 추가하세요)`)
			}
		}
		for _, text := range append(changedLines, lineHints...) {
			fmt.Fprintln(out, "\n"+text)
		}
		if appliedRulesPath == "" && len(changedLines) == 0 {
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

// agentHandoffCommands are the wmux commands an agent runs from inside its CLI that reach the daemon socket.
// Without explicit allow rules, Codex's sandbox blocks the socket and Claude Code asks for Bash approval.
var agentHandoffCommands = []string{"handoff", "report"}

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

func claudeHome() string {
	if h := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, ".claude")
}

// readSmallRegularFile reads a regular file non-blockingly up to 1 MiB (never hangs on FIFOs/devices).
func readSmallRegularFile(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("일반 파일이 아닙니다: %s", path)
	}
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, fmt.Errorf("파일이 너무 큽니다: %s", path)
	}
	return data, nil
}

// codexRulesCheck reads Codex's rule files (read only) and returns the allow rules for codexAgentCommands that are
// missing, ready to paste.
func codexRulesCheck(home string) (SetupCheck, []string) {
	var text strings.Builder
	if strings.TrimSpace(home) != "" {
		files, _ := filepath.Glob(filepath.Join(home, "rules", "*.rules"))
		for _, f := range files {
			if data, err := readSmallRegularFile(f); err == nil {
				text.WriteString(strings.Join(strings.Fields(string(data)), "") + "\n")
			}
		}
	}
	var missing []string
	for _, cmd := range agentHandoffCommands {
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

type claudeCheckResult struct {
	check        SetupCheck
	missingAllow []string
	denied       []string
	asked        []string
}

// claudeRulesCheck reads Claude Code's user settings (settings.json and settings.local.json, read only) and
// evaluates permissions in Claude Code's deny -> ask -> allow order for `wmux handoff` and `wmux report`.
func claudeRulesCheck(home string) claudeCheckResult {
	var allowed, asked, denied []string
	var fileErrs []string
	if strings.TrimSpace(home) != "" {
		for _, name := range []string{"settings.json", "settings.local.json"} {
			p := filepath.Join(home, name)
			data, err := readSmallRegularFile(p)
			if err != nil {
				if !os.IsNotExist(err) {
					fileErrs = append(fileErrs, fmt.Sprintf("%s 읽기 실패", name))
				}
				continue
			}
			var cfg struct {
				Permissions struct {
					Allow []string `json:"allow"`
					Ask   []string `json:"ask"`
					Deny  []string `json:"deny"`
				} `json:"permissions"`
			}
			if err := json.Unmarshal(data, &cfg); err != nil {
				fileErrs = append(fileErrs, fmt.Sprintf("%s JSON 파싱 실패", name))
				continue
			}
			allowed = append(allowed, cfg.Permissions.Allow...)
			asked = append(asked, cfg.Permissions.Ask...)
			denied = append(denied, cfg.Permissions.Deny...)
		}
	}
	var res claudeCheckResult
	for _, cmd := range agentHandoffCommands {
		isDenied := false
		for _, d := range denied {
			if claudeRuleBlocks(d, cmd) {
				isDenied = true
				break
			}
		}
		if isDenied {
			res.denied = append(res.denied, cmd)
		}
		isAsked := false
		if !isDenied {
			for _, a := range asked {
				if claudeRuleBlocks(a, cmd) {
					isAsked = true
					break
				}
			}
			if isAsked {
				res.asked = append(res.asked, cmd)
			}
		}
		isAllowed := false
		for _, a := range allowed {
			if claudeAllowCovers(a, cmd) {
				isAllowed = true
				break
			}
		}
		if !isAllowed {
			res.missingAllow = append(res.missingAllow, fmt.Sprintf("Bash(wmux %s:*)", cmd))
		}
	}
	if len(res.missingAllow) == 0 && len(res.denied) == 0 && len(res.asked) == 0 {
		detail := "wmux handoff·report는 승인 없이 실행됩니다"
		if len(fileErrs) > 0 {
			detail += fmt.Sprintf(" (참고: %s)", strings.Join(fileErrs, ", "))
		}
		res.check = SetupCheck{"claude rules", "ok", detail}
		return res
	}
	var reasons []string
	if len(fileErrs) > 0 {
		reasons = append(reasons, strings.Join(fileErrs, ", "))
	}
	if len(res.denied) > 0 {
		reasons = append(reasons, fmt.Sprintf("permissions.deny가 wmux %s 실행을 차단하고 있습니다", strings.Join(res.denied, "·")))
	}
	if len(res.asked) > 0 {
		reasons = append(reasons, fmt.Sprintf("permissions.ask가 wmux %s 실행마다 승인을 요구합니다", strings.Join(res.asked, "·")))
	}
	if len(res.missingAllow) > 0 {
		reasons = append(reasons, "wmux handoff·report마다 Claude 권한 승인 창이 뜰 수 있습니다")
	}
	res.check = SetupCheck{"claude rules", "missing", strings.Join(reasons, " · ") + " (아래 안내)"}
	return res
}

// claudeAllowCovers reports strictly whether a Claude Code permissions.allow rule pre-approves `wmux <cmd> ...`.
// Literal whitespace is preserved (extra spaces or space before `:*` do not match `wmux <cmd>` at runtime).
func claudeAllowCovers(pattern, cmd string) bool {
	p := strings.TrimSpace(pattern)
	if p == "Bash" {
		return true
	}
	if !strings.HasPrefix(p, "Bash(") || !strings.HasSuffix(p, ")") {
		return false
	}
	inner := p[len("Bash(") : len(p)-1]
	if inner == "*" || inner == ":*" {
		return true
	}
	if strings.HasSuffix(inner, ":*") {
		prefix := strings.TrimSuffix(inner, ":*")
		return prefix == "wmux" || prefix == "wmux "+cmd
	}
	if strings.HasSuffix(inner, " *") {
		prefix := strings.TrimSuffix(inner, " *")
		return prefix == "wmux" || prefix == "wmux "+cmd
	}
	return false
}

// claudeRuleBlocks reports conservatively whether a Claude Code permissions.deny or permissions.ask rule can
// block or prompt on `wmux <cmd> ...`, including broader globs (`Bash(wmux*)`, `Bash(wmux <cmd>*)`) and
// narrower subcommand/flag patterns (`Bash(wmux <cmd> --for *)`).
func claudeRuleBlocks(pattern, cmd string) bool {
	if claudeAllowCovers(pattern, cmd) {
		return true
	}
	p := strings.TrimSpace(pattern)
	if !strings.HasPrefix(p, "Bash(") || !strings.HasSuffix(p, ")") {
		return false
	}
	inner := strings.TrimSpace(p[len("Bash(") : len(p)-1])
	if inner == "wmux*" || inner == "wmux "+cmd+"*" || inner == "wmux "+cmd {
		return true
	}
	return strings.HasPrefix(inner, "wmux "+cmd+" ")
}

func formatClaudeAllowSnippet(missing []string) string {
	payload := struct {
		Permissions struct {
			Allow []string `json:"allow"`
		} `json:"permissions"`
	}{}
	payload.Permissions.Allow = missing
	raw, err := json.MarshalIndent(payload, "  ", "  ")
	if err != nil {
		return ""
	}
	return "  " + string(raw)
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
