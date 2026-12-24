package main

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const cleanupSessionsHeader = "  [Mark] [Mark visible] [Clean] [Refresh]"

type cleanupState struct {
	marked        map[string]bool
	targets       []cleanupSession
	hiddenMarked  int
	hiddenEntries map[string]bool
	offset        int
	running       bool
	result        string
	failed        bool
}

func (m model) cleanupKeepReason(c cleanupSession) string {
	if c.pinned(m.pinned) {
		return "pinned"
	}
	if c.id == "" {
		return "state unknown"
	}
	return c.keepReason
}

func (m model) cleanupMarkedCounts() (visible, hidden int) {
	if len(m.cleanup.marked) == 0 {
		return 0, 0
	}
	visibleSet := make(map[string]bool, len(m.filtered))
	for _, idx := range m.filtered {
		visibleSet[m.items[idx]] = true
	}
	for entry, ok := range m.cleanup.marked {
		if !ok {
			continue
		}
		if visibleSet[entry] {
			visible++
		} else {
			hidden++
		}
	}
	return visible, hidden
}

func (m model) cleanupHeaderLine() string {
	visible, hidden := m.cleanupMarkedCounts()
	total := visible + hidden
	if hidden > 0 {
		return cleanupSessionsHeader + "  " + m.styles.warn.Render(fmt.Sprintf("%d marked (%d hidden by filter)", total, hidden))
	}
	if total > 0 {
		return cleanupSessionsHeader + "  " + m.styles.dim.Render(fmt.Sprintf("%d marked", total))
	}
	return cleanupSessionsHeader
}

func (m model) handleCleanupKey(key string) (tea.Model, tea.Cmd, bool) {
	if m.cleanup.running {
		return m, nil, true
	}
	if len(m.cleanup.targets) > 0 {
		switch key {
		case "up", "ctrl+p", "ctrl+k":
			m.scrollCleanupConfirmation(-1)
		case "down", "ctrl+n", "ctrl+j":
			m.scrollCleanupConfirmation(1)
		case "pgup":
			m.scrollCleanupConfirmation(-m.cleanupConfirmationHeight())
		case "pgdown":
			m.scrollCleanupConfirmation(m.cleanupConfirmationHeight())
		case "esc":
			m.cleanup.targets = nil
			m.cleanup.hiddenMarked = 0
			m.cleanup.hiddenEntries = nil
			m.cleanup.offset = 0
		case "ctrl+c":
			return m, tea.Quit, true
		case "enter", "ctrl+d":
			targets := m.cleanup.targets
			m.cleanup.targets = nil
			m.cleanup.hiddenMarked = 0
			m.cleanup.hiddenEntries = nil
			m.cleanup.running = true
			return m, cleanupStaleSessions(targets, m.watchOpt, m.currentSession, m.currentSocket), true
		}
		return m, nil, true
	}
	switch key {
	case " ", "alt+x":
		m.markCleanupSession()
	case "alt+a":
		m.markVisibleCleanups()
	case "ctrl+d":
		m.confirmCleanup()
	case "f5":
		m.cleanup.result = ""
		model, reload := m.reload(srcCleanup)
		return model, reload, true
	case "d":
		// Vim's generic dd path can kill any selected or marked session.
		if m.vimMode != vimNormal {
			return m, nil, false
		}
		if m.vimLastKey == "d" {
			m.confirmCleanup()
			m.vimLastKey = ""
		} else {
			m.vimLastKey = "d"
		}
	default:
		return m, nil, false
	}
	return m, nil, true
}

func (m *model) markCleanupSession() {
	entry, ok := m.selected()
	if !ok {
		return
	}
	reason := m.cleanupKeepReason(m.cleanups[entry])
	if m.cleanup.marked[entry] {
		delete(m.cleanup.marked, entry)
	} else if reason == "" {
		if m.cleanup.marked == nil {
			m.cleanup.marked = make(map[string]bool)
		}
		m.cleanup.marked[entry] = true
	} else {
		m.errText = "Keep " + entry + " · " + reason
		return
	}
	m.errText = ""
}

