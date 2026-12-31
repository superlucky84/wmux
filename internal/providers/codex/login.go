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

// Usage is what `account/rateLimits/read` says about ordinary use. Only these fields are read; the answer also
// names the account, which wmux does not keep.
type Usage struct {
	Allowed  bool
	ResetsAt time.Time // when the exhausted window ends (zero when unknown)
}

// ReadUsage asks an app-server for the account's limits. Codex 0.172.0 answers without a model call.
func ReadUsage(ctx context.Context, app *AppServer) (Usage, error) {
	var answer struct {
		Allowed    *bool `json:"ordinaryUsageAllowed"`
		RateLimits struct {
			Primary, Secondary *struct {
				UsedPercent float64 `json:"usedPercent"`
				ResetsAt    int64   `json:"resetsAt"`
			}
		} `json:"rateLimits"`
	}
	if err := app.Call(ctx, "account/rateLimits/read", map[string]any{}, &answer); err != nil {
		return Usage{}, err
	}
	if answer.Allowed == nil {
		return Usage{}, errors.New("rate limit answer without ordinaryUsageAllowed")
	}
	u := Usage{Allowed: *answer.Allowed}
	for _, w := range []*struct {
		UsedPercent float64 `json:"usedPercent"`
		ResetsAt    int64   `json:"resetsAt"`
	}{answer.RateLimits.Primary, answer.RateLimits.Secondary} {
		if !u.Allowed && w != nil && w.UsedPercent >= 100 && w.ResetsAt > 0 {
			if at := time.Unix(w.ResetsAt, 0); u.ResetsAt.IsZero() || at.After(u.ResetsAt) {
				u.ResetsAt = at
			}
		}
	}
	return u, nil
}

// UsageDetail is the line shown for an exhausted limit.
func UsageDetail(u Usage) string {
	if u.ResetsAt.IsZero() {
		return "Codex 사용 한도 소진 · 풀린 뒤 다시 보냅니다"
	}
	return "Codex 사용 한도 소진 · " + u.ResetsAt.Local().Format("01-02 15:04") + "에 풀림"
}

// Login implements providers.LoginChecker with a short cache. A logged-in account whose ordinary use is not allowed
// is usage_limited: delivery waits, joins are allowed. A failed limit check leaves the login state as it is.
func (a *Adapter) Login(ctx context.Context) (providers.LoginState, string) {
	a.mu.Lock()
	if a.login == nil {
		binary := a.Binary
		a.login = &providers.LoginCache{TTL: time.Minute, Check: func(ctx context.Context) (providers.LoginState, string) {
			state, detail := CheckLogin(ctx, binary)
			if state != providers.LoggedIn {
				return state, detail
			}
			app, err := a.server(ctx)
			if err != nil {
				return state, detail
			}
			if usage, err := ReadUsage(ctx, app); err == nil && !usage.Allowed {
				return providers.UsageLimited, UsageDetail(usage)
			}
			return state, detail
		}}
	}
	cache := a.login
	a.mu.Unlock()
	return cache.Get(ctx)
}

func errorsIs(err, target error) bool { return errors.Is(err, target) }

// Models lists the models the account can use, from the owned app-server (no model call).
func (a *Adapter) Models(ctx context.Context) ([]string, error) {
	models, err := a.ModelOptions(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(models))
	for _, m := range models {
		ids = append(ids, m.ID)
	}
	return ids, nil
}

type ModelOption struct {
	ID      string
	Efforts []string
}

func (a *Adapter) ModelOptions(ctx context.Context) ([]ModelOption, error) {
	app, err := a.server(ctx)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Data []struct {
			ID      string `json:"id"`
			Efforts []struct {
				Level string `json:"reasoningEffort"`
			} `json:"supportedReasoningEfforts"`
		} `json:"data"`
	}
	if err := app.Call(ctx, "model/list", map[string]any{"limit": 100, "includeHidden": false}, &answer); err != nil {
		return nil, err
	}
	var models []ModelOption
	for _, m := range answer.Data {
		if m.ID != "" && len(m.ID) <= 200 && !strings.ContainsAny(m.ID, "\r\n\t") {
			option := ModelOption{ID: m.ID}
			for _, effort := range m.Efforts {
				if effort.Level != "" {
					option.Efforts = append(option.Efforts, effort.Level)
				}
			}
			models = append(models, option)
		}
	}
	return models, nil
}
