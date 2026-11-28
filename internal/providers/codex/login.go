package codex

import (
	"context"
	"errors"
	"io/fs"
	"os/exec"
	"strings"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
)

// CheckLogin runs `codex login status`: exit 0 with "Logged in" is ready, a non-zero exit is logged out, and a
// missing executable is not installed.
func CheckLogin(ctx context.Context, binary string) (providers.LoginState, string) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, "login", "status").CombinedOutput()
	text := strings.TrimSpace(string(out))
	var exit *exec.ExitError
	switch {
	case err == nil && strings.Contains(text, "Logged in"):
		return providers.LoggedIn, "codex login status: logged in"
	case err == nil:
		return providers.LoginUnknown, "codex login status gave an unexpected answer"
	case errorsAs(err, &exit):
		return providers.NotLoggedIn, "codex login status: not logged in (run `codex login` in a terminal)"
	case errorsIs(err, exec.ErrNotFound) || errorsIs(err, fs.ErrNotExist):
		return providers.NotInstalled, "codex is not installed"
	}
	return providers.LoginUnknown, "codex login status did not run: " + err.Error()
}

// Login implements providers.LoginChecker with a short cache.
func (a *Adapter) Login(ctx context.Context) (providers.LoginState, string) {
	a.mu.Lock()
	if a.login == nil {
		binary := a.Binary
		a.login = &providers.LoginCache{TTL: time.Minute, Check: func(ctx context.Context) (providers.LoginState, string) {
			return CheckLogin(ctx, binary)
		}}
	}
	cache := a.login
	a.mu.Unlock()
	return cache.Get(ctx)
}

func errorsIs(err, target error) bool { return errors.Is(err, target) }
