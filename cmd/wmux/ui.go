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

const uiHelp = `  ui [--tower ID]      관제탑 화면 (생략 시 마지막으로 연 탑 또는 하나뿐인 탑)
  sidebar [--tower ID] [--width N]
                       지금 tmux pane 옆에 관제탑 화면을 좁게 연다 (같은 화면·상태)
  pick ...             목록 레이어 (팝업이 부름)
  popup ...            tmux 키가 부르는 팝업 실행부
  keys status|install|remove [--key v] [--socket S] [--yes] [--persist]
                       tmux 호출 키 (데몬이 재부팅 시 빈 키 자동 복구 · --persist로 ~/.tmux.conf에 영구 등록)`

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
		switch len(towers) {
		case 0:
			return fmt.Errorf("관제탑이 없습니다. prefix + v 후 n으로 만들거나 wmux tower create를 실행하세요")
		case 1:
			*towerID = towers[0].ID
		default:
			if last := tui.LoadLastTower(home); last != "" {
				for _, tw := range towers {
					if tw.ID == last {
						*towerID = last
						break
					}
				}
			}
			if *towerID == "" {
				return fmt.Errorf("관제탑이 %d개입니다. --tower ID로 골라 주세요 (wmux tower list)", len(towers))
			}
		}
	}
	backend := tui.Daemon{Client: client}
	model := tui.NewTower(backend, *towerID, *width, *height)
	model.Home, model.StatusLines = home, towerStatusLines(home)
	if *snapshot {
		fmt.Fprintln(out, tui.RenderOnce(model))
		return nil
	}
	tui.SaveLastTower(home, *towerID)
	if socket, pane := tui.CurrentPane(); socket != "" && pane != "" {
		if ks, _, kerr := store.LoadKeySettings(home); kerr == nil && ks.AutoBindEnabled() {
			if self, serr := os.Executable(); serr == nil && self != "" {
				kctx, kcancel := context.WithTimeout(context.Background(), 2*time.Second)
				_, _ = tmux.EnsureAutoPopupKey(kctx, tmux.KeyConfig{
					Socket:            socket,
					Home:              home,
					Key:               ks.EffectiveKey(tmux.DefaultPopupKey),
					Binary:            self,
					HomeEnv:           os.Getenv(store.HomeEnv),
					AllowStaleRefresh: os.Getenv(store.HomeEnv) == "",
				})
				kcancel()
			}
		}
		exec.Command("tmux", "set-option", "-p", "-t", pane, "@wmux_tower", *towerID).Run()
		defer exec.Command("tmux", "set-option", "-p", "-u", "-t", pane, "@wmux_tower").Run()
	} else if pane := os.Getenv("TMUX_PANE"); pane != "" {
		exec.Command("tmux", "set-option", "-p", "-t", pane, "@wmux_tower", *towerID).Run()
		defer exec.Command("tmux", "set-option", "-p", "-u", "-t", pane, "@wmux_tower").Run()
	}
	_, err = tea.NewProgram(model).Run()
	return err
}

type pickArgs struct {
	socket, client, pane, route, jump *string
	pid                               *int
}

func pickFlags(name string) (*flag.FlagSet, pickArgs) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	a := pickArgs{socket: flags.String("socket", "", "tmux 서버 socket"), client: flags.String("client", "", "호출한 client 이름(tty)"),
		pane: flags.String("pane", "", "키를 누른 pane"), route: flags.String("route", "", "이동 명령 파일"),
		jump: flags.String("jump", "", "즉시 이동할 대상 ID (보류 시 확인 화면 표시)"),
		pid:  flags.Int("caller-pid", 0, "호출한 client PID")}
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
		CallerPID: *a.pid, CallerPane: *a.pane, RoutePath: route, Binary: self, Socket: *a.socket,
		Select: tui.TakeSelectHint(home, *a.pid), AutoJump: *a.jump}, 100, 30)
	_, err = tea.NewProgram(picker).Run()
	return err
}

// runPopup is what the key binding runs first: it clears this client's route, handles a direct 1-step jump when a
// JumpTo hint is present (skipping the popup unless a safety hold requires confirmation), or opens the list layer
// in a popup on the calling client and returns when the popup closes. The binding then sources the route.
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
	jump := tui.TakeJumpHint(home, *a.pid)
	autoLastTower := false
	if jump == "" {
		// If the user is outside a tower screen (e.g. closed the tower or moved to another pane)
		// and has previously entered a tower, prefix+v jumps straight back to that last tower in 1 step.
		// Inside a tower screen (or when GoTo left a selection hint), prefix+v opens the picker list.
		_, hasSelectHint := os.Stat(tui.SelectHintPath(home, *a.pid))
		if hasSelectHint != nil {
			if last := tui.LoadLastTower(home); last != "" {
				cctx, ccancel := context.WithTimeout(context.Background(), 3*time.Second)
				client := tmux.Client{Socket: *a.socket}
				out, _ := client.Run(cctx, "display-message", "-p", "-t", *a.pane, "#{@wmux_tower}\t#{pane_current_command}")
				towerTag, cmd, _ := strings.Cut(strings.TrimRight(out, "\r\n"), "\t")
				towerTag = strings.TrimSpace(towerTag)
				cmd = strings.TrimSpace(cmd)
				// Clear stale @wmux_tower left on a non-wmux pane (e.g. crashed UI or tmux-resurrect).
				if towerTag != "" && !strings.HasPrefix(cmd, "wmux") {
					client.Run(cctx, "set-option", "-p", "-u", "-t", *a.pane, "@wmux_tower")
					towerTag = ""
				}
				ccancel()
				if towerTag == "" {
					jump = "tower:" + last
					autoLastTower = true
				}
			}
		}
	}
	if jump != "" {
		if client, err := connect(home); err == nil {
			jctx, jcancel := context.WithTimeout(context.Background(), 15*time.Second)
			cfg := tui.PickerConfig{Home: home, CallerName: *a.client, CallerPID: *a.pid, CallerPane: *a.pane,
				RoutePath: route, Binary: self, Socket: *a.socket}
			_, hold, planErr := tui.PlanDirectJump(jctx, tui.Daemon{Client: client}, tmux.Client{Socket: *a.socket}, cfg, jump)
			jcancel()
			client.Close()
			if planErr == nil && hold == nil {
				return nil
			}
			// If the remembered last tower no longer exists or belongs to another tmux server,
			// fall back silently to the normal picker list instead of an error hold screen.
			if autoLastTower && (planErr != nil || (hold != nil && (hold.Code == "not_found" || hold.Code == "other_server"))) {
				jump = ""
			}
		} else if autoLastTower {
			jump = ""
		}
	}
	pickCmd := []string{self, "pick", "--socket", *a.socket, "--client", *a.client, "--caller-pid", strconv.Itoa(*a.pid),
		"--pane", *a.pane, "--route", route}
	if jump != "" {
		pickCmd = append(pickCmd, "--jump", jump)
	}
	command := shellJoin(pickCmd...)
	popup := []string{"-S", *a.socket, "display-popup", "-E", "-c", *a.client, "-w", "90%", "-h", "85%",
		"-s", "default", "-S", "fg=#2D3548,bg=default"}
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
