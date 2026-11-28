package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/daemon"
	"github.com/superlucky84/wmux/internal/store"
)

func TestTowerCommandsGoThroughTheDaemon(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "wmux-c-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	home := filepath.Join(dir, "home")
	t.Setenv(store.HomeEnv, home)
	var out bytes.Buffer
	if err := run([]string{"tower", "list"}, &out); err == nil || !strings.Contains(err.Error(), "daemon run") {
		t.Fatalf("without a daemon: %v", err)
	}
	d := &daemon.Daemon{Home: home, Adapters: map[string]controller.Adapter{}, Interval: 20 * time.Millisecond, Version: version}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	defer func() { cancel(); <-done }()
	<-d.Ready()
	// The main's model is checked since Phase 4: Claude Code has documented aliases and needs no adapter here; a
	// Codex main needs the Codex adapter that `wmux daemon run` connects.
	if err := run([]string{"tower", "create", "로그인 기능", "--main-provider", "claude"}, &out); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"tower", "create", "다른 탑", "--main-provider", "codex"}, &out); err == nil {
		t.Fatal("a Codex main without the Codex adapter was accepted")
	}
	if !strings.Contains(out.String(), "로그인 기능") {
		t.Fatalf("create output %q", out.String())
	}
	out.Reset()
	if err := run([]string{"tower", "list"}, &out); err != nil || !strings.Contains(out.String(), "로그인 기능") || !strings.Contains(out.String(), "공유 끔") {
		t.Fatalf("list: %v %q", err, out.String())
	}
	out.Reset()
	if err := run([]string{"daemon", "status"}, &out); err != nil || !strings.Contains(out.String(), "메인: unavailable") {
		t.Fatalf("status: %v %q", err, out.String())
	}
}

func TestLiveProbesRequireExplicitModelAuthorization(t *testing.T) {
	for _, name := range []string{"codex-live", "codex-shared"} {
		var out bytes.Buffer
		err := run([]string{"probe", name, "--project", t.TempDir()}, &out)
		if err == nil || !strings.Contains(err.Error(), "--allow-model-calls") || out.Len() != 0 {
			t.Fatalf("%s bypassed model authorization: %v %s", name, err, &out)
		}
	}
}
