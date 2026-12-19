package tmux

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"
)

// KeyMarker identifies tmux key files and opt-in ~/.tmux.conf lines managed by wmux.
const KeyMarker = "wmux-popup"

// KeyConfig describes a popup key binding target.
type KeyConfig struct {
	Socket            string // empty means default tmux server
	Home              string // wmux state directory
	Key               string // empty means DefaultPopupKey
	Binary            string // absolute path to wmux executable
	HomeEnv           string // optional WMUX_HOME value when non-default
	AllowStaleRefresh bool   // allow refreshing a wmux binding whose binary no longer exists on disk
}

// ValidatePopupKey ensures a tmux prefix-table key name is a safe single key token without whitespace,
// control characters, tmux syntax metacharacters, or option flags.
func ValidatePopupKey(key string) error {
	if key == "" {
		return fmt.Errorf("tmux 키가 비어 있습니다")
	}
	if len(key) > 32 {
		return fmt.Errorf("tmux 키 이름이 너무 깁니다: %q", key)
	}
	if strings.HasPrefix(key, "-") {
		return fmt.Errorf("tmux 키 이름은 '-'로 시작할 수 없습니다: %q", key)
	}
	for _, r := range key {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return fmt.Errorf("tmux 키 이름에 공백이나 제어 문자를 포함할 수 없습니다: %q", key)
		}
		switch r {
		case '#', ';', '{', '}', '\'', '"', '\\', '$', '`':
			return fmt.Errorf("tmux 키 이름에 허용되지 않은 문자가 있습니다: %q", key)
		}
	}
	return nil
}

func validateSafePath(p string) error {
	if strings.TrimSpace(p) == "" {
		return fmt.Errorf("경로가 비어 있습니다")
	}
	if strings.ContainsAny(p, "\r\n\x00") {
		return fmt.Errorf("경로에 줄바꿈이나 NUL 문자를 포함할 수 없습니다")
	}
	return nil
}

// ConfigFiles returns the user's tmux config paths inspected read-only for conflicting bindings.
// Tests can set WMUX_TMUX_CONFIG_FILES (including empty) to isolate from the developer's home directory.
func ConfigFiles() []string {
	if list, ok := os.LookupEnv("WMUX_TMUX_CONFIG_FILES"); ok {
		if strings.TrimSpace(list) == "" {
			return nil
		}
		var out []string
		for _, p := range filepath.SplitList(list) {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	return []string{
		filepath.Join(home, ".tmux.conf"),
		filepath.Join(home, ".tmux.conf.local"),
		filepath.Join(home, ".config", "tmux", "tmux.conf"),
	}
}

// readRegularFileSafe reads a regular file without blocking on FIFOs/devices (bounded to 1 MiB).
// When noFollow is true, symlinks are refused as well.
func readRegularFileSafe(path string, noFollow bool) ([]byte, os.FileMode, error) {
	flags := os.O_RDONLY | syscall.O_NONBLOCK
	if noFollow {
		flags |= syscall.O_NOFOLLOW
	}
	f, err := os.OpenFile(path, flags, 0)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	if !fi.Mode().IsRegular() {
		return nil, 0, fmt.Errorf("%s는 일반 파일이 아닙니다", path)
	}
	const maxConfigBytes = 1 << 20
	data, err := io.ReadAll(io.LimitReader(f, maxConfigBytes+1))
	if err != nil {
		return nil, 0, err
	}
	if len(data) > maxConfigBytes {
		return nil, 0, fmt.Errorf("%s 파일이 너무 큽니다", path)
	}
	return data, fi.Mode().Perm(), nil
}

// FindConfigBinding searches the user's tmux config files (read-only) for a prefix-table binding of key.
func FindConfigBinding(key string) (string, string) {
	if ValidatePopupKey(key) != nil {
		return "", ""
	}
	for _, path := range ConfigFiles() {
		data, _, err := readRegularFileSafe(path, false)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			if BindsPrefixKey(line, key) {
				return path, strings.TrimSpace(line)
			}
		}
	}
	return "", ""
}

// BindsPrefixKey reads a `bind`/`bind-key` line: flags first (-T TABLE and -N NOTE take a value, -n means the root
// table), then the key. Only the prefix table counts.
func BindsPrefixKey(line, key string) bool {
	f := strings.Fields(line)
	if len(f) < 2 || (f[0] != "bind" && f[0] != "bind-key") {
		return false
	}
	table := "prefix"
	i := 1
	for i < len(f) && strings.HasPrefix(f[i], "-") && f[i] != "-" {
		fl := f[i]
		i++
		switch {
		case strings.ContainsRune(fl, 'T') && i < len(f):
			table = f[i]
			i++
		case strings.ContainsRune(fl, 'N') && i < len(f):
			if quote := f[i][0]; quote == '"' || quote == '\'' {
				for i < len(f) && !(len(f[i]) > 1 && f[i][len(f[i])-1] == quote) && f[i] != string(quote) {
					i++
				}
			}
			i++
		case strings.ContainsRune(fl, 'n'):
			table = "root"
		}
	}
	return i < len(f) && f[i] == key && table == "prefix"
}

func runTmuxCmd(ctx context.Context, socket string, args ...string) (string, error) {
	if socket != "" {
		args = append([]string{"-S", socket}, args...)
	}
	out, err := exec.CommandContext(ctx, "tmux", args...).CombinedOutput()
	return string(out), err
}

// KeyBinding returns the prefix-table line of key, read from the whole table (tmux 3.7.x's single-key listing is
// unreliable).
func KeyBinding(ctx context.Context, socket, key string) (string, error) {
	if err := ValidatePopupKey(key); err != nil {
		return "", err
	}
	out, err := runTmuxCmd(ctx, socket, "list-keys", "-T", "prefix")
	if err != nil {
		return "", fmt.Errorf("tmux 키 목록을 읽지 못했습니다: %v %s", err, strings.TrimSpace(out))
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		for i := 0; i+2 < len(f); i++ {
			if f[i] == "-T" && f[i+1] == "prefix" && f[i+2] == key {
				return line, nil
			}
		}
	}
	return "", nil
}

// OtherBindings returns all tmux bindings except prefix+key.
func OtherBindings(ctx context.Context, socket, key string) (string, error) {
	out, err := runTmuxCmd(ctx, socket, "list-keys")
	if err != nil {
		return "", err
	}
	var keep []string
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) > 3 && f[1] == "-T" && f[2] == "prefix" && f[3] == key {
			continue
		}
		keep = append(keep, line)
	}
	return strings.Join(keep, "\n"), nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// TmuxQuote wraps s in double quotes with backslash and double-quote escaped (matches `tmux list-keys` output).
