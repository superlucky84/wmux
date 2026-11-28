package providers

import (
	"context"
	"sync"
	"time"
)

// LoginState is whether the CLI's own login is usable. wmux never logs in for the user and never reads credentials
// (RQ-43); it only runs the CLI's status command.
type LoginState string

// The names follow DESIGN 10.1. usage_limited is read for Codex from its own account answer (no model call).
const (
	LoggedIn     LoginState = "ready"
	NotLoggedIn  LoginState = "logged_out"
	NotInstalled LoginState = "not_installed"
	UsageLimited LoginState = "usage_limited"
	LoginUnknown LoginState = "unknown"
)

// LoginChecker reports the CLI's login state.
type LoginChecker interface {
	Login(ctx context.Context) (LoginState, string)
}

// LoginCache remembers a check for a short time so readiness checks do not run the CLI on every pass.
type LoginCache struct {
	TTL   time.Duration
	Check func(ctx context.Context) (LoginState, string)

	mu     sync.Mutex
	at     time.Time
	state  LoginState
	detail string
}

// Get returns the cached state, checking again after the TTL.
func (c *LoginCache) Get(ctx context.Context) (LoginState, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state != "" && time.Since(c.at) < c.TTL {
		return c.state, c.detail
	}
	c.state, c.detail = c.Check(ctx)
	c.at = time.Now()
	return c.state, c.detail
}
