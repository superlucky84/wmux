//go:build duo

package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestCancel(t *testing.T) {
	var out bytes.Buffer
	if err := run(t.Context(), []string{"create", t.TempDir()}, strings.NewReader("no\n"), &out); err != nil || strings.Contains(out.String(), "실험 폴더") || !strings.Contains(out.String(), "작업 잠금") {
		t.Fatal(err, out.String())
	}
}
