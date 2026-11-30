package tui

import (
	"sort"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type historyPosition struct {
	entry  int
	offset int // Byte offset into the source entry before wrapping.
}

type historyRow struct {
	position historyPosition
	text     string
}

type historyViewport struct {
	width int
	rows  []historyRow
	top   *historyPosition // nil follows the newest screenful.
}

func (h *historyViewport) reflow(width int, entries []string) {
	if width == h.width {
		return
	}
	h.width = width
	h.replace(entries)
}

func (h *historyViewport) replace(entries []string) {
	h.rows = h.rows[:0]
	if h.width <= 0 {
		return
	}
	for i, entry := range entries {
		h.appendEntry(i, entry)
	}
}

func (h *historyViewport) appendEntry(index int, entry string) {
	offset := 0
	for _, sourceLine := range strings.Split(entry, "\n") {
		for _, line := range strings.Split(ansi.Hardwrap(sourceLine, h.width, true), "\n") {
			h.rows = append(h.rows, historyRow{historyPosition{index, offset}, line})
			offset += len(line)
		}
		offset++ // The source newline (or the end of this entry).
	}
	h.rows = append(h.rows, historyRow{position: historyPosition{index, offset}})
}

func (h *historyViewport) rowCount() int {
	return max(0, len(h.rows)-1) // The last entry has no trailing separator.
}

func (h *historyViewport) start(height int) int {
	if h.top == nil {
		return max(0, h.rowCount()-height)
	}
	// After a reflow, the same byte can lie inside a differently wrapped row.
	next := sort.Search(h.rowCount(), func(i int) bool {
		p := h.rows[i].position
		return p.entry > h.top.entry || (p.entry == h.top.entry && p.offset > h.top.offset)
	})
	return max(0, next-1)
}

func (h *historyViewport) visible(height int) []historyRow {
	start := h.start(height)
	return h.rows[start:min(h.rowCount(), start+height)]
}

func (h *historyViewport) scroll(height, direction int) {
	start := h.start(height)
	latest := max(0, h.rowCount()-height)
	next := max(0, start+direction*max(1, height-1))
	if (direction > 0 && next >= latest) || (start == 0 && h.top == nil) {
		h.top = nil
		return
	}
	position := h.rows[next].position
	h.top = &position
}
