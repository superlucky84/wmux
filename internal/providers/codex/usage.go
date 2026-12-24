package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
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
	var answer struct {
		RateLimits struct {
			Primary   *rateWindow `json:"primary"`
			Secondary *rateWindow `json:"secondary"`
		} `json:"rateLimits"`
	}
	if err := app.Call(ctx, "account/rateLimits/read", map[string]any{}, &answer); err != nil {
		return nil, err
	}
	list := limitWindows(answer.RateLimits.Primary, answer.RateLimits.Secondary)
	if len(list) == 0 {
		return nil, &providers.UsageError{State: providers.UsageUnsupported, Detail: "이 계정에는 Codex가 알려 주는 5시간·주간 한도가 없습니다"}
	}
	return list, nil
}

// rateWindow is a limit as the app-server writes it, and recordedWindow as a rollout does.
type rateWindow struct {
	UsedPercent *float64 `json:"usedPercent"`
	Minutes     int64    `json:"windowDurationMins"`
	ResetsAt    int64    `json:"resetsAt"`
}

type recordedWindow struct {
	UsedPercent *float64 `json:"used_percent"`
	Minutes     int64    `json:"window_minutes"`
	ResetsAt    int64    `json:"resets_at"`
}

func limitWindows(windows ...*rateWindow) []providers.LimitWindow {
	var list []providers.LimitWindow
	for _, w := range windows {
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
	return list
}

// A rollout has the limits after every answer, so the last ones are near its end. Only that much is read, in steps.
const (
	usageTailStep = 512 << 10
	usageTailMax  = 8 << 20
)

type usageTail struct {
	size    int64
	reading providers.UsageReading // without windows when the record has none
}

// SessionUsage implements providers.SessionUsageReader with the rollout of each thread: the limits of the account that
// session uses, whichever account is signed in now.
func (a *Adapter) SessionUsage(threads []string, _ time.Time) ([]providers.UsageReading, error) {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()
	tails := map[string]usageTail{}
	var list []providers.UsageReading
	for _, thread := range threads {
		path, err := FindRollout(a.Home, thread)
		if err != nil {
			continue // no answer yet
		}
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		tail, ok := a.usageTails[path]
		if !ok || tail.size != info.Size() {
			tail = usageTail{size: info.Size()}
			if tail.reading, err = lastLimits(path, info.Size()); err != nil {
				continue
			}
			tail.reading.Conversation = thread
		}
		tails[path] = tail
		if len(tail.reading.Windows) > 0 {
			list = append(list, tail.reading)
		}
	}
	a.usageTails = tails
	return list, nil
}

func lastLimits(path string, size int64) (providers.UsageReading, error) {
	file, err := os.Open(path)
	if err != nil {
		return providers.UsageReading{}, err
	}
	defer file.Close()
	var rest []byte // the start of a line whose beginning is before what was read
	for end := size; end > 0 && size-end < usageTailMax; {
		start := max(0, end-usageTailStep)
		chunk := make([]byte, end-start, int(end-start)+len(rest))
		if _, err := file.ReadAt(chunk, start); err != nil && !errors.Is(err, io.EOF) {
			return providers.UsageReading{}, err
		}
		chunk = append(chunk, rest...)
		for {
			i := bytes.LastIndexByte(chunk, '\n')
			if i < 0 && start > 0 {
				break
			}
			if reading, ok := parseLimits(chunk[i+1:]); ok {
				return reading, nil
			}
			if i < 0 {
				break
			}
			chunk = chunk[:i]
		}
		rest, end = chunk, start
	}
	return providers.UsageReading{}, nil
}

func parseLimits(line []byte) (providers.UsageReading, bool) {
	if !bytes.Contains(line, []byte(`"token_count"`)) {
		return providers.UsageReading{}, false
	}
	var l struct {
		Timestamp time.Time `json:"timestamp"`
		Type      string    `json:"type"`
		Payload   struct {
			Type       string `json:"type"`
			RateLimits *struct {
				ID        string          `json:"limit_id"`
				Primary   *recordedWindow `json:"primary"`
				Secondary *recordedWindow `json:"secondary"`
			} `json:"rate_limits"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &l) != nil || l.Type != "event_msg" || l.Payload.Type != "token_count" || l.Payload.RateLimits == nil {
		return providers.UsageReading{}, false
	}
	// Another ID is a separate limit of one model; the account's own is "codex" (0.180.0), or unnamed before that.
	limits := l.Payload.RateLimits
	if limits.ID != "" && limits.ID != "codex" {
		return providers.UsageReading{}, false
	}
	windows := limitWindows((*rateWindow)(limits.Primary), (*rateWindow)(limits.Secondary))
	return providers.UsageReading{Windows: windows, At: l.Timestamp.UTC()}, len(windows) > 0 && !l.Timestamp.IsZero()
}
