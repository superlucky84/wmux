package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestLiveProbesRequireExplicitModelAuthorization(t *testing.T) {
	for _, name := range []string{"codex-live", "codex-shared"} {
		var out bytes.Buffer
		err := run([]string{"probe", name, "--project", t.TempDir()}, &out)
		if err == nil || !strings.Contains(err.Error(), "--allow-model-calls") || out.Len() != 0 {
			t.Fatalf("%s bypassed model authorization: %v %s", name, err, &out)
		}
	}
}
