package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/superlucky84/wmux/internal/i18n"
	"github.com/superlucky84/wmux/internal/store"
)

const systemdMarker = "# wmux-systemd: managed by wmux daemon service install"

// systemdUnitPath returns the user systemd unit path (~/.config/systemd/user/wmux.service, respecting XDG_CONFIG_HOME).
func systemdUnitPath() (string, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		if !filepath.IsAbs(xdg) {
			return "", fmt.Errorf("XDG_CONFIG_HOME must be an absolute path: %q", xdg)
		}
		return filepath.Join(filepath.Clean(xdg), "systemd", "user", "wmux.service"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", fmt.Errorf("홈 디렉터리를 찾지 못했습니다")
	}
	return filepath.Join(home, ".config", "systemd", "user", "wmux.service"), nil
}

// systemdEnvQuote quotes a value for systemd Environment= (no $ expansion).
func systemdEnvQuote(s string) (string, error) {
	if strings.TrimSpace(s) == "" || strings.ContainsAny(s, "\r\n\x00") {
		return "", fmt.Errorf("systemd 경로에 유효하지 않은 문자가 포함되어 있습니다")
	}
	escaped := strings.ReplaceAll(s, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	escaped = strings.ReplaceAll(escaped, `%`, `%%`)
	return `"` + escaped + `"`, nil
}

// systemdExecQuote quotes a value for systemd ExecStart=, also escaping $ -> $$ to prevent env var expansion.
func systemdExecQuote(s string) (string, error) {
	if strings.TrimSpace(s) == "" || strings.ContainsAny(s, "\r\n\x00") {
		return "", fmt.Errorf("systemd 경로에 유효하지 않은 문자가 포함되어 있습니다")
	}
	escaped := strings.ReplaceAll(s, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	escaped = strings.ReplaceAll(escaped, `%`, `%%`)
	escaped = strings.ReplaceAll(escaped, `$`, `$$`)
	return `"` + escaped + `"`, nil
}

// renderSystemdUnit generates a hardened systemd --user unit file for running `wmux daemon run` on Linux.
func renderSystemdUnit(binary, homeEnv string) (string, error) {
	qBin, err := systemdExecQuote(binary)
	if err != nil {
		return "", err
	}
	var envLines []string
	if strings.TrimSpace(homeEnv) != "" {
		if !filepath.IsAbs(homeEnv) {
			return "", fmt.Errorf("%s must be an absolute path: %q", store.HomeEnv, homeEnv)
		}
		qHome, err := systemdEnvQuote(store.HomeEnv + "=" + filepath.Clean(homeEnv))
		if err != nil {
			return "", err
		}
		envLines = append(envLines, "Environment="+qHome)
	}
	var b strings.Builder
	b.WriteString(systemdMarker + "\n")
	b.WriteString("[Unit]\n")
	b.WriteString("Description=wmux multi-agent control tower daemon\n")
	b.WriteString("After=default.target\n\n")
	b.WriteString("[Service]\n")
	b.WriteString("Type=simple\n")
	for _, line := range envLines {
		b.WriteString(line + "\n")
	}
	b.WriteString("ExecStart=" + qBin + " daemon run\n")
	b.WriteString("Restart=on-failure\n")
	b.WriteString("RestartSec=2\n")
	b.WriteString("UMask=0077\n\n")
	b.WriteString("[Install]\n")
	b.WriteString("WantedBy=default.target\n")
	return b.String(), nil
}

func runSystemctl(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func readRegularFileNoFollow(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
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

func runDaemonService(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(i18n.T(
			"사용법: wmux daemon service print|install|remove [--enable]",
			"usage: wmux daemon service print|install|remove [--enable]",
		))
	}
	sub := args[0]
	flags := flag.NewFlagSet("daemon service "+sub, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	enable := flags.Bool("enable", false, "Linux에서 systemctl --user enable --now wmux.service 실행")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New(i18n.T(
			"사용법: wmux daemon service print|install|remove [--enable]",
			"usage: wmux daemon service print|install|remove [--enable]",
		))
	}
	if *enable && sub != "install" {
		return errors.New(i18n.T("--enable은 install에서만 사용할 수 있습니다", "--enable is only valid with install"))
	}

	self, err := os.Executable()
	if err != nil || strings.TrimSpace(self) == "" {
		return fmt.Errorf("실행 파일 경로를 확인하지 못했습니다: %v", err)
	}
	homeEnv := os.Getenv(store.HomeEnv)

	switch sub {
	case "print":
		unit, err := renderSystemdUnit(self, homeEnv)
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, unit)
		return err

	case "install":
		unit, err := renderSystemdUnit(self, homeEnv)
		if err != nil {
			return err
		}
		target, err := systemdUnitPath()
		if err != nil {
			return err
		}
		if err := writeUnitFileAtomic(target, []byte(unit)); err != nil {
			return err
		}
		if *enable && runtime.GOOS == "linux" {
			if _, lookErr := exec.LookPath("systemctl"); lookErr != nil {
				return fmt.Errorf("유닛 파일은 %s에 저장했지만 systemctl을 찾지 못했습니다", target)
			}
			if outStr, err := runSystemctl("--user", "daemon-reload"); err != nil {
				return fmt.Errorf("systemctl --user daemon-reload 실패: %v %s", err, outStr)
			}
			if outStr, err := runSystemctl("--user", "enable", "--now", "wmux.service"); err != nil {
				return fmt.Errorf("systemctl --user enable --now wmux.service 실패: %v %s", err, outStr)
			}
			fmt.Fprintf(out, i18n.T(
				"systemd 사용자 유닛을 설치하고 시작했습니다: %s\n",
				"Installed and started systemd user service: %s\n",
			), target)
			return nil
		}
		fmt.Fprintf(out, i18n.T(
			"systemd 사용자 유닛을 저장했습니다: %s\nLinux에서 활성화하려면 다음 명령을 실행하세요:\n  systemctl --user daemon-reload && systemctl --user enable --now wmux.service\n",
			"Wrote systemd user unit: %s\nEnable and start it on Linux with:\n  systemctl --user daemon-reload && systemctl --user enable --now wmux.service\n",
		), target)
		return nil

	case "remove":
		target, err := systemdUnitPath()
		if err != nil {
			return err
		}
		fi, err := os.Lstat(target)
		if os.IsNotExist(err) {
			fmt.Fprintf(out, i18n.T("설치된 wmux systemd 유닛이 없습니다: %s\n", "No wmux systemd unit installed at %s\n"), target)
			return nil
		}
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			return fmt.Errorf("심볼릭 링크 또는 비정규 파일은 삭제하지 않습니다: %s", target)
		}
		raw, err := readRegularFileNoFollow(target)
		if err != nil {
			return err
		}
		if !strings.Contains(string(raw), systemdMarker) {
			return fmt.Errorf("wmux가 생성한 유닛 파일이 아니라서 삭제하지 않습니다: %s", target)
		}
		if runtime.GOOS == "linux" {
			if _, lookErr := exec.LookPath("systemctl"); lookErr == nil {
				_, _ = runSystemctl("--user", "disable", "--now", "wmux.service")
			}
		}
		if err := os.Remove(target); err != nil {
			return err
		}
		if runtime.GOOS == "linux" {
			if _, lookErr := exec.LookPath("systemctl"); lookErr == nil {
				_, _ = runSystemctl("--user", "daemon-reload")
			}
		}
		fmt.Fprintf(out, i18n.T("systemd 사용자 유닛을 제거했습니다: %s\n", "Removed systemd user unit: %s\n"), target)
		return nil

	default:
		return fmt.Errorf(i18n.T("알 수 없는 daemon service 명령: %s", "unknown daemon service subcommand: %s"), sub)
	}
}

func writeUnitFileAtomic(target string, data []byte) error {
	dir := filepath.Dir(target)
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
	if fi, err := os.Lstat(target); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("심볼릭 링크에는 유닛을 쓸 수 없습니다: %s", target)
		}
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("일반 파일이 아닙니다: %s", target)
		}
		// Never overwrite an unreadable or hand-written (unmarked/empty) user unit file.
		existing, rerr := readRegularFileNoFollow(target)
		if rerr != nil {
			return fmt.Errorf("기존 유닛 파일을 확인하지 못해 덮어쓰지 않습니다: %w", rerr)
		}
		if !strings.Contains(string(existing), systemdMarker) {
			return fmt.Errorf("기존 사용자 정의 유닛 파일을 덮어쓰지 않습니다: %s", target)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".wmux.service.*.tmp")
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
	if err := tmp.Chmod(0o600); err != nil {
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
	if fi, err := os.Lstat(target); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			return fmt.Errorf("심볼릭 링크 또는 비정규 파일에는 쓸 수 없습니다: %s", target)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if f, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_NOFOLLOW, 0); err == nil {
		_ = f.Close()
	} else {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}
