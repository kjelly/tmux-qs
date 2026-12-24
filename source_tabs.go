package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

type sourceTab struct {
	label  string
	action string // [keybindings] action that opens the source, if any
	key    string // bound key, filled in by boundSourceTabs
	src    sourceKind
}

type positionedSourceTab struct {
	tab  sourceTab
	text string
	x    int
	row  int
}

// These tabs are both mouse targets and a visual index of the sources most
// useful during controller-driven navigation.
var sourceTabs = []sourceTab{
	{label: "Sessions", src: srcDefault},
	{label: "All", action: "all", src: srcAll},
	{label: "Waiting", action: "waiting", src: srcWaiting},
	{label: "Tmux", action: "tmux", src: srcTmux},
	{label: "Panes", action: "panes", src: srcPanes},
	{label: "Config", action: "configs", src: srcConfigs},
	{label: "Files", action: "files", src: srcFiles},
	{label: "Commands", action: "commands", src: srcCommands},
}

// boundSourceTabs labels each tab with the first key bound to it. A tab whose
// action has no key shows its name only.
func (m model) boundSourceTabs() []sourceTab {
	tabs := make([]sourceTab, len(sourceTabs))
	for i, tab := range sourceTabs {
		tab.key = compactKey(m.firstKeyForAction(tab.action))
		tabs[i] = tab
	}
	return tabs
}

func sourceTabText(tab sourceTab) string {
	if tab.key == "" {
		return "[" + tab.label + "]"
	}
	return "[" + tab.label + " " + tab.key + "]"
}

func compactSourceTabText(tab sourceTab) string {
	if tab.key == "" {
		return tab.label
	}
	return tab.label + " " + tab.key
}

// sourceTabLayout wraps complete tabs instead of allowing the terminal
// renderer to clip the later sources on narrow screens. Every advertised tab
// therefore remains visible and clickable.
func (m model) sourceTabLayout() []positionedSourceTab {
	width, tabs := m.layoutWidth(), m.boundSourceTabs()
	pos, row := 2, 0
	fullWidth := 2
	for _, tab := range tabs {
		fullWidth += lipgloss.Width(sourceTabText(tab)) + 1
	}
	compact := fullWidth-1 > width
	layout := make([]positionedSourceTab, 0, len(tabs))
	for _, tab := range tabs {
		text := sourceTabText(tab)
		// Compact tabs drop the brackets, except on the active tab: there
		// they mark it without relying on colour.
		if compact && tab.src != m.src {
			text = compactSourceTabText(tab)
		}
		textWidth := lipgloss.Width(text)
		if pos > 2 && pos+textWidth > width {
			row++
			pos = 2
		}
		layout = append(layout, positionedSourceTab{tab: tab, text: text, x: pos, row: row})
		pos += textWidth + 1
	}
	return layout
}

func (m model) sourceTabRowCount() int {
	layout := m.sourceTabLayout()
	if len(layout) == 0 {
		return 0
	}
	return layout[len(layout)-1].row + 1
}

func (m model) sourceTabAtPosition(x, row int) (sourceKind, bool) {
	for _, item := range m.sourceTabLayout() {
		if item.row == row && x >= item.x && x < item.x+lipgloss.Width(item.text) {
			return item.tab.src, true
		}
	}
	return srcDefault, false
}

func (m model) sourceTabsLine() string {
	rows := make([][]string, m.sourceTabRowCount())
	for _, item := range m.sourceTabLayout() {
		text := item.text
		if m.src == item.tab.src || (m.src == srcDefault && item.tab.src == srcDefault) {
			text = m.styles.selected.Render(text)
		} else {
			text = m.styles.dim.Render(text)
		}
		rows[item.row] = append(rows[item.row], text)
	}
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		lines = append(lines, fmt.Sprintf("  %s", strings.Join(row, " ")))
	}
	return strings.Join(lines, "\n")
}

func (m model) adjacentSourceTab(delta int) sourceKind {
	index := 0
	for i, tab := range sourceTabs {
		if tab.src == m.src {
			index = i
			break
		}
	}
	return sourceTabs[(index+delta+len(sourceTabs))%len(sourceTabs)].src
}
