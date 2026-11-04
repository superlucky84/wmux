package probe

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

type TmuxReport struct {
	SchemaVersion     int    `json:"schema_version"`
	Status            string `json:"status"`
	IsolatedSocket    bool   `json:"isolated_socket"`
	SyntheticInput    bool   `json:"synthetic_input"`
	CollisionObserved bool   `json:"collision_observed"`
	Received          string `json:"received,omitempty"`
	ErrorClass        string `json:"error_class,omitempty"`
	EnvironmentIssue  string `json:"environment_issue,omitempty"`
	AutomaticDelivery string `json:"automatic_delivery"`
	ModelCalls        int    `json:"model_calls"`
}

func InputFixture(input io.Reader, output io.Writer) {
	fmt.Fprintln(output, "WMUX_FIXTURE_READY")
	reader := bufio.NewReader(input)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		encoded, _ := json.Marshal(strings.TrimRight(line, "\r\n"))
		fmt.Fprintf(output, "WMUX_RECEIVED=%s\n", encoded)
	}
}

// TmuxInput only addresses its freshly created socket and synthetic child.
// It never discovers or modifies the user's default tmux server.
func TmuxInput(ctx context.Context, executable string) TmuxReport {
	report := TmuxReport{SchemaVersion: 1, Status: "blocked", IsolatedSocket: true, SyntheticInput: true, AutomaticDelivery: "unverified"}
	dir, err := os.MkdirTemp("", "wmux-phase0-")
	if err != nil {
		report.ErrorClass = "temporary_directory_unavailable"
		return report
	}
	defer os.RemoveAll(dir)
	tmux := newIsolatedTmux(dir, "wmux-phase0")
	defer tmux.kill()
	if report.ErrorClass, report.EnvironmentIssue = tmux.start(ctx, "120", "30", executable, "__input_fixture"); report.ErrorClass != "" {
		return report
	}
	contains := func(needle string) func(string) bool {
		return func(screen string) bool { return strings.Contains(screen, needle) }
	}
	if _, err := tmux.waitScreen(ctx, contains("WMUX_FIXTURE_READY")); err != nil {
		report.ErrorClass = "fixture_not_ready"
		return report
	}
	draft, injected := "사용자 작성 중", " + 관제 지시"
	for _, text := range []string{draft, injected} {
		if err := tmux.typeText(ctx, text); err != nil {
			report.ErrorClass = "synthetic_input_failed"
			return report
		}
	}
	if err := tmux.key(ctx, "Enter"); err != nil {
		report.ErrorClass = "synthetic_submit_failed"
		return report
	}
	screen, err := tmux.waitScreen(ctx, contains("WMUX_RECEIVED="))
	if err != nil {
		report.ErrorClass = "fixture_reply_unavailable"
		return report
	}
	combined, _ := json.Marshal(draft + injected)
	report.CollisionObserved = strings.Contains(screen, "WMUX_RECEIVED="+string(combined))
	if report.CollisionObserved {
		report.Status, report.Received = "raw_input_collision_reproduced", draft+injected
	} else {
		report.Status, report.ErrorClass = "inconclusive", "expected_combined_input_not_observed"
	}
	return report
}
