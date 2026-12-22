package antigravity

import (
	"os"
	"strings"
	"testing"
)

// Screens measured on Antigravity 1.6.1 in default mode (2026-12-22), with the banner, account and path removed.
func TestApprovalShownOnMeasuredPrompts(t *testing.T) {
	for _, name := range []string{"screen-command-permission-1.6.1.txt", "screen-edit-permission-1.6.1.txt"} {
		raw, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if !ApprovalShown(string(raw)) {
			t.Fatalf("%s: permission prompt not seen", name)
		}
		if ScreenPromptReason(string(raw)) == "" {
			t.Fatalf("%s: delivery guard does not see the prompt", name)
		}
	}
}

func TestApprovalShownIgnoresWorkAndReplies(t *testing.T) {
	trust := "Antigravity CLI requires permission to read, edit, and execute files here.\n\n> Yes, I trust this folder\n  No, exit\n\n  ↑/↓ Navigate · enter Confirm\n"
	if !ApprovalShown(trust) {
		t.Fatal("folder trust prompt not seen")
	}
	for name, screen := range map[string]string{
		"working": "> do it\n● Ran (go test ./...) (ctrl+o to expand)\n⠋ Working… esc to interrupt\n",
		// A reply that lists choices for the user is a question, not a permission prompt: no footer.
		"reply with choices": "> what next?\n  Pick one:\n  1. Yes, release now\n  2. No, wait\n────\n>\n────\n? for shortcuts   Gemini Neon · high\n",
		"footer only":        "● Ran (sleep 5)\nesc to cancel   Gemini Neon · high\n",
		"numbered other":     "  1. Yesterday's log\n  2. Notes\nesc to cancel\n",
	} {
		if ApprovalShown(screen) {
			t.Fatalf("%s: seen as a permission prompt", name)
		}
	}
	if !strings.Contains(ScreenPromptReason(trust), "권한") {
		t.Fatal("trust prompt reason")
	}
}
