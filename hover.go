package main

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The pointer of a controller is slow to aim and every click target is one
// row high, so the target under the pointer is underlined before the click.
// Hover never moves the list cursor and never runs anything.

const (
	hoverOn  = "\x1b[4m"
	hoverOff = "\x1b[24m"
)

// hoverSpan is the underlined part of one screen row.
type hoverSpan struct {
	y, x0 int
	x1    int // exclusive; < 0 means "to the end of the row's text"
	limit int // with x1 < 0: the text ends before this column; 0 = whole row
}

// trackHover records the pointer cell. E-ink clients redraw slowly, so they
// get no hover at all.
func (m *model) trackHover(msg tea.MouseMsg) {
	m.hoverSet = !einkDisplay()
	m.hoverX, m.hoverY = msg.X, msg.Y
}

// listRowAt maps a screen row to the index into m.filtered shown there. The
// cursor row also owns its inline detail lines.
func (m model) listRowAt(y int) (int, bool) {
	row := y - m.listStartRow()
	if row < 0 {
		return 0, false
	}
	visualRow := 0
	for target := m.offset; target < len(m.filtered) && visualRow < m.listHeight(); target++ {
		span := 1
		if target == m.cursor {
			span += m.detailLineCount()
		}
		if row < visualRow+span {
			return target, true
		}
		visualRow += span
	}
	return 0, false
}

// clickActivatesRow reports whether a click on the already selected row acts
// like Enter. Pickers that send text or mark rows stay select-only.
func (m model) clickActivatesRow() bool {
	return m.mode == modeList && m.src != srcLoopSessions && m.src != srcCleanup
}

// hoverTarget finds the click target under the pointer. It uses the same
// layout helpers as the click handlers, so what is underlined is what a click
// would hit.
func (m model) hoverTarget() (hoverSpan, bool) {
	if !m.hoverSet || einkDisplay() {
		return hoverSpan{}, false
	}
	x, y := m.hoverX, m.hoverY
	label := func(row, start int, text string) (hoverSpan, bool) {
		end := start + lipgloss.Width(text)
		return hoverSpan{y: y, x0: start, x1: end}, row == y && x >= start && x < end
	}
	switch m.mode {
	case modeHelp:
		for _, tab := range m.helpTabLayout() {
			if span, ok := label(tab.row+1, tab.x, tab.text); ok {
				return span, true
			}
		}
		return hoverSpan{}, false
	case modeActions:
		if m.actionsMenu.confirmKill {
			for i, button := range actionsConfirmButtons {
				if span, ok := label(m.actionsConfirmButtonRow()+i, 2, button); ok {
					return span, true
				}
			}
			return hoverSpan{}, false
		}
		rows := m.actionsVisualRows()
		idx := m.actionsMenu.offset + y - 2
		if y < 2 || y-2 >= m.actionsViewportHeight() || idx >= len(rows) || rows[idx].isHeader || m.actionsMenu.items[rows[idx].itemIdx].disabled {
			return hoverSpan{}, false
		}
		return hoverSpan{y: y, x0: 2, x1: -1}, x >= 2
	case modeActionInput, modeSessionNote:
		return hoverSpan{}, false
	}
	if m.inListConfirmation() {
		return hoverSpan{}, false
	}

	top := m.inputPad + 1
	switch m.mode {
	case modeList:
		for _, tab := range m.sourceTabLayout() {
			if span, ok := label(top+tab.row, tab.x, tab.text); ok {
				return span, true
			}
		}
	case modeSnippetSelect:
		active := m.activeSnippetCategory()
		for _, cat := range snippetCategoryLayout(active, m.width) {
			if span, ok := label(top+cat.row, cat.x, cat.text); ok {
				return span, true
			}
		}
		if m.hasSnippetTargetSwitch() {
			top += snippetCategoryRowCount(active, m.width)
			for _, target := range snippetTargetLayout(m.snippetCurrentOpt, m.snippetSelectedOpt, m.snippetTargetKind, m.width) {
				if span, ok := label(top+target.row, target.x, target.text); ok {
					return span, true
				}
			}
		}
	}
	for _, button := range m.headerButtons() {
		if span, ok := label(m.listStartRow()-1, button.x, button.label); ok {
			return span, true
		}
	}
	limit := 0
	if m.wideLayout() {
		limit = m.listWidth()
	}
	if _, ok := m.listRowAt(y); ok && x >= 2 && (limit == 0 || x < limit) {
		return hoverSpan{y: y, x0: 2, x1: -1, limit: limit}, true
	}
	return hoverSpan{}, false
}

// applyHover underlines the hover target in a rendered view. The text and
// its other styles are unchanged.
func (m model) applyHover(view string) string {
	span, ok := m.hoverTarget()
	if !ok {
		return view
	}
	lines := strings.Split(view, "\n")
	if span.y < 0 || span.y >= len(lines) {
		return view
	}
	line := lines[span.y]
	x1 := span.x1
	if x1 < 0 {
		text := ansi.Strip(line)
		if span.limit > 0 {
			text = ansi.Truncate(text, span.limit, "")
		}
		x1 = lipgloss.Width(strings.TrimRight(text, " "))
	}
	if x1 <= span.x0 {
		return view
	}
	// A style reset inside the span would end the underline; restart it.
	middle := ansi.Cut(line, span.x0, x1)
	for _, reset := range []string{"\x1b[0m", "\x1b[m"} {
		middle = strings.ReplaceAll(middle, reset, reset+hoverOn)
	}
	lines[span.y] = ansi.Truncate(line, span.x0, "") + hoverOn + middle + hoverOff + ansi.TruncateLeft(line, x1, "")
	return strings.Join(lines, "\n")
}
