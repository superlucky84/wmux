// Package daemon runs the control plane: recovery on start, the local socket, and the dispatcher loop. It does not
// depend on the main agent executor or on any client staying connected.
package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/transport"
)

// MainStatus reports the main agent executor. It is informational: a missing or failed executor never stops the
// daemon, direct instructions or registered rules (RQ-36).
type MainStatus func() string

// Daemon is one user's control-plane process.
type Daemon struct {
	Home     string
	Adapters map[string]controller.Adapter
	// Interval is how often the dispatcher runs without a wake-up.
	Interval time.Duration
	Main     MainStatus
	Version  string

	ready    chan struct{}
	once     sync.Once
	server   *transport.Server
	svc      *controller.Service
	recovery controller.RecoveryReport
}

// Ready is closed once recovery finished and the socket accepts connections.
func (d *Daemon) Ready() <-chan struct{} {
	d.once.Do(func() { d.ready = make(chan struct{}) })
	return d.ready
}

// Service is the control-plane service of a running daemon (for in-process adapters and tests).
func (d *Daemon) Service() *controller.Service { return d.svc }

// Notify wakes clients and the dispatcher after a change made outside a client request.
func (d *Daemon) Notify() {
	if d.server != nil {
		d.server.Notify()
	}
}

// Run opens the store, recovers, serves the socket and dispatches until ctx ends.
func (d *Daemon) Run(ctx context.Context) error {
	d.Ready()
	ready := d.ready
	if d.Interval <= 0 {
		d.Interval = 500 * time.Millisecond
	}
	if d.Main == nil {
		d.Main = func() string { return "unavailable: main agent executor is not part of Phase 1" }
	}
	db, err := store.Open(ctx, d.Home)
	if err != nil {
		return err
	}
	defer db.Close()
	d.svc = controller.New(db.DB())
	// Recovery runs before the socket opens, so no client can trigger a dispatch first.
	if d.recovery, err = d.svc.Recover(ctx, d.Adapters); err != nil {
		return fmt.Errorf("recover: %w", err)
	}
	h := &handler{d: d}
	server, err := transport.Listen(d.Home, h)
	if err != nil {
		return err
	}
	d.server = server
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(ctx) }()
	close(ready)
	dispatcher := d.svc.NewDispatcher(d.Adapters)
	ticker := time.NewTicker(d.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			server.Close()
			<-serveErr
			return nil
		case err := <-serveErr:
			return err
		case <-ticker.C:
			// A pass is never cut off half way: shutdown is checked between passes, and Submit is bounded by the
			// dispatcher timeout.
			report, err := dispatcher.RunOnce(context.WithoutCancel(ctx))
			if err != nil {
				// A failed pass leaves attempts as they are; the next start's recovery settles them.
				return fmt.Errorf("dispatch: %w", err)
			}
			if len(report.Attempts) > 0 {
				server.Notify()
			}
		}
	}
}

type codedError struct {
	code string
	err  error
}

func (e codedError) Error() string { return e.err.Error() }
func (e codedError) Unwrap() error { return e.err }
func (e codedError) Code() string  { return e.code }

func coded(err error) error {
	if err == nil {
		return nil
	}
	for _, pair := range []struct {
		target error
		code   string
	}{
		{controller.ErrNotFound, "not_found"}, {controller.ErrOutOfScope, "out_of_scope"},
		{controller.ErrStaleMembership, "stale_membership"}, {controller.ErrPolicy, "policy"},
		{controller.ErrRevisionConflict, "revision_conflict"}, {controller.ErrAlreadyHanded, "already_handed"},
		{controller.ErrInvalid, "invalid"}, {controller.ErrAliasInUse, "alias_in_use"},
		{controller.ErrTransition, "transition"}, {controller.ErrCompletionEvidence, "completion_evidence"},
	} {
		if errors.Is(err, pair.target) {
			return codedError{code: pair.code, err: err}
		}
	}
	return err
}

var errInvalidParams = fmt.Errorf("%w: params", controller.ErrInvalid)

func decode(params json.RawMessage, out any) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(params, &fields); err != nil {
		return fmt.Errorf("%w: %v", errInvalidParams, err)
	}
	// The origin of an instruction comes from the method, never from the request body.
	if _, ok := fields["origin"]; ok {
		return fmt.Errorf("%w: origin is decided by the daemon", controller.ErrInvalid)
	}
	if err := json.Unmarshal(params, out); err != nil {
		return fmt.Errorf("%w: %v", errInvalidParams, err)
	}
	return nil
}
