// Package codex adapts the Codex CLI.
package codex

import (
	"errors"
	"fmt"
	"regexp"
)

// ThreadEnv is set by the Codex CLI in the environment of commands it runs, including user shell commands.
const ThreadEnv = "CODEX_THREAD_ID"

// ErrIdentity reports a missing or malformed thread ID.
var ErrIdentity = errors.New("codex thread identity not verified")

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ThreadFromEnv reads the thread ID a join command inherited from its Codex CLI parent. A pane invited from the
// tower has no such evidence; its thread stays unknown until the user joins from inside the CLI.
func ThreadFromEnv(env map[string]string) (string, error) {
	id := env[ThreadEnv]
	if !uuidPattern.MatchString(id) {
		return "", fmt.Errorf("%w: %s=%q", ErrIdentity, ThreadEnv, id)
	}
	return id, nil
}
