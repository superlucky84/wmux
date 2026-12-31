//go:build duo

package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/superlucky84/wmux/internal/store"
)

const (
	design     = "design"
	implement  = "implement"
	designFile = "DUO_DESIGN.md"
	developer  = "developer"
	designer   = "designer"
	reviewer   = "reviewer"
	maxText    = 128 << 10
)

type fileGrant struct {
	root, stage, path, before string
	mode                      os.FileMode
	exists                    bool
}

func validText(s string) bool {
	return len(s) <= maxText && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}
func grant(dir, stage, path string) (fileGrant, error) {
	g := fileGrant{root: dir, stage: stage, path: path, mode: 0600}
	if !filepath.IsLocal(path) || filepath.Clean(path) != path || strings.ContainsAny(path, "\r\n\t") ||
		!((stage == design && path == designFile) || (stage == implement && !strings.EqualFold(path, designFile))) {
		return g, errors.New("승인 범위를 벗어난 경로입니다")
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return g, e
	}
	defer root.Close()
	part := ""
	for _, name := range strings.Split(path, "/") {
		if strings.HasPrefix(name, ".") {
			return g, errors.New("숨김 경로는 사용할 수 없습니다")
		}
		part = filepath.Join(part, name)
		st, err := root.Lstat(part)
		if errors.Is(err, os.ErrNotExist) && part == path {
			return g, nil
		}
		if err != nil {
			return g, err
		}
		if part != path {
			if !st.IsDir() {
				return g, errors.New("실제 디렉터리만 허용합니다")
			}
			continue
		}
		if !st.Mode().IsRegular() || st.Size() > maxText {
			return g, errors.New("일반 텍스트 파일만 허용합니다 (128 KiB)")
		}
		data, err := root.ReadFile(path)
		if err != nil {
			return g, err
		}
		g.exists = true
		g.mode = st.Mode().Perm()
		g.before = string(data)
		if !validText(g.before) {
			return g, errors.New("UTF-8 텍스트만 허용합니다")
		}
	}
	return g, nil
}
func (g fileGrant) check() error {
	now, e := grant(g.root, g.stage, g.path)
	if e != nil || now != g {
		return errors.New("대상 파일 변경 · 다시 확인하세요")
	}
	return nil
}
func (g fileGrant) apply(ctx context.Context, actor, body string) error {
	if (actor != designer && !(actor == developer && g.stage == implement)) || !validText(body) || strings.TrimSpace(body) == "" {
		return errors.New("쓰기 거부")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := os.OpenRoot(g.root)
	if err != nil {
		return err
	}
	defer root.Close()
	tmp := filepath.Join(filepath.Dir(g.path), ".duo-"+rand.Text())
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, err = f.WriteString(body)
	if err == nil {
		err = f.Chmod(g.mode)
	}
	if ce := f.Close(); err == nil {
		err = ce
	}
	if err != nil {
		return err
	}
	if err = g.check(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return root.Rename(tmp, g.path)
}

// Workers never receive a writable project. Only the parent holds a fileGrant.
const profile = `(version 1)
(allow default)
(deny file-write*)
(allow file-write* (subpath (param "SCRATCH")) (literal "/dev/null"))`

func isolated(ctx context.Context, scratch string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "/usr/bin/sandbox-exec", append([]string{"-D", "SCRATCH=" + scratch, "-p", profile}, args...)...)
	cmd.Dir = scratch
	cmd.Env = append(os.Environ(), "TMPDIR="+scratch, "CODEX_SQLITE_HOME="+scratch, "CODEX_THREAD_ID=", "CODEX_SESSION_ID=", "TMUX=", "TMUX_PANE=")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	return cmd
}
func scratchDir() (string, error) {
	if runtime.GOOS != "darwin" {
		return "", errors.New("자동 작업은 macOS에서만 검증합니다")
	}
	dir, err := os.MkdirTemp("/tmp", "duo-worker-")
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(dir)
}
func probe(ctx context.Context) error {
	dir, err := scratchDir()
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	scratch := filepath.Join(dir, "scratch")
	if err = os.Mkdir(scratch, 0700); err != nil {
		return err
	}
	target := filepath.Join(dir, "blocked")
	if err = os.WriteFile(target, []byte("old"), 0600); err != nil {
		return err
	}
	err = isolated(ctx, scratch, "/bin/sh", "-c", `echo ok > allowed && ! /bin/sh -c 'echo bad > "$1"' sh "$1"`, "sh", target).Run()
	b, e := os.ReadFile(target)
	if err != nil || e != nil || string(b) != "old" {
		return fmt.Errorf("쓰기 격리 검증 실패 (%v)", err)
	}
	return nil
}

type boundedOutput struct{ strings.Builder }

func (b *boundedOutput) Write(p []byte) (int, error) {
	if b.Len()+len(p) > maxText*4 {
		return 0, io.ErrShortBuffer
	}
	return b.Builder.Write(p)
}

// The worker selects a model only. A review remains a read-only reviewer event.
func (r request) worker(mode store.EventMode) string {
	if mode == store.EventCrossReview && r.Role == reviewer {
		if r.Stage == design {
			return developer
		}
		if r.Stage == implement {
			return designer
		}
		return ""
	}
	return r.Role
}

func providerArgs(team store.EventTeam, r request) ([]string, error) {
	if err := team.Validate(); err != nil {
		return nil, err
	}
	choice := team.Designer
	switch r.worker(team.Mode()) {
	case designer:
	case developer:
		if team.Mode() == store.EventPair {
			return nil, errors.New("개발자 역할이 없는 팀입니다")
		}
		choice = team.Developer
	case reviewer:
		choice = team.Reviewer
	default:
		return nil, errors.New("unknown role")
	}
	var args []string
	switch choice.Provider {
	case "codex":
		args = []string{"codex", "exec", "--ephemeral", "--ignore-user-config", "--ignore-rules", "--no-subagents", "--sandbox", "read-only", "--skip-git-repo-check"}
	case "antigravity":
		args = []string{"agy", "--no-server", "--sandbox", "--settings", `{"toolPermission":"strict"}`, "--disable-slash-commands", "--input-format", "stream-json", "--output-format", "stream-json"}
	case "claude":
		args = []string{"claude", "-p", "--no-session-persistence", "--restricted", "--strict-mcp-config", "--permission-mode", "dontAsk", "--tools", ""}
	}
	if choice.Model != "" {
		args = append(args, "--model", choice.Model)
	}
	args = append(args, choice.EffortArgs()...)
	if choice.Provider == "codex" {
		args = append(args, "-")
	}
	return args, nil
}
func live(ctx context.Context, team store.EventTeam, r request, prompt string) (string, error) {
	if err := probe(ctx); err != nil {
		return "", err
	}
	dir, err := scratchDir()
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	args, err := providerArgs(team, r)
	if err != nil {
		return "", err
	}
	bin, err := exec.LookPath(args[0])
	if err != nil {
		return "", err
	}
	agy := args[0] == "agy"
	args[0] = bin
	cmd := isolated(ctx, dir, args...)
	if agy {
		cmd.Env = append(cmd.Env, "ANTIGRAVITY_APP_DATA_DIR="+dir, "AGY_CLI_DISABLE_AUTO_UPDATE=true", "ANTIGRAVITY_CONVERSATION_ID=")
		return runAgy(ctx, cmd, prompt)
	}
	cmd.Stdin = strings.NewReader(prompt)
	var out boundedOutput
	cmd.Stdout = &out
	if err = cmd.Run(); err != nil {
		return "", fmt.Errorf("%s 격리 실행 실패, 자동 재시도 없음: %w", r.worker(team.Mode()), err)
	}
	return out.String(), nil
}

func preflightTeam(ctx context.Context, team store.EventTeam) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return checkTeamOptions(ctx, team, true)
}

