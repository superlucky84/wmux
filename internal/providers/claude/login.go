package claude

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os/exec"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
)

// CheckLogin runs `claude auth status` and reads only its loggedIn field (the answer also names the account, which
// wmux does not keep).
func CheckLogin(ctx context.Context, binary string) (providers.LoginState, string) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, "auth", "status").Output()
	var status struct {
		LoggedIn *bool `json:"loggedIn"`
	}
	if json.Unmarshal(out, &status) != nil || status.LoggedIn == nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			return providers.NotInstalled, "claude is not installed"
		}
		if err != nil {
			return providers.LoginUnknown, "claude auth status did not run: " + err.Error()
		}
		return providers.LoginUnknown, "claude auth status gave an unexpected answer"
	}
	if *status.LoggedIn {
		return providers.LoggedIn, "claude auth status: logged in"
	}
	return providers.NotLoggedIn, "claude auth status: not logged in (run `claude auth login` in a terminal)"
}

// Login implements providers.LoginChecker with a short cache.
func (a *Adapter) Login(ctx context.Context) (providers.LoginState, string) {
	a.loginM.Lock()
	if a.login == nil {
		binary := a.Binary
		if binary == "" {
			binary = "claude"
		}
		a.login = &providers.LoginCache{TTL: time.Minute, Check: func(ctx context.Context) (providers.LoginState, string) {
			return CheckLogin(ctx, binary)
		}}
	}
	cache := a.login
	a.loginM.Unlock()
	return cache.Get(ctx)
}
