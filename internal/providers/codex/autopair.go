package codex

import (
	"strconv"
	"strings"
	"unicode"
)

// AutoPairBlockReason inspects a Codex pane screen (captured with ANSI escapes via `tmux capture-pane -p -e -J`, or
// plain text) and returns "" only when it is safe to trigger local `!` shell mode for automatic one-time pairing.
// Any user draft, trust/approval/picker prompt, active turn, or unrecognized screen returns a non-empty reason so
// wmux leaves the pane untouched and falls back to the manual pairing code.
func AutoPairBlockReason(raw string) string {
	rawLines := strings.Split(strings.TrimRight(raw, "\n"), "\n")
	plainLines := make([]string, len(rawLines))
	for i, l := range rawLines {
		plainLines[i] = stripANSI(l)
	}
	plain := strings.Join(plainLines, "\n")
	if strings.TrimSpace(plain) == "" {
		return "empty screen"
	}
	if reason := blockingPromptReason(plain); reason != "" {
		return reason
	}
	if statusLineSays(plain, "esc to interrupt") {
		return "turn in progress"
	}
	if statusLineSays(plain, "Shell mode") {
		return "already in shell mode"
	}
	if !looksLikeCodexTUI(plain) {
		return "codex TUI not ready"
	}
	composerIdx := findComposerLine(plainLines)
	if composerIdx < 0 {
		return "composer prompt not found"
	}
	if isNumberedChoice(plainLines[composerIdx]) {
		return "selection menu active"
	}
	if hasMultilineDraft(plainLines, composerIdx) {
		return "multi-line draft in composer"
	}
	if !isEmptyComposer(rawLines[composerIdx], plainLines[composerIdx]) {
		return "draft text in composer"
	}
	return ""
}

// CanAutoPair reports whether the pane shows an idle Codex TUI with an empty composer ready for `!` shell mode.
func CanAutoPair(raw string) bool {
	return AutoPairBlockReason(raw) == ""
}

// BlockingPromptShown reports a trust, approval, or modal confirmation prompt that requires user interaction.
func BlockingPromptShown(raw string) bool {
	return blockingPromptReason(stripANSI(raw)) != ""
}

// InShellMode reports whether the Codex TUI has switched into empty local `!` shell mode (after sending `!` to an
// empty composer). Confirming this before sending the join command guarantees a race with user typing can never
// submit anything to the model.
func InShellMode(raw string) bool {
	plain := stripANSI(raw)
	if strings.TrimSpace(plain) == "" || blockingPromptReason(plain) != "" || statusLineSays(plain, "esc to interrupt") {
		return false
	}
	lines := strings.Split(strings.TrimRight(plain, "\n"), "\n")
	bangIdx := findShellComposerLine(lines)
	if bangIdx < 0 {
		return false
	}
	// If a `›` prompt still appears below the `!` line, we are not in shell mode.
	if idx := findComposerLine(lines); idx > bangIdx {
		return false
	}
	trimmed := strings.TrimSpace(lines[bangIdx])
	if trimmed != "!" {
		return false
	}
	if statusLineSays(plain, "Shell mode") {
		return true
	}
	// Older Codex builds may omit the "Shell mode" footer label while still replacing `›` with `!`.
	return findComposerLine(lines) < 0
}

// ShellLineContains reports whether Codex is in `!` shell mode and the shell composer currently holds token (the
// one-time pairing code). Checking this before pressing Enter ensures the exact join command is queued locally.
func ShellLineContains(raw, token string) bool {
	if token == "" {
		return false
	}
	plain := stripANSI(raw)
	if blockingPromptReason(plain) != "" || statusLineSays(plain, "esc to interrupt") {
		return false
	}
	lines := strings.Split(strings.TrimRight(plain, "\n"), "\n")
	bangIdx := findShellComposerLine(lines)
	if bangIdx < 0 {
		return false
	}
	if idx := findComposerLine(lines); idx > bangIdx {
		return false
	}
	var b strings.Builder
	for i := bangIdx; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if i > bangIdx && (trimmed == "" || isDividerLine(trimmed)) {
			break
		}
		b.WriteString(trimmed)
	}
	return strings.Contains(b.String(), token)
}

func blockingPromptReason(plain string) string {
	if ApprovalShown(plain) {
		return "approval prompt visible"
	}
	tail := lastNonEmptyLines(plain, 20)
	lower := strings.ToLower(strings.Join(tail, "\n"))
	switch {
	case strings.Contains(lower, "trust this folder"), strings.Contains(lower, "do you trust"):
		return "trust prompt visible"
	case strings.Contains(lower, "press enter to confirm"),
		strings.Contains(lower, "esc to cancel"),
		strings.Contains(lower, "where should the new conversation run"),
		strings.Contains(lower, "where should the forked conversation run"):
		return "confirmation prompt visible"
	}
	return ""
}

func looksLikeCodexTUI(plain string) bool {
	if strings.Contains(plain, "OpenAI Codex") ||
		strings.Contains(plain, "? for shortcuts") ||
		strings.Contains(plain, "← for agents") ||
		strings.Contains(plain, "Ask Codex to do anything") {
		return true
	}
	return strings.Contains(plain, "Context ") && strings.Contains(plain, "% used")
}

// findComposerLine returns the index of the bottom-most `›` prompt line within the last 12 non-empty lines.
func findComposerLine(plainLines []string) int {
	seen := 0
	for i := len(plainLines) - 1; i >= 0 && seen < 12; i-- {
		trimmed := strings.TrimSpace(plainLines[i])
		if trimmed == "" {
			continue
		}
		seen++
		if strings.HasPrefix(trimmed, "›") {
			return i
		}
	}
	return -1
}

