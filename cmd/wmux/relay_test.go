package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/providers/fake"
	"github.com/superlucky84/wmux/internal/store"
)

func TestRelayCLICommandsEndToEnd(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "wmux-cli-r-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	_ = os.Chmod(dir, 0o700)
	home := filepath.Join(dir, "home")
	t.Setenv(store.HomeEnv, home)

	d := &daemon.Daemon{
		Home:          home,
		Adapters:      map[string]controller.Adapter{"fake": fake.New()},
		Interval:      20 * time.Millisecond,
		SkipTmuxCheck: true,
		Version:       "test",
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	select {
	case <-d.Ready():
	case err := <-done:
		t.Fatalf("daemon exited early: %v", err)
	case <-time.After(15 * time.Second):
		t.Fatal("daemon not ready")
	}
	t.Cleanup(func() {
		cancel()
		<-done
	})

	tw, err := d.Service().CreateController(ctx, controller.Controller{Name: "cli-relay"})
	if err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runRelay([]string{"on", "--tower", tw.ID, "--threshold", "7", "--order", "B,C", "--auto-promote"}, &out); err != nil {
		t.Fatalf("relay on: %v", err)
	}
	if !strings.Contains(out.String(), "7%") {
		t.Fatalf("unexpected relay on output: %q", out.String())
	}

	out.Reset()
	if err := runRelay([]string{"status", "--tower", tw.ID, "--json"}, &out); err != nil {
		t.Fatalf("relay status --json: %v", err)
	}
	var st controller.RelayStatus
	if err := json.Unmarshal(out.Bytes(), &st); err != nil {
		t.Fatalf("unmarshal status: %v\n%s", err, out.String())
	}
	if !st.Config.AutoRelay || st.Config.ThresholdPct != 7 || !st.Config.AutoPromote || strings.Join(st.Config.Order, ",") != "B,C" {
		t.Fatalf("unexpected CLI relay status: %+v", st.Config)
	}

	out.Reset()
	if err := runRelay([]string{"config", "--tower", tw.ID, "--max-hops", "8", "--auto-promote", "off"}, &out); err != nil {
		t.Fatalf("relay config: %v", err)
	}
	if !strings.Contains(out.String(), "최대 8회") {
		t.Fatalf("unexpected relay config output: %q", out.String())
	}

	out.Reset()
	if err := runRelay([]string{"reset", "--tower", tw.ID}, &out); err != nil {
		t.Fatalf("relay reset: %v", err)
	}

	out.Reset()
	if err := runRelay([]string{"off", "--tower", tw.ID}, &out); err != nil {
		t.Fatalf("relay off: %v", err)
	}
	if !strings.Contains(out.String(), "껐습니다") {
		t.Fatalf("unexpected relay off output: %q", out.String())
	}

	// Explicit 0 / negative values must be validated and rejected, not silently ignored (M3).
	if err := runRelay([]string{"config", "--tower", tw.ID, "--threshold", "0"}, &out); err == nil {
		t.Fatal("expected error for relay config --threshold 0")
	}
	if err := runRelay([]string{"on", "--tower", tw.ID, "--threshold", "-1"}, &out); err == nil {
		t.Fatal("expected error for relay on --threshold -1")
	}
	// relay off rejects flags belonging only to relay on (M3).
	if err := runRelay([]string{"off", "--tower", tw.ID, "--auto-promote"}, &out); err == nil {
		t.Fatal("expected error for relay off --auto-promote")
	}
	// Explicitly passing --order "" clears order back to auto (M3).
	out.Reset()
	if err := runRelay([]string{"config", "--tower", tw.ID, "--order", "", "--json"}, &out); err != nil {
		t.Fatalf("relay config --order empty: %v", err)
	}
	var cleared controller.RelayConfig
	if err := json.Unmarshal(out.Bytes(), &cleared); err != nil {
		t.Fatal(err)
	}
	if len(cleared.Order) != 0 {
		t.Fatalf("expected cleared order, got %+v", cleared.Order)
	}
}
