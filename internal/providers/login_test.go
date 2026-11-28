package providers_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/superlucky84/wmux/internal/providers"
	"github.com/superlucky84/wmux/internal/providers/claude"
	"github.com/superlucky84/wmux/internal/providers/codex"
)

func script(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cli")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoginStatusIsReadFromTheCLIOnly(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name  string
		check func() (providers.LoginState, string)
		want  providers.LoginState
	}{
		{"codex logged in", func() (providers.LoginState, string) {
			return codex.CheckLogin(ctx, script(t, `echo "Logged in using ChatGPT"`))
		}, providers.LoggedIn},
		{"codex logged out", func() (providers.LoginState, string) {
			return codex.CheckLogin(ctx, script(t, `echo "Not logged in"; exit 1`))
		}, providers.NotLoggedIn},
		{"codex missing", func() (providers.LoginState, string) {
			return codex.CheckLogin(ctx, filepath.Join(t.TempDir(), "absent"))
		}, providers.NotInstalled},
		{"claude missing", func() (providers.LoginState, string) {
			return claude.CheckLogin(ctx, filepath.Join(t.TempDir(), "absent"))
		}, providers.NotInstalled},
		{"claude logged in", func() (providers.LoginState, string) {
			return claude.CheckLogin(ctx, script(t, `echo '{"loggedIn": true, "email": "someone@example.com"}'`))
		}, providers.LoggedIn},
		{"claude logged out", func() (providers.LoginState, string) {
			return claude.CheckLogin(ctx, script(t, `echo '{"loggedIn": false}'; exit 1`))
		}, providers.NotLoggedIn},
		{"claude garbage", func() (providers.LoginState, string) {
			return claude.CheckLogin(ctx, script(t, `echo "something else"`))
		}, providers.LoginUnknown},
	}
	for _, c := range cases {
		if got, detail := c.check(); got != c.want {
			t.Errorf("%s: %s (%s), want %s", c.name, got, detail, c.want)
		}
	}
}

func TestLoginCacheRunsTheCheckOncePerTTL(t *testing.T) {
	calls := 0
	cache := &providers.LoginCache{TTL: 1 << 40, Check: func(context.Context) (providers.LoginState, string) {
		calls++
		return providers.LoggedIn, ""
	}}
	cache.Get(context.Background())
	cache.Get(context.Background())
	if calls != 1 {
		t.Fatalf("checked %d times", calls)
	}
}