// findShellComposerLine returns the index of the bottom-most `!` shell-mode prompt line within the last 12 non-empty lines.
func findShellComposerLine(plainLines []string) int {
	seen := 0
	for i := len(plainLines) - 1; i >= 0 && seen < 12; i-- {
		trimmed := strings.TrimSpace(plainLines[i])
		if trimmed == "" {
			continue
		}
		seen++
		if strings.HasPrefix(trimmed, "!") {
			return i
		}
	}
	return -1
}

func isNumberedChoice(plainLine string) bool {
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(plainLine), "›"))
	if rest == "" {
		return false
	}
	i := 0
	for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
		i++
	}
	return i > 0 && i < len(rest) && rest[i] == '.'
}

func isDividerLine(trimmed string) bool {
	return strings.Count(trimmed, "─") >= 10
}

// hasMultilineDraft detects continuation lines inside a bordered composer box (e.g. a leading newline before text).
func hasMultilineDraft(plainLines []string, composerIdx int) bool {
	hasBorder := false
	for i := composerIdx - 1; i >= 0 && i >= composerIdx-3; i-- {
		if isDividerLine(strings.TrimSpace(plainLines[i])) {
			hasBorder = true
			break
		}
	}
	if !hasBorder {
		return false
	}
	for i := composerIdx + 1; i < len(plainLines); i++ {
		trimmed := strings.TrimSpace(plainLines[i])
		if isDividerLine(trimmed) {
			return false
		}
		if trimmed != "" {
			return true
		}
	}
	return false
}

// isEmptyComposer reports whether the composer line contains no user-typed text.
// When ANSI escape sequences are present (tmux `capture-pane -p -e`), Codex renders any placeholder hint with SGR dim
// (`\x1b[2m`), whereas user input is never dim. When plain text has no escapes, only an empty prompt or the default
// "Ask Codex to do anything" placeholder counts as empty.
func isEmptyComposer(rawLine, plainLine string) bool {
	if !strings.Contains(rawLine, "\x1b[") {
		rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(plainLine), "›"))
		return rest == "" || rest == "Ask Codex to do anything"
	}
	dim := false
	afterPrompt := false
	i := 0
	for i < len(rawLine) {
		if rawLine[i] == '\x1b' {
			next, isSGR, params := consumeEscape(rawLine, i)
			if isSGR {
				dim = applyDimSGR(dim, params)
			}
			i = next
			continue
		}
		// Decode UTF-8 rune.
		r, size := decodeRune(rawLine[i:])
		i += size
		if !afterPrompt {
			if r == '›' {
				afterPrompt = true
			}
			continue
		}
		if unicode.IsSpace(r) {
			continue
		}
		if !dim {
			return false
		}
	}
	return afterPrompt
}

func lastNonEmptyLines(plain string, limit int) []string {
	lines := strings.Split(plain, "\n")
	out := make([]string, 0, limit)
	for i := len(lines) - 1; i >= 0 && len(out) < limit; i-- {
		if t := strings.TrimSpace(lines[i]); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// stripANSI removes CSI, OSC, and simple ESC sequences from s.
func stripANSI(s string) string {
	if !strings.ContainsRune(s, '\x1b') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == '\x1b' {
			next, _, _ := consumeEscape(s, i)
			i = next
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// consumeEscape advances past an escape sequence starting at s[i] == '\x1b'.
// If it is a CSI SGR sequence (`\x1b[...m`), isSGR is true and params is the substring between `[` and `m`.
func consumeEscape(s string, i int) (next int, isSGR bool, params string) {
	if i+1 >= len(s) {
		return len(s), false, ""
	}
	switch s[i+1] {
	case '[': // CSI: ESC [ <params> <final byte 0x40..0x7E>
		j := i + 2
		for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
			j++
		}
		if j >= len(s) {
			return len(s), false, ""
		}
		if s[j] == 'm' {
			return j + 1, true, s[i+2 : j]
		}
		return j + 1, false, ""
	case ']': // OSC: ESC ] ... (BEL or ST)
		j := i + 2
		for j < len(s) {
			if s[j] == '\x07' {
				return j + 1, false, ""
			}
			if s[j] == '\x1b' && j+1 < len(s) && s[j+1] == '\\' {
				return j + 2, false, ""
			}
			j++
		}
		return len(s), false, ""
	default:
		return i + 2, false, ""
	}
}

func applyDimSGR(dim bool, params string) bool {
	if params == "" {
		return false // ESC[m resets all attributes
	}
	parts := strings.Split(params, ";")
	for idx := 0; idx < len(parts); idx++ {
		if parts[idx] == "" {
			dim = false
			continue
		}
		n, err := strconv.Atoi(parts[idx])
		if err != nil {
			continue
		}
		switch n {
		case 0, 22:
			dim = false
		case 2:
			dim = true
		case 38, 48:
			// Skip extended color arguments (38;5;N or 38;2;R;G;B) so a color component `2` is never mistaken for dim.
			if idx+1 < len(parts) {
				switch parts[idx+1] {
				case "5":
					idx += 2
				case "2":
					idx += 4
				}
			}
		}
	}
	return dim
}

func decodeRune(s string) (rune, int) {
	for _, r := range s {
		return r, len(string(r))
	}
	return 0, 1
}
