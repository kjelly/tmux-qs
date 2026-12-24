package main

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
)

const readOnlyButton = "[Read-only]"
const readOnlyPopupTitle = " Read-only · Esc to return "

func (m model) chooseReadOnly() (tea.Model, tea.Cmd) {
	entry, ok := m.selected()
	if !ok || m.loading {
		return m, nil
	}
	target, label := sessionKeyForItem(entry), ""
	var runningSession bool
	switch m.src {
	case srcLoopSessions:
		loop, ok := m.loops[entry]
		target, label, runningSession = loop.name, loop.label, ok
	case srcCleanup:
		if c, ok := m.cleanups[entry]; ok {
			target, label, runningSession = c.name, c.label, true
		} else {
			_, runningSession = m.sessionPaths[target]
		}
	case srcDefault, srcAll:
		_, runningSession = m.sessionPaths[target]
		if allServersMode {
			label, target = sessionServer(target)
		}
	case srcTmux, srcPanes, srcWaiting, srcWindows:
		runningSession = hasPaneEnvelope(entry)
		if m.src == srcWindows {
			label = m.windowsServerLabel
		}
	}
	if !runningSession {
		m.errText = "Read-only requires a running tmux session"
		return m, nil
	}
	m.result = target
	m.resultServer = label
	m.resultReadOnly = true
	return m, tea.Quit
}

func viewReadOnlySession(target string, server tmuxServerSpec, insideTmux bool) error {
	lines, err := tmuxRunLinesOn(server, "list-sessions", "-F", "#{session_id}\t#{session_name}")
	if err != nil {
		return fmt.Errorf("list sessions for read-only view: %w", err)
	}
	var id string
	for _, line := range lines {
		sessionID, name, _ := strings.Cut(line, "\t")
		if name == target {
			id = sessionID
			break
		}
	}
	if id == "" {
		return fmt.Errorf("read-only session %q is no longer running", target)
	}
	bin, err := exec.LookPath("tmux")
	if err != nil {
		return err
	}
	// Attach by session ID so a vanished target cannot resolve to a similarly
	// named session. -r also sets ignore-size, and -E preserves its environment.
	attach := append([]string{bin, "-N"}, server.args()...)
	attach = append(attach, "attach-session", "-r", "-E", "-t", id)
	if os.Getenv(popupEnv) != "" {
		// Keep the picker popup's PTY. Enable tmux's Escape dismissal while
		// the new, read-only client is active inside it.
		args := []string{"display-popup", "-N", "-k", "-T", readOnlyPopupTitle}
		if client := os.Getenv(popupClientEnv); client != "" {
			args = append(args, "-c", client)
		}
		if err := tmuxRun(args...); err != nil {
			return err
		}
	} else if insideTmux {
		socket, _, _ := strings.Cut(os.Getenv("TMUX"), ",")
		args := []string{"-S", socket, "display-popup", "-k", "-w", "100%", "-h", "100%", "-T", readOnlyPopupTitle}
		if client := os.Getenv(popupClientEnv); client != "" {
			args = append(args, "-c", client)
		}
		args = append(args, "env", "-u", "TMUX", "-u", "TMUX_PANE")
		cmd := exec.Command(bin, append(args, attach...)...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return runTmuxPopup(cmd)
	}
	env := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		return strings.HasPrefix(entry, "TMUX=") || strings.HasPrefix(entry, "TMUX_PANE=")
	})
	return syscall.Exec(bin, attach, env)
}
