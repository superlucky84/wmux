// Package antigravity adapts the Antigravity CLI (agy).
package antigravity

import (
	"errors"
	"fmt"
	"regexp"
)

// ConversationEnv is set by Antigravity in the environment of commands it runs for the model. Phase 0 found it
// missing in user `!` shell commands of 1.5.1, so a join from a plain shell may have no evidence.
const ConversationEnv = "ANTIGRAVITY_CONVERSATION_ID"

// ErrIdentity reports a missing or malformed conversation ID.
var ErrIdentity = errors.New("antigravity conversation identity not verified")

var idPattern = regexp.MustCompile(`^[0-9a-fA-F-]{16,64}$`)

// ConversationFromEnv reads the conversation ID a join command inherited from its Antigravity parent.
func ConversationFromEnv(env map[string]string) (string, error) {
	id := env[ConversationEnv]
	if !idPattern.MatchString(id) {
		return "", fmt.Errorf("%w: %s=%q", ErrIdentity, ConversationEnv, id)
	}
	return id, nil
}
