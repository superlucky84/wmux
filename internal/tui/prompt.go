package tui

import (
	"charm.land/bubbles/v2/textinput"
)

func promptInput(width int, label, placeholder string) textinput.Model {
	input := textinput.New()
	styles := textinput.DefaultDarkStyles()
	styles.Cursor.Blink = false
	input.SetStyles(styles)
	input.Prompt = label
	input.Placeholder = placeholder
	input.SetWidth(width)
	input.Focus()
	return input
}
