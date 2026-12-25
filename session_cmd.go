package main

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// sanitizeSessionName strips invalid characters (like ':' and '.') and
// replaces spaces with hyphens to create a valid tmux session name.
func sanitizeSessionName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, ":", "-")
	name = strings.ReplaceAll(name, ".", "-")
	name = strings.ReplaceAll(name, " ", "-")
	name = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, name)
	return name
}

// newSessionCmdOn returns a tea.Cmd that creates a new empty tmux session
// with a sanitized user-provided name (or an auto-generated one if empty)
// and emits a switchedMsg so the caller connects to it.
func newSessionCmdOn(name string, server tmuxServerSpec) tea.Cmd {
	return func() tea.Msg {
		name = sanitizeSessionName(name)
		if name == "" {
			name = fmt.Sprintf("qs-%d", time.Now().Unix())
		}
		for i := 0; i < 8; i++ {
			candidate := name
			if i > 0 {
				candidate = fmt.Sprintf("%s-%d", name, i)
			}
			if err := tmuxRunOn(server, "new-session", "-d", "-s", candidate); err == nil {
				return switchedMsg{path: candidate}
			}
		}
		return uiErrMsg{fmt.Errorf("could not create a new session")}
	}
}
