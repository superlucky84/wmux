package main

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/superlucky84/wmux/internal/store"
	"github.com/superlucky84/wmux/internal/tui"
)

// runUsage shows what is left of each service's limits. It waits for the reads it starts, unlike the tower screen.
func runUsage(args []string, out io.Writer) error {
	asJSON := len(args) == 1 && args[0] == "--json"
	if len(args) > 0 && !asJSON {
		return errors.New("사용법: wmux usage [--json]")
	}
	home, err := store.DefaultHome()
	if err != nil {
		return err
	}
	client, err := connect(home)
	if err != nil {
		return err
	}
	defer client.Close()
	var list []tui.UsageStatus
	if err := callDaemonFor(client, time.Minute, "usage.get", map[string]any{"fresh": true, "wait": true}, &list); err != nil {
		return err
	}
	if asJSON {
		return writeJSON(out, list)
	}
	_, err = fmt.Fprint(out, tui.UsageText(list, time.Now(), "", true))
	return err
}
