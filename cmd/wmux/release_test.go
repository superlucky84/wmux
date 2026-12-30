package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
)

func TestVersionNoteOnlyForAnotherDaemonVersion(t *testing.T) {
	if versionNote(version) != "" || versionNote("") != "" {
		t.Fatal("note for the same or an unknown version")
	}
	if note := versionNote("0.0.1-old"); !strings.Contains(note, "brew services restart wmux") {
		t.Fatalf("note %q", note)
	}
}

func TestExtendPathAddsTheUsualCLIFoldersOnce(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".local", "bin"), 0o700)
	extra := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("WMUX_EXTRA_PATH", extra+":"+filepath.Join(home, "missing"))
	extendPath()
	extendPath()
	path := filepath.SplitList(os.Getenv("PATH"))
	count := func(dir string) (n int) {
		for _, p := range path {
			if p == dir {
				n++
			}
		}
		return
	}
	if path[0] != "/usr/bin" || count(filepath.Join(home, ".local", "bin")) != 1 || count(extra) != 1 || count(filepath.Join(home, "missing")) != 0 {
		t.Fatalf("PATH %v", path)
	}
}

// TestReleaseBuildMakesRunnableArchivesAndAMatchingFormula runs scripts/release.sh into a temporary folder (it never
// tags or publishes) and checks what Homebrew would install.
func TestReleaseBuildMakesRunnableArchivesAndAMatchingFormula(t *testing.T) {
	if testing.Short() {
		t.Skip("builds two release binaries")
	}
	dist := t.TempDir()
	formula := filepath.Join(dist, "wmux.rb")
	cmd := exec.Command("sh", "scripts/release.sh", "0.9.1")
	cmd.Dir = "../.."
	cmd.Env = append(os.Environ(), "RELEASE_ALLOW_DIRTY=1", "RELEASE_DIST="+dist, "RELEASE_FORMULA="+formula)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("release: %v %s", err, out)
	}
	sums, err := os.ReadFile(filepath.Join(dist, "checksums.txt"))
	if err != nil {
		t.Fatal(err)
	}
	rb, _ := os.ReadFile(formula)
	for _, arch := range []string{"arm64", "amd64"} {
		name := "wmux_0.9.1_darwin_" + arch + ".tar.gz"
		var sum string
		for _, line := range strings.Split(string(sums), "\n") {
			if f := strings.Fields(line); len(f) == 2 && f[1] == name {
				sum = f[0]
			}
		}
		if len(sum) != 64 || !strings.Contains(string(rb), `sha256 "`+sum+`"`) ||
			!strings.Contains(string(rb), "releases/download/v0.9.1/"+name) {
			t.Fatalf("%s: checksum %q not in the formula", name, sum)
		}
	}
	for _, want := range []string{`version "0.9.1"`, `license "MIT"`, `depends_on "tmux"`, `run [opt_bin/"wmux", "daemon", "run"]`,
		"std_service_path_env", "wmux keys install", `libexec.install "wmux-duo"`, `libexec.install "wmux-notifier.app"`, "wmux notify test", `shell_output("#{bin}/wmux version --short")`} {
		if !strings.Contains(string(rb), want) {
			t.Errorf("formula lacks %q", want)
		}
	}
	if out, err := exec.Command("ruby", "-c", formula).CombinedOutput(); err != nil {
		t.Fatalf("formula syntax: %v %s", err, out)
	}
	// What brew would unpack for this machine runs and reports the release version.
	arch := map[string]string{"arm64": "arm64", "amd64": "amd64"}[runtime.GOARCH]
	unpack := t.TempDir()
	if out, err := exec.Command("tar", "-C", unpack, "-xzf", filepath.Join(dist, "wmux_0.9.1_darwin_"+arch+".tar.gz")).CombinedOutput(); err != nil {
		t.Fatalf("unpack: %v %s", err, out)
	}
	dir := filepath.Join(unpack, "wmux_0.9.1_darwin_"+arch)
	for _, f := range []string{"wmux", "wmux-duo", "LICENSE", "README.md", "wmux-notifier.app/Contents/MacOS/wmux-notifier",
		"wmux-notifier.app/Contents/Resources/AppIcon.icns"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Fatalf("archive lacks %s", f)
		}
	}
	// The notifier app: universal, signed (ad hoc), versioned, and named wmux in Notifications.
	app := filepath.Join(dir, "wmux-notifier.app")
	if out, err := exec.Command("codesign", "--verify", "--strict", app).CombinedOutput(); err != nil {
		t.Fatalf("notifier signature: %v %s", err, out)
	}
	if out, _ := exec.Command("lipo", "-archs", filepath.Join(app, "Contents", "MacOS", "wmux-notifier")).Output(); !strings.Contains(string(out), "arm64") || !strings.Contains(string(out), "x86_64") {
		t.Fatalf("notifier architectures %q", out)
	}
	if out, _ := exec.Command(filepath.Join(app, "Contents", "MacOS", "wmux-notifier"), "--version").Output(); strings.TrimSpace(string(out)) != "0.9.1" {
		t.Fatalf("notifier version %q", out)
	}
	plist, _ := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	for _, want := range []string{"com.superlucky84.wmux-notifier", "<string>wmux</string>", "LSUIElement"} {
		if !strings.Contains(string(plist), want) {
			t.Fatalf("notifier Info.plist lacks %q", want)
		}
	}
	out, err := exec.Command(filepath.Join(dir, "wmux"), "version", "--short").Output()
	if err != nil || strings.TrimSpace(string(out)) != "0.9.1" {
		t.Fatalf("version %q %v", out, err)
	}
	full, _ := exec.Command(filepath.Join(dir, "wmux"), "version").Output()
	if !strings.Contains(string(full), "commit ") || !strings.Contains(string(full), "tmux 3.4 이상") {
		t.Fatalf("version text %s", full)
	}
	if os.Getenv("RELEASE_GO") == "" && !strings.Contains(string(full), "go1.27.4") {
		t.Fatalf("not built with the patched toolchain (GO-2026-6859): %s", full)
	}
	checkInstalledDaemon(t, filepath.Join(dir, "wmux"), "0.9.1")
}