func TmuxQuote(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

// tmuxConfigQuote wraps s for writing into a tmux config file, also escaping `$` so env vars are never expanded.
func tmuxConfigQuote(s string) string {
	escaped := strings.ReplaceAll(s, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	escaped = strings.ReplaceAll(escaped, `$`, `\$`)
	return `"` + escaped + `"`
}

// SourceLine formats a safe `source-file -q` directive suitable for ~/.tmux.conf (handling spaces and literal $).
func SourceLine(confPath string) string {
	if !strings.ContainsRune(confPath, '\'') {
		return "source-file -q '" + confPath + "'"
	}
	return "source-file -q " + tmuxConfigQuote(confPath)
}

// PopupConfPath returns the managed tmux-keys.conf path inside wmux's state folder.
func PopupConfPath(home string) string {
	return filepath.Join(home, "tmux-keys.conf")
}

// PopupRunCommand builds the run-shell command invoked by the wmux popup key binding.
func PopupRunCommand(binary, homeEnv string) string {
	env := ""
	if homeEnv != "" {
		env = "WMUX_HOME=" + shellQuote(homeEnv) + " "
	}
	return env + shellQuote(binary) + " popup --socket '#{socket_path}' --client '#{client_name}' --caller-pid '#{client_pid}' --pane '#{pane_id}'"
}

// PopupBindingRuns reports whether a list-keys binding line invokes exactly runCmd.
func PopupBindingRuns(binding, runCmd string) bool {
	return strings.Contains(binding, "run-shell "+TmuxQuote(runCmd))
}

// PopupConfContent builds and validates the contents of tmux-keys.conf.
func PopupConfContent(key, home, binary, homeEnv string) (string, error) {
	if err := ValidatePopupKey(key); err != nil {
		return "", err
	}
	if err := validateSafePath(home); err != nil {
		return "", err
	}
	if err := validateSafePath(binary); err != nil {
		return "", err
	}
	if homeEnv != "" {
		if err := validateSafePath(homeEnv); err != nil {
			return "", err
		}
	}
	runCmd := PopupRunCommand(binary, homeEnv)
	route := filepath.Join(home, "routes", "route-#{client_pid}.conf")
	return "# " + KeyMarker + ": written by wmux keys install\nbind-key -T prefix " + key + " {\n run-shell " + tmuxConfigQuote(runCmd) +
		"\n source-file -q -F " + tmuxConfigQuote(route) + "\n}\n", nil
}

// EnsureAutoPopupKey safely installs wmux's popup key on a running tmux server when the key is unbound
// (or points to a deleted wmux binary when AllowStaleRefresh is true) and does not conflict with the user's
// tmux config files. It never edits ~/.tmux.conf and never overwrites non-wmux bindings.
func EnsureAutoPopupKey(ctx context.Context, cfg KeyConfig) (bool, error) {
	if strings.TrimSpace(cfg.Home) == "" || strings.TrimSpace(cfg.Binary) == "" {
		return false, nil
	}
	key := strings.TrimSpace(cfg.Key)
	if key == "" {
		key = DefaultPopupKey
	}
	if err := ValidatePopupKey(key); err != nil {
		return false, err
	}
	if err := validateSafePath(cfg.Home); err != nil {
		return false, err
	}
	if err := validateSafePath(cfg.Binary); err != nil {
		return false, err
	}
	if cfg.HomeEnv != "" {
		if err := validateSafePath(cfg.HomeEnv); err != nil {
			return false, err
		}
	}
	current, err := KeyBinding(ctx, cfg.Socket, key)
	if err != nil {
		// No running tmux server on this socket (or tmux unavailable): silently skip.
		return false, nil
	}
	if file, _ := FindConfigBinding(key); file != "" {
		return false, nil
	}
	runCmd := PopupRunCommand(cfg.Binary, cfg.HomeEnv)
	if current != "" {
		if !IsPopupBinding(current) {
			return false, nil
		}
		if PopupBindingRuns(current, runCmd) {
			return false, nil
		}
		if !cfg.AllowStaleRefresh || !boundBinaryMissing(current) {
			return false, nil
		}
	}
	content, err := PopupConfContent(key, cfg.Home, cfg.Binary, cfg.HomeEnv)
	if err != nil {
		return false, err
	}
	confPath := PopupConfPath(cfg.Home)
	if err := writePrivateFileAtomic(confPath, []byte(content), 0o600); err != nil {
		return false, err
	}
	if out, err := runTmuxCmd(ctx, cfg.Socket, "source-file", confPath); err != nil {
		return false, fmt.Errorf("source-file: %v %s", err, strings.TrimSpace(out))
	}
	after, err := KeyBinding(ctx, cfg.Socket, key)
	if err != nil || !IsPopupBinding(after) {
		return false, nil
	}
	return true, nil
}

// boundBinaryMissing checks whether the wmux executable path referenced in an existing wmux popup binding
// no longer exists on disk (e.g. after a Homebrew upgrade & cleanup).
func boundBinaryMissing(binding string) bool {
	idx := strings.Index(binding, " popup --socket")
	if idx <= 0 {
		return false
	}
	prefix := strings.TrimSpace(binding[:idx])
	if strings.HasSuffix(prefix, "'") {
		start := strings.LastIndex(prefix[:len(prefix)-1], "'")
		if start < 0 {
			return false
		}
		bin := prefix[start+1 : len(prefix)-1]
		if bin == "" || !filepath.IsAbs(bin) {
			return false
		}
		_, err := os.Stat(bin)
		return os.IsNotExist(err)
	}
	fields := strings.Fields(prefix)
	if len(fields) == 0 {
		return false
	}
	bin := strings.Trim(fields[len(fields)-1], `"'`)
	if bin == "" || !filepath.IsAbs(bin) {
		return false
	}
	_, err := os.Stat(bin)
	return os.IsNotExist(err)
}

// writePrivateFileAtomic writes data atomically via a same-directory temporary file + rename, refusing
// symlink parent/target and non-regular files so concurrent readers never observe partial content.
func writePrivateFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if fi, err := os.Lstat(dir); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return fmt.Errorf("경로가 일반 디렉터리가 아닙니다: %s", dir)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("심볼릭 링크에는 쓸 수 없습니다: %s", path)
		}
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("일반 파일이 아닙니다: %s", path)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// Re-check target right before rename so a concurrent symlink/non-regular swap is refused.
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("심볼릭 링크에는 쓸 수 없습니다: %s", path)
		}
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("일반 파일이 아닙니다: %s", path)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func isManagedSourceLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimmed, "source-file ") &&
		strings.Contains(trimmed, "tmux-keys.conf") &&
		strings.Contains(trimmed, "# "+KeyMarker)
}

