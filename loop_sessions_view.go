package main

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const loopSessionsHeader = "  [Mark] [Mark visible] [Clean] [Refresh]"

type loopCleanupState struct {
	marked  map[string]bool
	targets []loopSession
	offset  int
	running bool
	result  string
}

func (m model) loopKeepReason(loop loopSession) string {
	if loop.pinned(m.pinned) {
		return "pinned"
	}
	if loop.id == "" {
		return "state unknown"
	}
	return loop.reason
}

func (m model) handleLoopKey(key string) (tea.Model, tea.Cmd, bool) {
	if m.loopCleanup.running {
		return m, nil, true
	}
	if len(m.loopCleanup.targets) > 0 {
		switch key {
		case "up", "ctrl+p", "ctrl+k":
			m.scrollLoopConfirmation(-1)
		case "down", "ctrl+n", "ctrl+j":
			m.scrollLoopConfirmation(1)
		case "pgup":
			m.scrollLoopConfirmation(-m.loopConfirmationHeight())
		case "pgdown":
			m.scrollLoopConfirmation(m.loopConfirmationHeight())
		case "esc":
			m.loopCleanup.targets = nil
		case "ctrl+c":
			return m, tea.Quit, true
		case "enter", "ctrl+d":
			targets := m.loopCleanup.targets
			m.loopCleanup.targets = nil
			m.loopCleanup.running = true
			return m, cleanupLoopSessions(targets), true
		}
		return m, nil, true
	}
	switch key {
	case " ", "alt+x":
		m.markLoopSession()
	case "alt+a":
		m.markVisibleLoops()
	case "ctrl+d":
		m.confirmLoopCleanup()
	case "f5":
		m.loopCleanup.result = ""
		model, reload := m.reload(srcLoopSessions)
		return model, reload, true
	case "esc":
		model, reload := m.reload(srcCommands)
		return model, reload, true
	case "d":
		// Vim's generic dd path can kill any selected or marked session.
		if m.vimMode != vimNormal {
			return m, nil, false
		}
		if m.vimLastKey == "d" {
			m.confirmLoopCleanup()
			m.vimLastKey = ""
		} else {
			m.vimLastKey = "d"
		}
	default:
		return m, nil, false
	}
	return m, nil, true
}

func (m *model) markLoopSession() {
	entry, ok := m.selected()
	if !ok {
		return
	}
	reason := m.loopKeepReason(m.loops[entry])
	if m.loopCleanup.marked[entry] {
		delete(m.loopCleanup.marked, entry)
	} else if reason == "" {
		if m.loopCleanup.marked == nil {
			m.loopCleanup.marked = make(map[string]bool)
		}
		m.loopCleanup.marked[entry] = true
	} else {
		m.errText = "Keep " + entry + " · " + reason
		return
	}
	m.errText = ""
}

func (m *model) markVisibleLoops() {
	m.loopCleanup.marked = make(map[string]bool)
	for _, idx := range m.filtered {
		entry := m.items[idx]
		if m.loopKeepReason(m.loops[entry]) == "" {
			m.loopCleanup.marked[entry] = true
		}
	}
	m.errText = ""
}

func (m *model) confirmLoopCleanup() {
	if m.loading {
		return
	}
	entry, selected := m.selected()
	var targets []loopSession
	marked := m.loopCleanup.marked
	for _, name := range m.items {
		loop := m.loops[name]
		if (marked[name] || len(marked) == 0 && selected && entry == name) && m.loopKeepReason(loop) == "" {
			targets = append(targets, loop)
		}
	}
	if len(targets) == 0 {
		m.errText = "Select a cleanup candidate"
		return
	}
	m.errText = ""
	m.loopCleanup.targets = targets
	m.loopCleanup.offset = 0
}

func (m model) loopConfirmationHeight() int {
	return max(1, m.height-3)
}

func (m *model) scrollLoopConfirmation(delta int) {
	m.loopCleanup.offset = min(max(0, m.loopCleanup.offset+delta), max(0, len(m.loopCleanup.targets)-m.loopConfirmationHeight()))
}

func (m model) viewLoopConfirmation() string {
	if m.loopCleanup.running {
		return "Checking and removing loop sessions…"
	}
	count := len(m.loopCleanup.targets)
	start := min(m.loopCleanup.offset, max(0, count-m.loopConfirmationHeight()))
	end := min(count, start+m.loopConfirmationHeight())
	lines := []string{
		m.styles.warn.Render(fmt.Sprintf("Remove %d loop session(s)?", count)),
		"Enter / Ctrl-d confirm · Esc cancel · ↑↓ scroll",
	}
	for _, loop := range m.loopCleanup.targets[start:end] {
		lines = append(lines, "  "+loop.entry)
	}
	lines = append(lines, fmt.Sprintf("%d–%d / %d", start+1, end, count))
	for i, line := range lines {
		lines[i] = lipgloss.NewStyle().MaxWidth(max(1, m.width)).Render(line)
	}
	return strings.Join(lines, "\n")
}