// checkInstalledDaemon runs the unpacked binary's daemon the way brew services does (launchd's short PATH, a fresh
// state folder) and checks that it finds tmux, opens a private state folder and reports its version in hello.
func checkInstalledDaemon(t *testing.T, binary, want string) {
	tmuxPath, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux not installed")
	}
	home, err := os.MkdirTemp("/tmp", "wmux-in-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	env := []string{"HOME=" + os.Getenv("HOME"), "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "WMUX_HOME=" + home,
		"WMUX_EXTRA_PATH=" + filepath.Dir(tmuxPath)}
	daemon := exec.Command(binary, "daemon", "run")
	daemon.Env = env
	var log strings.Builder
	daemon.Stdout, daemon.Stderr = &log, &log
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { daemon.Process.Signal(syscall.SIGTERM); daemon.Wait() })
	var status []byte
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		cmd := exec.Command(binary, "daemon", "status")
		cmd.Env = env
		if status, err = cmd.CombinedOutput(); err == nil {
			break
		}
	}
	if err != nil || !strings.Contains(string(status), "wmux daemon "+want) {
		t.Fatalf("status %v %s (daemon log %s)", err, status, log.String())
	}
	if strings.Contains(string(status), "데몬은") {
		t.Fatalf("same versions warned: %s", status)
	}
	// A client of another version (this test binary, "dev") learns the daemon's version and would warn.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, hello, err := transport.Dial(ctx, home, 0, "wmux-cli")
	if err != nil {
		t.Fatal(err)
	}
	client.Close()
	if hello.Version != want || !strings.Contains(versionNote(hello.Version), want) {
		t.Fatalf("hello version %q", hello.Version)
	}
	for _, name := range []string{"", store.DatabaseName} {
		if info, err := os.Stat(filepath.Join(home, name)); err != nil || info.Mode().Perm()&0o077 != 0 {
			t.Fatalf("%q not private: %v %v", name, info, err)
		}
	}
}

func TestConfigLinesAreReadWithTheirFlags(t *testing.T) {
	for line, want := range map[string]bool{
		"bind-key -T prefix C-p run-shell 'ccmux popup'": true,
		"bind C-p run-shell x":                           true,
		"bind -r C-p next":                               true,
		"bind-key -N \"open the list\" C-p run-shell x":  true,
		"bind -n C-p send-keys x":                        false,
		"bind-key -T root C-p x":                         false,
		"bind-key -T copy-mode C-p x":                    false,
		"bind-key -T prefix F12 x":                       false,
		"# bind C-p x":                                   false,
	} {
		if got := bindsPrefixKey(line, "C-p"); got != want {
			t.Errorf("%q: %v, want %v", line, got, want)
		}
	}
}
