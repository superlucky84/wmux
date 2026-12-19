package tui

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

// koreanToQWERTY maps 2-Set Korean (두벌식) Jamo (both Compatibility Jamo U+3131..U+3163 and
// Choseong/Jungseong U+1100..U+1175) to the physical QWERTY Latin key so shortcuts work
// regardless of whether macOS input source is Korean or English.
var koreanToQWERTY = map[rune]rune{
	// Compatibility Jamo (U+3131..U+3163)
	'ㅂ': 'q', 'ㅃ': 'Q', 'ㅈ': 'w', 'ㅉ': 'W', 'ㄷ': 'e', 'ㄸ': 'E', 'ㄱ': 'r', 'ㄲ': 'R', 'ㅅ': 't', 'ㅆ': 'T',
	'ㅁ': 'a', 'ㄴ': 's', 'ㅇ': 'd', 'ㄹ': 'f', 'ㅎ': 'g',
	'ㅋ': 'z', 'ㅌ': 'x', 'ㅊ': 'c', 'ㅍ': 'v',
	'ㅛ': 'y', 'ㅕ': 'u', 'ㅑ': 'i', 'ㅐ': 'o', 'ㅒ': 'O', 'ㅔ': 'p', 'ㅖ': 'P',
	'ㅗ': 'h', 'ㅓ': 'j', 'ㅏ': 'k', 'ㅣ': 'l',
	'ㅠ': 'b', 'ㅜ': 'n', 'ㅡ': 'm',
	// Choseong / Jungseong Jamo (U+1100..U+1175)
	'ᄇ': 'q', 'ᄈ': 'Q', 'ᄌ': 'w', 'ᄍ': 'W', 'ᄃ': 'e', 'ᄄ': 'E', 'ᄀ': 'r', 'ᄁ': 'R', 'ᄉ': 't', 'ᄊ': 'T',
	'ᄆ': 'a', 'ᄂ': 's', 'ᄋ': 'd', 'ᄅ': 'f', 'ᄒ': 'g',
	'ᄏ': 'z', 'ᄐ': 'x', 'ᄎ': 'c', 'ᄑ': 'v',
	'ᅭ': 'y', 'ᅧ': 'u', 'ᅣ': 'i', 'ᅢ': 'o', 'ᅤ': 'O', 'ᅦ': 'p', 'ᅨ': 'P',
	'ᅩ': 'h', 'ᅥ': 'j', 'ᅡ': 'k', 'ᅵ': 'l',
	'ᅲ': 'b', 'ᅮ': 'n', 'ᅳ': 'm',
}

