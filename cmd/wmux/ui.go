package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/tmux"
	"github.com/superlucky84/wmux/internal/tui"
)

const uiHelp = `  ui [--tower ID]      관제탑 화면 (탑이 하나면 생략 가능)
  sidebar [--tower ID] [--width N]
                       지금 tmux pane 옆에 관제탑 화면을 좁게 연다 (같은 화면·상태)
  pick ...             목록 레이어 (팝업이 부름)
  popup ...            tmux 키가 부르는 팝업 실행부
  keys status|install|remove [--key F12] [--socket S] [--yes]
                       tmux 호출 키 (사용자 설정 파일은 바꾸지 않음)`

// runUI opens one tower's screen. Its pane carries @wmux_tower so the list layer can come back to it.
func runUI(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("ui", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	towerID := flags.String("tower", "", "관제탑 ID")
	snapshot := flags.Bool("snapshot", false, "화면을 한 번 그리고 끝냄")
	width := flags.Int("width", 120, "--snapshot 너비")
	height := flags.Int("height", 34, "--snapshot 높이")
	if err := flags.Parse(args); err != nil {
		return err
	}
	home, err := store.DefaultHome()
	if err != nil {
		return err
	}
	client, err := connect(home)
	if err != nil {
		return err
	}
	defer client.Close()
	if *towerID == "" {
		var towers []controller.TowerSummary
		if err := callDaemon(client, "tower.list", struct{}{}, &towers); err != nil {
			return err
		}
		if len(towers) != 1 {
			return fmt.Errorf("관제탑이 %d개입니다. --tower ID로 골라 주세요 (wmux tower list)", len(towers))
		}
		*towerID = towers[0].ID
	}
	backend := tui.Daemon{Client: client}
	model := tui.NewTower(backend, *towerID, *width, *height)
	model.Home = home
	if *snapshot {
		fmt.Fprintln(out, tui.RenderOnce(model))
		return nil
	}
	if pane := os.Getenv("TMUX_PANE"); pane != "" {
		exec.Command("tmux", "set-option", "-p", "-t", pane, "@wmux_tower", *towerID).Run()
		defer exec.Command("tmux", "set-option", "-p", "-u", "-t", pane, "@wmux_tower").Run()
	}
	_, err = tea.NewProgram(model).Run()
	return err
}

type pickArgs struct {
	socket, client, pane, route *string
	pid                         *int
}

func pickFlags(name string) (*flag.FlagSet, pickArgs) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	a := pickArgs{socket: flags.String("socket", "", "tmux 서버 socket"), client: flags.String("client", "", "호출한 client 이름(tty)"),
		pane: flags.String("pane", "", "키를 누른 pane"), route: flags.String("route", "", "이동 명령 파일"),
		pid: flags.Int("caller-pid", 0, "호출한 client PID")}
	return flags, a
}

func routePath(home string, pid int) string {
	return filepath.Join(home, "routes", "route-"+strconv.Itoa(pid)+".conf")
}

// runPick is the list layer inside the popup. A chosen move is written as a guarded route file that the key
// binding sources in the caller's own queue; anything else leaves the placeholder.
func runPick(args []string, out io.Writer) error {
	flags, a := pickFlags("pick")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *a.socket == "" || *a.client == "" || *a.pid <= 1 {
		return fmt.Errorf("pick은 tmux 키가 --socket --client --caller-pid와 함께 부릅니다 (wmux keys install)")
	}
	home, err := store.DefaultHome()
	if err != nil {
		return err
	}
	client, err := connect(home)
	if err != nil {
		// Inside the popup the error would vanish with it: show it for a moment.
		fmt.Fprintln(out, "wmux:", err)
		time.Sleep(3 * time.Second)
		return err
	}
	defer client.Close()
	route := *a.route
	if route == "" {
		route = routePath(home, *a.pid)
	}
	self, _ := os.Executable()
	picker := tui.NewPicker(tui.Daemon{Client: client}, tmux.Client{Socket: *a.socket}, tui.PickerConfig{Home: home, CallerName: *a.client,
		CallerPID: *a.pid, CallerPane: *a.pane, RoutePath: route, Binary: self, Socket: *a.socket, Select: tui.TakeSelectHint(home, *a.pid)}, 100, 30)
	_, err = tea.NewProgram(picker).Run()
	return err
}

// runPopup is what the key binding runs first: it clears this client's route, opens the list layer in a popup on
// the calling client and returns when the popup closes. The binding then sources the route.
func runPopup(args []string, out io.Writer) error {
	flags, a := pickFlags("popup")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *a.socket == "" || *a.client == "" || *a.pid <= 1 {
		return fmt.Errorf("popup은 tmux 키가 부릅니다 (wmux keys install)")
	}
	home, err := store.DefaultHome()
	if err != nil {
		return err
	}
	route := routePath(home, *a.pid)
	if err := store.WritePrivateFile(route, []byte("# wmux: no move\n")); err != nil {
		return err
	}
	cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
	tui.CleanupViews(cleanup, home)
	stop()
	self, err := os.Executable()
	if err != nil {
		return err
	}
	command := shellJoin(self, "pick", "--socket", *a.socket, "--client", *a.client, "--caller-pid", strconv.Itoa(*a.pid),
		"--pane", *a.pane, "--route", route)
	popup := []string{"-S", *a.socket, "display-popup", "-E", "-c", *a.client, "-w", "90%", "-h", "85%"}
	if env := os.Getenv(store.HomeEnv); env != "" {
		popup = append(popup, "-e", store.HomeEnv+"="+env)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	return exec.CommandContext(ctx, "tmux", append(popup, command)...).Run()
}

func shellJoin(args ...string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(quoted, " ")
}

// runSidebar opens the same tower screen in a narrow pane next to the current one (DESIGN 11: popup, sidebar and
// the full screen share one executor and state).
func runSidebar(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("sidebar", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	towerID := flags.String("tower", "", "관제탑 ID")
	width := flags.Int("width", 46, "사이드바 너비(열)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	pane := os.Getenv("TMUX_PANE")
	if os.Getenv("TMUX") == "" || pane == "" {
		return fmt.Errorf("sidebar는 tmux 안에서 실행해 주세요")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	command := []string{self, "ui"}
	if *towerID != "" {
		command = append(command, "--tower", *towerID)
	}
	args = []string{"split-window", "-h", "-l", strconv.Itoa(max(36, *width)), "-t", pane}
	if env := os.Getenv(store.HomeEnv); env != "" {
		args = append(args, "-e", store.HomeEnv+"="+env)
	}
	if out, err := exec.Command("tmux", append(args, shellJoin(command...))...).CombinedOutput(); err != nil {
		return fmt.Errorf("사이드바를 열지 못했습니다: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