func (m *model) markVisibleCleanups() {
	m.cleanup.marked = make(map[string]bool)
	for _, idx := range m.filtered {
		entry := m.items[idx]
		if m.cleanupKeepReason(m.cleanups[entry]) == "" {
			m.cleanup.marked[entry] = true
		}
	}
	m.errText = ""
}

func (m *model) confirmCleanup() {
	if m.loading {
		return
	}
	marked := m.cleanup.marked
	var targets []cleanupSession
	var hiddenEntries map[string]bool
	hiddenMarked := 0
	if len(marked) > 0 {
		visibleSet := make(map[string]bool, len(m.filtered))
		for _, idx := range m.filtered {
			visibleSet[m.items[idx]] = true
		}
		for _, name := range m.items {
			if !marked[name] {
				continue
			}
			c := m.cleanups[name]
			if m.cleanupKeepReason(c) != "" {
				continue
			}
			targets = append(targets, c)
			if !visibleSet[name] {
				if hiddenEntries == nil {
					hiddenEntries = make(map[string]bool)
				}
				hiddenEntries[name] = true
				hiddenMarked++
			}
		}
	} else {
		entry, selected := m.selected()
		if !selected {
			m.errText = "Select a cleanup candidate"
			return
		}
		c := m.cleanups[entry]
		if reason := m.cleanupKeepReason(c); reason != "" {
			m.errText = "Keep " + entry + " · " + reason
			return
		}
		targets = append(targets, c)
	}
	if len(targets) == 0 {
		m.errText = "Select a cleanup candidate"
		return
	}
	m.errText = ""
	m.cleanup.targets = targets
	m.cleanup.hiddenMarked = hiddenMarked
	m.cleanup.hiddenEntries = hiddenEntries
	m.cleanup.offset = 0
}

func (m model) cleanupConfirmationHeight() int {
	chrome := 4
	if m.cleanup.hiddenMarked > 0 {
		chrome = 5
	}
	return max(1, m.height-chrome)
}

func (m *model) scrollCleanupConfirmation(delta int) {
	m.cleanup.offset = min(max(0, m.cleanup.offset+delta), max(0, len(m.cleanup.targets)-m.cleanupConfirmationHeight()))
}

// confirmKeysLine lists the keys shared by the Cleanup and Loop Sessions
// confirmation screens.
func (m model) confirmKeysLine() string {
	confirm := "Enter"
	if key := m.shortcutForAction("kill"); key != "" {
		confirm += " / " + key
	}
	return confirm + " confirm · Esc cancel · ↑↓ scroll"
}

func (m model) viewCleanupConfirmation() string {
	if m.cleanup.running {
		return "Checking and removing stale sessions…"
	}
	count := len(m.cleanup.targets)
	start := min(m.cleanup.offset, max(0, count-m.cleanupConfirmationHeight()))
	end := min(count, start+m.cleanupConfirmationHeight())
	undo := m.shortcutForAction("undo")
	if undo == "" {
		undo = "Undo"
	}
	lines := []string{
		m.styles.warn.Render(fmt.Sprintf("Remove %d stale session(s)?", count)),
		m.confirmKeysLine(),
		m.styles.dim.Render(undo + " restores windows/panes/layout & dirs only; running processes & in-memory state cannot be recovered"),
	}
	if m.cleanup.hiddenMarked > 0 {
		lines = append(lines, m.styles.warn.Render(fmt.Sprintf("Warning: includes %d marked session(s) hidden by current filter", m.cleanup.hiddenMarked)))
	}
	for _, c := range m.cleanup.targets[start:end] {
		line := fmt.Sprintf("  [%s] %s · %s", c.serverLabel(), c.name, c.staleReason)
		if m.cleanup.hiddenEntries[c.entry] {
			line += " (hidden by filter)"
		}
		lines = append(lines, line)
	}
	lines = append(lines, fmt.Sprintf("%d–%d / %d", start+1, end, count))
	for i, line := range lines {
		lines[i] = lipgloss.NewStyle().MaxWidth(max(1, m.width)).Render(line)
	}
	return strings.Join(lines, "\n")
}