func persistTargetConfigFile() (string, error) {
	if list, ok := os.LookupEnv("WMUX_TMUX_CONFIG_FILES"); ok {
		for _, p := range filepath.SplitList(list) {
			if p = strings.TrimSpace(p); p != "" {
				return p, nil
			}
		}
		return "", fmt.Errorf("WMUX_TMUX_CONFIG_FILES가 비어 있어 영구 저장할 tmux 설정 파일을 찾을 수 없습니다")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", fmt.Errorf("홈 디렉터리를 찾지 못했습니다")
	}
	primary := filepath.Join(home, ".tmux.conf")
	xdg := filepath.Join(home, ".config", "tmux", "tmux.conf")
	// Prefer a regular config file that already contains our managed marker line (non-blocking safe read).
	for _, cand := range []string{primary, xdg} {
		if data, _, err := readRegularFileSafe(cand, true); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if isManagedSourceLine(line) {
					return cand, nil
				}
			}
		}
	}
	for _, cand := range []string{primary, xdg} {
		if _, err := os.Lstat(cand); err == nil {
			return cand, nil
		}
	}
	return primary, nil
}

// PersistConfigLine idempotently adds or updates wmux's marked `source-file -q` line in the user's tmux config
// (opt-in via `wmux keys install --persist`). It refuses symlinks, FIFOs, and non-regular files to protect dotfiles.
func PersistConfigLine(confPath string) (targetPath string, changed bool, err error) {
	if err := validateSafePath(confPath); err != nil {
		return "", false, err
	}
	targetPath, err = persistTargetConfigFile()
	if err != nil {
		return "", false, err
	}
	desired := SourceLine(confPath) + " # " + KeyMarker
	perm := os.FileMode(0o600)
	var existing string
	if fi, statErr := os.Lstat(targetPath); statErr == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return targetPath, false, fmt.Errorf("%s가 심볼릭 링크입니다. 원본 dotfiles에 다음 한 줄을 직접 추가해 주세요:\n  %s", targetPath, SourceLine(confPath))
		}
		if !fi.Mode().IsRegular() {
			return targetPath, false, fmt.Errorf("%s는 일반 파일이 아닙니다", targetPath)
		}
		raw, filePerm, readErr := readRegularFileSafe(targetPath, true)
		if readErr != nil {
			return targetPath, false, readErr
		}
		perm = filePerm
		existing = string(raw)
	} else if !os.IsNotExist(statErr) {
		return targetPath, false, statErr
	}

	lines := strings.Split(existing, "\n")
	replaced := false
	alreadyExact := false
	var outLines []string
	for _, line := range lines {
		if isManagedSourceLine(line) {
			if !replaced {
				if strings.TrimSpace(line) == desired {
					alreadyExact = true
				}
				outLines = append(outLines, desired)
				replaced = true
			}
			continue
		}
		outLines = append(outLines, line)
	}
	var updated string
	if replaced {
		updated = strings.Join(outLines, "\n")
		if alreadyExact && updated == existing {
			return targetPath, false, nil
		}
	} else {
		if existing == "" {
			updated = desired + "\n"
		} else if strings.HasSuffix(existing, "\n") {
			updated = existing + desired + "\n"
		} else {
			updated = existing + "\n" + desired + "\n"
		}
	}
	if err := writePrivateFileAtomic(targetPath, []byte(updated), perm); err != nil {
		return targetPath, false, err
	}
	return targetPath, true, nil
}

// RemovePersistedConfigLines removes any `# wmux-popup` managed `source-file` lines from regular tmux config files.
func RemovePersistedConfigLines() (cleaned []string, errs []error) {
	for _, path := range ConfigFiles() {
		fi, err := os.Lstat(path)
		if err != nil {
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			continue
		}
		raw, perm, err := readRegularFileSafe(path, true)
		if err != nil {
			continue
		}
		content := string(raw)
		hasTrailing := strings.HasSuffix(content, "\n")
		trimmed := strings.TrimSuffix(content, "\n")
		lines := strings.Split(trimmed, "\n")
		var kept []string
		removed := false
		for _, line := range lines {
			if isManagedSourceLine(line) {
				removed = true
				continue
			}
			kept = append(kept, line)
		}
		if !removed {
			continue
		}
		updated := strings.Join(kept, "\n")
		if updated != "" && hasTrailing {
			updated += "\n"
		}
		if err := writePrivateFileAtomic(path, []byte(updated), perm); err != nil {
			errs = append(errs, fmt.Errorf("%s 정리 실패: %w", path, err))
			continue
		}
		cleaned = append(cleaned, path)
	}
	return cleaned, errs
}
