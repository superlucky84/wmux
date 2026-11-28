//go:build unix

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// HomeEnv overrides the state directory. Without it the directory is "wmux" under the OS user config directory
// (macOS: ~/Library/Application Support/wmux).
const HomeEnv = "WMUX_HOME"

// ErrUnsafePath reports a state path that wmux must not use: a symbolic link, another user's file, or one that the
// group or other users can access.
var ErrUnsafePath = errors.New("unsafe state path")

// ResolveHome picks the state directory from the environment value and the user config directory.
func ResolveHome(env string, userConfigDir func() (string, error)) (string, error) {
	if env != "" {
		if !filepath.IsAbs(env) {
			return "", fmt.Errorf("%s must be an absolute path: %q", HomeEnv, env)
		}
		return filepath.Clean(env), nil
	}
	base, err := userConfigDir()
	if err != nil {
		return "", fmt.Errorf("user config directory: %w", err)
	}
	return filepath.Join(base, "wmux"), nil
}

// DefaultHome resolves the state directory for the current process.
func DefaultHome() (string, error) {
	return ResolveHome(os.Getenv(HomeEnv), os.UserConfigDir)
}

// EnsurePrivateDir creates dir with mode 0700 when missing and otherwise checks that it is a real directory owned by
// the current user and closed to the group and other users. Existing permissions are never loosened or repaired.
func EnsurePrivateDir(dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("create state directory: %w", err)
	}
	return checkPrivate(dir, true)
}

// EnsurePrivateFile creates path with mode 0600 when missing and otherwise applies the same checks as the directory.
func EnsurePrivateFile(path string) error {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		return file.Close()
	}
	if !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("create state file: %w", err)
	}
	return checkPrivate(path, false)
}

func checkPrivate(path string, wantDir bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect %s: %w", path, err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%w: %s is a symbolic link", ErrUnsafePath, path)
	}
	if wantDir != info.IsDir() || (!wantDir && !info.Mode().IsRegular()) {
		return fmt.Errorf("%w: %s has an unexpected file type", ErrUnsafePath, path)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("%w: owner of %s is unknown", ErrUnsafePath, path)
	}
	if int(stat.Uid) != os.Getuid() {
		return fmt.Errorf("%w: %s is owned by uid %d", ErrUnsafePath, path, stat.Uid)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%w: %s has mode %04o", ErrUnsafePath, path, info.Mode().Perm())
	}
	return nil
}