func hasOption(help, flag string) bool {
	return slices.Contains(strings.FieldsFunc(help, func(r rune) bool { return strings.ContainsRune(" \n\t\r,=[]", r) }), flag)
}

var effortList = regexp.MustCompile(`(?m)^[ \t]*--effort\b[^\n(]*(?:\n[ \t]+)?\(([a-z]+(?:[ ,|]+[a-z]+)+)\)`)

func effortAllowed(help, level string) bool {
	values := effortList.FindStringSubmatch(help)
	return values == nil || slices.Contains(strings.FieldsFunc(values[1], func(r rune) bool { return strings.ContainsRune(", |", r) }), level)
}
func checkTools(ctx context.Context) error { return checkTeam(ctx, store.EventTeam{}.Defaults()) }
func checkTeam(ctx context.Context, team store.EventTeam) error {
	return checkTeamOptions(ctx, team, false)
}
func checkTeamOptions(ctx context.Context, team store.EventTeam, interactive bool) error {
	if err := team.Validate(); err != nil {
		return err
	}
	if err := probe(ctx); err != nil {
		return err
	}
	dir, err := scratchDir()
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for _, tool := range []struct {
		name           string
		args, required []string
	}{
		{"codex", []string{"exec", "--help"}, []string{"--sandbox", "--ignore-user-config", "--ignore-rules", "--ephemeral", "--no-subagents"}},
		{"agy", []string{"--help"}, []string{"--no-server", "--sandbox", "--settings", "--disable-slash-commands", "--input-format", "--output-format", "stream-json"}},
		{"claude", []string{"--help"}, []string{"--restricted", "--tools", "--strict-mcp-config", "--no-session-persistence", "dontAsk"}},
	} {
		needed, custom := false, false
		for _, role := range team.Roles() {
			if role.Executable() == tool.name {
				needed = true
				custom = custom || role.Model != ""
				if flags := role.EffortArgs(); len(flags) > 0 {
					tool.required = append(tool.required, flags[0])
				}
			}
		}
		if !needed {
			continue
		}
		bin, e := exec.LookPath(tool.name)
		if e != nil {
			return e
		}
		// agy writes its successful --help output to stderr.
		data, e := isolated(ctx, dir, append([]string{bin}, tool.args...)...).CombinedOutput()
		if e != nil {
			return fmt.Errorf("%s 격리 시작 실패: %w", tool.name, e)
		}
		if custom {
			tool.required = append(tool.required, "--model")
		}
		for _, flag := range tool.required {
			if !strings.Contains(string(data), flag) || (flag == "--config" || flag == "--effort") && !hasOption(string(data), flag) {
				return fmt.Errorf("%s 미지원: %s", tool.name, flag)
			}
		}
		for _, role := range team.Roles() {
			if role.Executable() == tool.name && tool.name != "codex" && role.Effort != "" && !effortAllowed(string(data), role.Effort) {
				return fmt.Errorf("%s 미지원 추론 수준: %s", tool.name, role.Effort)
			}
		}
		if interactive && tool.name == "codex" {
			// Codex exec and the interactive CLI use different parsers.
			help, err := isolated(ctx, dir, bin, "--help").CombinedOutput()
			if err != nil {
				return fmt.Errorf("codex 대화형 검사 실패: %w", err)
			}
			for _, role := range team.Roles() {
				if role.Provider != "codex" {
					continue
				}
				if role.Effort != "" && !hasOption(string(help), "--config") {
					return errors.New("codex 대화형 추론 옵션 미지원")
				}
				if role.Model != "" && !hasOption(string(help), "--model") {
					return errors.New("codex 대화형 모델 옵션 미지원")
				}
			}
		}
	}
	return nil
}
