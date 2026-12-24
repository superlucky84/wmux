package providers

import (
	"context"
	"fmt"
	"math"
	"time"
)

// Usage windows wmux names itself. A provider's other window lengths keep a plain duration such as "3d".
const (
	WindowFiveHours = "5h"
	WindowWeekly    = "weekly"
)

// LimitWindow is what is left of one usage limit of the account.
type LimitWindow struct {
	// Group names the models that share the limit when a provider has several groups ("" otherwise).
	Group     string  `json:"group,omitempty"`
	Window    string  `json:"window"`
	Remaining float64 `json:"remaining_percent"` // 0 to 100
	// ResetsAt is when the window starts again; nil when the provider does not say (for example an unused window).
	ResetsAt *time.Time `json:"resets_at,omitempty"`
}

// UsageReader reads the account's limits through the CLI's own interface: no model call, no credentials.
type UsageReader interface {
	Usage(ctx context.Context) ([]LimitWindow, error)
}

// LastUsageReader is for a CLI that hands its limits over by itself: reading them is a look at the last values, with the
// time they were handed over.
type LastUsageReader interface {
	LastUsage(now time.Time) ([]LimitWindow, time.Time, error)
}

// UsageState says why a provider's limits are or are not shown.
type UsageState string

const (
	UsageOK           UsageState = "ok"
	UsagePending      UsageState = "pending"
	UsageNotInstalled UsageState = "not_installed"
	UsageLoggedOut    UsageState = "logged_out"
	UsageUnsupported  UsageState = "unsupported"
	UsageFailed       UsageState = "failed"
	UsageOff          UsageState = "off"     // the user has not turned it on
	UsageWaiting      UsageState = "waiting" // turned on, and the CLI has not handed anything over yet
)

// UsageError is a failed read with the state to show. Any other error is UsageFailed.
type UsageError struct {
	State  UsageState
	Detail string
}

func (e *UsageError) Error() string { return e.Detail }

// WindowOf names a window of the given length in minutes.
func WindowOf(minutes int64) string {
	switch {
	case minutes == 5*60:
		return WindowFiveHours
	case minutes == 7*24*60:
		return WindowWeekly
	case minutes%(24*60) == 0:
		return fmt.Sprintf("%dd", minutes/(24*60))
	case minutes%60 == 0:
		return fmt.Sprintf("%dh", minutes/60)
	}
	return fmt.Sprintf("%dm", minutes)
}

// Percent keeps a provider's percentage inside 0..100. ok is false for a value that is not a number.
func Percent(v float64) (percent float64, ok bool) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return min(100, max(0, v)), true
}
