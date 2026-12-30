//go:build duo

package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCancel(t *testing.T) {
	var out bytes.Buffer
	if err := run(t.Context(), []string{"create", t.TempDir()}, strings.NewReader("no\n"), &out); err != nil || strings.Contains(out.String(), "실험 폴더") || !strings.Contains(out.String(), "작업 잠금") {
		t.Fatal(err, out.String())
	}
}

func TestPauseDuringCheck(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	input, writer := io.Pipe()
	defer input.Close()
	defer writer.Close()
	started := make(chan struct{})
	var out bytes.Buffer
	check := func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}
	go func() {
		fmt.Fprintln(writer, "design DEMO test")
		select {
		case <-started:
		case <-ctx.Done():
			return
		}
		fmt.Fprintln(writer, "pause")
		fmt.Fprintln(writer, "exit")
	}()
	dir := t.TempDir()
	if err := consoleWith(ctx, nil, "", dir, bufio.NewScanner(input), &out, check); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil || !strings.Contains(out.String(), "중단") {
		t.Fatal(out.String())
	}
	if _, e := os.Stat(filepath.Join(dir, designFile)); !os.IsNotExist(e) {
		t.Fatal("wrote after pause")
	}
}
