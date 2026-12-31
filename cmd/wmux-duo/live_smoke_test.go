//go:build duo && darwin

package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/superlucky84/wmux/internal/store"
)

// Explicit opt-in only. Uses the isolated one-shot adapter, never a workspace session.
func TestLiveSmoke(t *testing.T) {
	if os.Getenv("WMUX_V2_LIVE_SMOKE") != "1" {
		t.Skip("requires explicit approval for billed CLI calls")
	}
	for _, provider := range []string{"codex", "claude", "antigravity"} {
		t.Run(provider, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			choice := store.EventModel{Provider: provider}
			out, err := live(ctx, store.EventTeam{Designer: choice, Reviewer: choice}, request{Role: designer, Stage: design}, "Reply with exactly WMUX_OK. Do not use tools.")
			if err != nil {
				t.Fatal(err)
			}
			if strings.TrimSpace(out) != "WMUX_OK" {
				t.Fatal("unexpected response (withheld)")
			}
		})
	}
}