func isASCIILetter(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func lowerASCII(r rune) rune {
	if r >= 'A' && r <= 'Z' {
		return r - 'A' + 'a'
	}
	return r
}

func upperASCII(r rune) rune {
	if r >= 'a' && r <= 'z' {
		return r - 'a' + 'A'
	}
	return r
}

// commandKey normalizes a key press for non-text shortcut dispatch so single-letter and Ctrl
// shortcuts work seamlessly when the keyboard is on a Korean 2-Set layout (both via Kitty
// BaseCode and via Jamo-to-QWERTY mapping). Text editors always receive the original KeyPressMsg.
func commandKey(key tea.KeyPressMsg) string {
	if key.Mod == tea.ModCtrl {
		switch {
		case isASCIILetter(key.Code):
			return "ctrl+" + string(lowerASCII(key.Code))
		case isASCIILetter(key.BaseCode):
			return "ctrl+" + string(lowerASCII(key.BaseCode))
		case koreanToQWERTY[key.Code] != 0:
			return "ctrl+" + string(lowerASCII(koreanToQWERTY[key.Code]))
		}
		if r, size := utf8.DecodeRuneInString(key.Text); size > 0 && size == len(key.Text) && koreanToQWERTY[r] != 0 {
			return "ctrl+" + string(lowerASCII(koreanToQWERTY[r]))
		}
		return key.String()
	}
	if key.Mod == 0 || key.Mod == tea.ModShift {
		if r := koreanToQWERTY[key.Code]; r != 0 {
			if key.Mod == tea.ModShift {
				r = upperASCII(r)
			}
			return string(r)
		}
		if key.Code > 127 && isASCIILetter(key.BaseCode) {
			r := lowerASCII(key.BaseCode)
			if key.Mod == tea.ModShift {
				r = upperASCII(r)
			}
			return string(r)
		}
		if r, size := utf8.DecodeRuneInString(key.Text); size > 0 && size == len(key.Text) {
			if mapped := koreanToQWERTY[r]; mapped != 0 {
				if key.Mod == tea.ModShift {
					mapped = upperASCII(mapped)
				}
				return string(mapped)
			}
		}
	}
	return key.String()
}

var towerPrefixKeys = map[string]string{
	"?": "help", "d": "details", "w": "list", "p": "pause", "s": "send", "a": "sharing",
	"t": "timing", "v": "diagnostics", "m": "proposal", "i": "invite", "g": "goto", "x": "exclude",
	"k": "older", "j": "newer",
}

var legacyTowerKeys = map[string]string{
	"f1": "help", "f2": "details", "f3": "list", "f4": "pause", "f6": "sharing",
	"f7": "timing", "f8": "diagnostics", "f9": "proposal",
}

// ctrlLetter reports Ctrl+<latin>, including when the keyboard is on a Korean layout.
func ctrlLetter(key tea.KeyPressMsg, latin rune, _ ...rune) bool {
	return commandKey(key) == "ctrl+"+string(lowerASCII(latin))
}

// singleStrokeTowerAction maps single-stroke Ctrl shortcuts that work directly from the input box
// without a 2-step Ctrl+G chord (DESIGN 11.4, DC-50).
func singleStrokeTowerAction(key tea.KeyPressMsg) string {
	switch {
	case ctrlLetter(key, 'k', 'ㅏ', 'ᅡ'):
		return "palette"
	case ctrlLetter(key, 'o', 'ㅐ', 'ᅢ'):
		return "goto"
	case ctrlLetter(key, 'n', 'ㅜ', 'ᅮ'):
		return "invite"
	case ctrlLetter(key, 'l', 'ㅣ', 'ᅵ'):
		return "list"
	case ctrlLetter(key, 'd', 'ㅇ', 'ᄋ'):
		return "toggle_detail"
	default:
		return ""
	}
}

// isNewlineKey reports Shift+Enter, Alt+Enter, or Ctrl+J (insert a newline in the input editor, DESIGN 11.4).
func isNewlineKey(key tea.KeyPressMsg) bool {
	if key.Code == tea.KeyEnter && (key.Mod == tea.ModShift || key.Mod == tea.ModAlt) {
		return true
	}
	return ctrlLetter(key, 'j', 'ㅓ', 'ᅥ')
}

// isSubmitKey reports Enter (unmodified), F5, Ctrl+Enter, or Ctrl+S (including Korean Ctrl+ㄴ) (DESIGN 11.4).
func isSubmitKey(key tea.KeyPressMsg) bool {
	if key.Mod == 0 && (key.Code == tea.KeyEnter || key.Code == tea.KeyF5) {
		return true
	}
	if key.Mod == tea.ModCtrl && key.Code == tea.KeyEnter {
		return true
	}
	return ctrlLetter(key, 's', 'ㄴ', 'ᄂ')
}

// Copier writes text to the clipboards (DESIGN 11.2): the tmux buffer without OSC 52, plus the OS clipboard
// (pbcopy on macOS, or wl-copy / xclip / xsel on Linux).
var Copier = func(ctx context.Context, text string) (string, error) {
	var done []string
	var failed []error
	if err := exec.CommandContext(ctx, "tmux", "set-buffer", "--", text).Run(); err == nil {
		done = append(done, "tmux 버퍼")
	} else {
		failed = append(failed, err)
	}
	type osClipper struct {
		bin    string
		args   []string
		label  string
		envReq string
	}
	var clippers []osClipper
	switch runtime.GOOS {
	case "darwin":
		clippers = []osClipper{{bin: "pbcopy", label: "macOS 클립보드"}}
	case "linux":
		clippers = []osClipper{
			{bin: "wl-copy", label: "Wayland 클립보드", envReq: "WAYLAND_DISPLAY"},
			{bin: "xclip", args: []string{"-selection", "clipboard"}, label: "X11 클립보드", envReq: "DISPLAY"},
			{bin: "xsel", args: []string{"--clipboard", "--input"}, label: "X11 클립보드", envReq: "DISPLAY"},
		}
	}
	for _, c := range clippers {
		if c.envReq != "" && strings.TrimSpace(os.Getenv(c.envReq)) == "" {
			continue
		}
		if path, err := exec.LookPath(c.bin); err == nil {
			cmd := exec.CommandContext(ctx, path, c.args...)
			cmd.Stdin = strings.NewReader(text)
			if err := cmd.Run(); err == nil {
				done = append(done, c.label)
				break
			} else {
				failed = append(failed, err)
			}
		}
	}
	if len(done) == 0 {
		return "", errors.Join(append(failed, errors.New("no clipboard available"))...)
	}
	return strings.Join(done, "·"), nil
}

func copyText(text string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		where, err := Copier(ctx, text)
		return doneMsg{notice: "답변을 복사했습니다(" + where + ")", err: err}
	}
}
