package codex

import (
	"context"
	"time"

	"github.com/superlucky84/wmux/internal/providers"
)

// Usage implements providers.UsageReader with the app-server's `account/rateLimits/read` (no model call). Only the
// window fields are decoded: the answer also names the account, which wmux does not keep.
//
// It starts an app-server of its own for each read: a running one keeps the login it started with, so the shared one
// would go on showing the old account after a `codex login`.
func (a *Adapter) Usage(ctx context.Context) ([]providers.LimitWindow, error) {
	switch state, detail := a.Login(ctx); state {
	case providers.NotInstalled:
		return nil, &providers.UsageError{State: providers.UsageNotInstalled, Detail: detail}
	case providers.NotLoggedIn:
		return nil, &providers.UsageError{State: providers.UsageLoggedOut, Detail: detail}
	}
	app, err := StartAppServer(ctx, a.Binary, a.Dir)
	if err != nil {
		return nil, err
	}
	defer app.Close()
	type window struct {
		UsedPercent *float64 `json:"usedPercent"`
		Minutes     int64    `json:"windowDurationMins"`
		ResetsAt    int64    `json:"resetsAt"`
	}
	var answer struct {
		RateLimits struct {
			Primary   *window `json:"primary"`
			Secondary *window `json:"secondary"`
		} `json:"rateLimits"`
	}
	if err := app.Call(ctx, "account/rateLimits/read", map[string]any{}, &answer); err != nil {
		return nil, err
	}
	var list []providers.LimitWindow
	for _, w := range []*window{answer.RateLimits.Primary, answer.RateLimits.Secondary} {
		if w == nil || w.UsedPercent == nil || w.Minutes <= 0 {
			continue
		}
		remaining, ok := providers.Percent(100 - *w.UsedPercent)
		if !ok {
			continue
		}
		l := providers.LimitWindow{Window: providers.WindowOf(w.Minutes), Remaining: remaining}
		if w.ResetsAt > 0 {
			at := time.Unix(w.ResetsAt, 0).UTC()
			l.ResetsAt = &at
		}
		list = append(list, l)
	}
	if len(list) == 0 {
		return nil, &providers.UsageError{State: providers.UsageUnsupported, Detail: "이 계정에는 Codex가 알려 주는 5시간·주간 한도가 없습니다"}
	}
	return list, nil
}
