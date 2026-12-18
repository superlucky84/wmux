package codex

import "testing"

const (
	codexDivider     = "────────────────────────────────────────────────────────────────────────────────"
	codexANSIEmpty   = "  >_ OpenAI Codex (v0.178.0)\n     ~/project/wmux\n\n" + codexDivider + "\n\x1b[1m\x1b[39m›\x1b[0m \x1b[2mAsk Codex to do anything\x1b[0m\n" + codexDivider + "\n  GPT-6.3-Astra medium · ~/project/wmux · Standard · Context 0% used\n  ← for agents · ? for shortcuts\n"
	codexANSICustom  = "  >_ OpenAI Codex (v0.178.0)\n\n" + codexDivider + "\n\x1b[1m\x1b[39m›\x1b[0m \x1b[2mExplain this codebase\x1b[0m\n" + codexDivider + "\n  ← for agents · ? for shortcuts\n"
	codexANSIDraft   = "  >_ OpenAI Codex (v0.178.0)\n\n" + codexDivider + "\n\x1b[1m\x1b[39m›\x1b[0m hello draft\n" + codexDivider + "\n  ← for agents · ? for shortcuts\n"
	codexANSILiteral = "  >_ OpenAI Codex (v0.178.0)\n\n" + codexDivider + "\n\x1b[1m\x1b[39m›\x1b[0m Ask Codex to do anything\n" + codexDivider + "\n  ← for agents · ? for shortcuts\n"
	codexANSIRGB2    = "  >_ OpenAI Codex (v0.178.0)\n\n" + codexDivider + "\n\x1b[1m\x1b[39m›\x1b[0m \x1b[38;2;255;255;255mtyped text\x1b[0m\n" + codexDivider + "\n  ← for agents · ? for shortcuts\n"
	codexShellEmpty  = "  >_ OpenAI Codex (v0.178.0)\n\n" + codexDivider + "\n!\n" + codexDivider + "\n  GPT-6.3-Astra medium · ~/project/wmux · Standard · Context 0% used\n                                                                         Shell mode\n"
	codexShellCmd    = "  >_ OpenAI Codex (v0.178.0)\n\n" + codexDivider + "\n! wmux join --code ABCD1234\n" + codexDivider + "\n  GPT-6.3-Astra medium · ~/project/wmux · Standard · Context 0% used\n                                                                         Shell mode\n"
)

func TestCanAutoPairRecognisesSafeIdleCodexAndBlocksUnsafeStates(t *testing.T) {
	allowed := map[string]string{
		"ansi empty default": codexANSIEmpty,
		"ansi custom dim":    codexANSICustom,
		"ansi blank input":   "  >_ OpenAI Codex (v0.178.0)\n" + codexDivider + "\n\x1b[1m›\x1b[0m \n" + codexDivider + "\n  ? for shortcuts\n",
		"plain default":      "  >_ OpenAI Codex (v0.172.0)\n\n› Ask Codex to do anything\n\n  gpt · ~/proj · Standard\n",
		"plain empty":        "• 이전 대화 완료\n\n" + codexDivider + "\n› \n" + codexDivider + "\n  ← for agents · ? for shortcuts\n",
	}
	for name, screen := range allowed {
		if reason := AutoPairBlockReason(screen); reason != "" {
			t.Errorf("%s: unexpectedly blocked: %s", name, reason)
		}
		if !CanAutoPair(screen) {
			t.Errorf("%s: CanAutoPair = false, want true", name)
		}
	}

	blocked := map[string]string{
		"empty screen":       "",
		"non-codex shell":    "user@host:~/proj$ \n› \n",
		"ansi user draft":    codexANSIDraft,
		"ansi literal text":  codexANSILiteral,
		"ansi rgb2 not dim":  codexANSIRGB2,
		"plain user draft":   "  >_ OpenAI Codex (v0.172.0)\n\n› 로그인 고쳐줘\n\n  ? for shortcuts\n",
		"multiline draft":    "  >_ OpenAI Codex (v0.178.0)\n" + codexDivider + "\n\x1b[1m›\x1b[0m \n  second line draft\n" + codexDivider + "\n  ? for shortcuts\n",
		"trust prompt":       "  >_ OpenAI Codex (v0.178.0)\n  Trust this folder?\n› 1. Yes, trust this folder\n  Press enter to confirm\n",
		"approval prompt":    "  Would you like to run the following command?\n› 1. Yes, proceed (y)\n  Press enter to confirm or esc to cancel\n  ? for shortcuts\n",
		"worktree picker":    "  Where should the new conversation run?\n› 1. Use current Git worktree\n  ? for shortcuts\n",
		"working turn":       "  >_ OpenAI Codex (v0.178.0)\n" + codexDivider + "\n\x1b[1m›\x1b[0m \x1b[2mAsk Codex to do anything\x1b[0m\n" + codexDivider + "\n  ← for agents · esc to interrupt\n",
		"already shell mode": codexShellEmpty,
	}
	for name, screen := range blocked {
		if CanAutoPair(screen) {
			t.Errorf("%s: CanAutoPair = true, want false", name)
		}
	}
}

func TestInShellModeAndShellLineContains(t *testing.T) {
	if !InShellMode(codexShellEmpty) {
		t.Fatal("empty shell mode not detected")
	}
	if InShellMode(codexANSIEmpty) {
		t.Fatal("normal composer mistaken for shell mode")
	}
	if InShellMode(codexShellCmd) {
		t.Fatal("populated shell line mistaken for empty shell mode")
	}
	if InShellMode("  >_ OpenAI Codex\n" + codexDivider + "\n› draft!\n" + codexDivider + "\n  ? for shortcuts\n") {
		t.Fatal("draft ending with ! mistaken for shell mode")
	}
	if !ShellLineContains(codexShellCmd, "ABCD1234") {
		t.Fatal("code in shell composer not detected")
	}
	wrapped := "  >_ OpenAI Codex\n" + codexDivider + "\n! WMUX_HOME=/tmp/h wmux join --code\n  ABCD1234\n" + codexDivider + "\n  Shell mode\n"
	if !ShellLineContains(wrapped, "ABCD1234") {
		t.Fatal("wrapped code in shell composer not detected")
	}
	if ShellLineContains("  >_ OpenAI Codex\n"+codexDivider+"\n› ! wmux join --code ABCD1234\n"+codexDivider+"\n  ? for shortcuts\n", "ABCD1234") {
		t.Fatal("chevron composer mistaken for shell mode command")
	}
}
