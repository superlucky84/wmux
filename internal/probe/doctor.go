package probe

import (
	"context"
	"io"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

type Tool struct {
	Name         string          `json:"name"`
	Version      string          `json:"version,omitempty"`
	Status       string          `json:"status"`
	HelpFeatures map[string]bool `json:"help_features,omitempty"`
	Evidence     string          `json:"evidence"`
}

type DoctorReport struct {
	SchemaVersion     int    `json:"schema_version"`
	OS                string `json:"os"`
	Arch              string `json:"arch"`
	Tools             []Tool `json:"tools"`
	AutomaticDelivery string `json:"automatic_delivery"`
	ModelCalls        int    `json:"model_calls"`
}

type Result struct {
	Stdout string
	Stderr string
}

type Runner interface {
	Run(context.Context, string, ...string) (Result, error)
}

type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, name string, args ...string) (Result, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	stdout, stderr := limitedBuffer{limit: 128 << 10}, limitedBuffer{limit: 16 << 10}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return Result{stdout.String(), stderr.String()}, err
}

// Metadata probes never submit prompts or inspect another session's conversation.
func Doctor(ctx context.Context, runner Runner) DoctorReport {
	report := DoctorReport{SchemaVersion: 1, OS: runtime.GOOS, Arch: runtime.GOARCH, AutomaticDelivery: "unverified"}
	for _, spec := range []struct {
		name, versionFlag string
		features          []string
	}{
		{"go", "version", nil},
		{"git", "--version", nil},
		{"tmux", "-V", nil},
		{"codex", "--version", []string{"queue", "app-server", "--remote"}},
		{"claude", "--version", []string{"--input-format", "--output-format", "--json-schema", "--model", "--resume"}},
		{"agy", "--version", []string{"--input-format", "--output-format", "--json-schema", "--model", "--conversation"}},
	} {
		tool := Tool{Name: spec.name, Evidence: "version_help_only", Status: "available"}
		commandCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		result, err := runner.Run(commandCtx, spec.name, spec.versionFlag)
		cancel()
		if err != nil {
			tool.Status = "unavailable"
			report.Tools = append(report.Tools, tool)
			continue
		}
		tool.Version = firstLine(result.Stdout)
		if tool.Version == "" {
			tool.Version = firstLine(result.Stderr)
		}
		if len(spec.features) > 0 {
			commandCtx, cancel = context.WithTimeout(ctx, 5*time.Second)
			result, err = runner.Run(commandCtx, spec.name, "--help")
			cancel()
			if err != nil {
				tool.Status = "help_unavailable"
			} else {
				tool.HelpFeatures = map[string]bool{}
				for _, feature := range spec.features {
					tool.HelpFeatures[feature] = strings.Contains(result.Stdout+result.Stderr, feature)
				}
			}
		}
		report.Tools = append(report.Tools, tool)
	}
	return report
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

type limitedBuffer struct {
	data  []byte
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if remaining := b.limit - len(b.data); remaining > 0 {
		b.data = append(b.data, p[:min(remaining, len(p))]...)
	}
	return n, nil
}

func (b *limitedBuffer) String() string { return string(b.data) }

var _ io.Writer = (*limitedBuffer)(nil)
