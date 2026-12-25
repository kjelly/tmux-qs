package main

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
)

const loopSessionsCommand = "Loop Sessions"

var (
	// Recognizes both current and older sessions created by tmux-ai.
	loopSessionName     = regexp.MustCompile(`^tmux-ai-(?:pr|issue|review)-[1-9][0-9]*-([1-9][0-9]*)$`)
	loopSessionIdentity = regexp.MustCompile(`^\$[0-9]+\t[1-9][0-9]*\t[1-9][0-9]*$`)
)

const loopPaneFormat = "#{session_name}\t#{session_id}\t#{session_created}\t#{pid}\t#{session_attached}\t#{pane_dead}\t#{socket_path}\t#{session_path}"

type loopSession struct {
	entry, label, name, id, created, serverPID, path string
	server                                           tmuxServerSpec
	runnerPID                                        int
	attached, livePane, unknown, current             bool
	reason                                           string
}

func parseLoopSessions(lines []string, label string) map[string]loopSession {
	loops := make(map[string]loopSession)
	for _, line := range lines {
		fields := strings.SplitN(line, "\t", 8)
		name := fields[0]
		match := loopSessionName.FindStringSubmatch(name)
		if match == nil {
			continue
		}
		loop, exists := loops[name]
		if !exists {
			loop.entry, loop.label, loop.name = name, label, name
			if label != "" {
				loop.entry = "[" + label + "] " + name
			}
			pid, err := strconv.ParseInt(match[1], 10, 32)
			loop.runnerPID, loop.unknown = int(pid), err != nil
		}
		if len(fields) != 8 {
			loop.unknown = true
		} else {
			id, created, serverPID := fields[1], fields[2], fields[3]
			server := tmuxServerSpec{flag: "-S", value: fields[6]}
			if loop.id != "" && (id != loop.id || created != loop.created || serverPID != loop.serverPID || server != loop.server) {
				loop.unknown = true
			}
			loop.id, loop.created, loop.serverPID, loop.server, loop.path = id, created, serverPID, server, fields[7]
			attached, err := strconv.Atoi(fields[4])
			loop.attached = loop.attached || attached > 0
			loop.livePane = loop.livePane || fields[5] == "0"
			loop.unknown = loop.unknown || err != nil || attached < 0 ||
				(fields[5] != "0" && fields[5] != "1") || !strings.HasPrefix(server.value, "/") ||
				!loopSessionIdentity.MatchString(strings.Join(fields[1:4], "\t"))
		}
		loops[name] = loop
	}
	return loops
}

func probeLoopRunner(pid int) error {
	process, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	defer func() { _ = process.Release() }()
	return process.Signal(syscall.Signal(0))
}

func (loop loopSession) keepReason(probe func(int) error) string {
	switch {
	case loop.current:
		return "current session"
	case loop.attached:
		return "client attached"
	case loop.livePane:
		return "pane running"
	case loop.unknown, loop.runnerPID <= 0:
		return "state unknown"
	}
	switch err := probe(loop.runnerPID); {
	case err == nil:
		return "runner active"
	case errors.Is(err, os.ErrProcessDone), errors.Is(err, syscall.ESRCH):
		return ""
	default:
		return "runner unknown"
	}
}

func loadLoopSessions(generation uint64, current string, previous map[string]sessionInfo) tea.Msg {
	active := getTmuxServer()
	endpoints := []tmuxServerEndpoint{{spec: active}}
	activeSocket := ""
	if allServersMode {
		endpoints = scanRunningTmuxServers()
		if current != "" {
			activeSocket, _ = tmuxRunOutOn(active, "display-message", "-p", "#{socket_path}")
		}
	}
	msg := itemsMsg{generation: generation, src: srcLoopSessions, info: maps.Clone(previous), loops: make(map[string]loopSession)}
	if msg.info == nil {
		msg.info = make(map[string]sessionInfo)
	}
	maps.DeleteFunc(msg.info, func(name string, _ sessionInfo) bool {
		_, name = sessionServer(name)
		return loopSessionName.MatchString(name)
	})
	for _, endpoint := range endpoints {
		out, err := tmuxRunOutOn(endpoint.spec, "list-panes", "-a", "-F", loopPaneFormat)
		if err != nil {
			if strings.HasPrefix(out, "no server running on ") {
				continue
			}
			return loadErrMsg{generation: generation, err: fmt.Errorf("list loop sessions on %s: %w", cmp.Or(endpoint.label, "active server"), err)}
		}
		for _, loop := range parseLoopSessions(strings.Split(out, "\n"), endpoint.label) {
			loop.current = loop.name == current && (activeSocket == "" || loop.server.value == activeSocket)
			loop.reason = loop.keepReason(probeLoopRunner)
			msg.loops[loop.entry] = loop
			msg.info[loop.entry] = sessionInfo{path: loop.path}
		}
	}
	msg.items = slices.Sorted(maps.Keys(msg.loops))
	return msg
}

func (loop loopSession) pinned(pinned map[string]bool) bool {
	return pinned[loop.entry] || pinned[loop.name]
}

type loopCleanupMsg struct {
	undo    []serverResurrectSnapshot
	removed []string
	skipped int
	errors  []error
}

func (msg loopCleanupMsg) summary() string {
	summary := fmt.Sprintf("Removed %d · Skipped %d · Failed %d", len(msg.removed), msg.skipped, len(msg.errors))
	if len(msg.errors) > 0 {
		summary += " · " + msg.errors[0].Error()
	}
	return summary
}

func cleanupLoopSessions(targets []loopSession) tea.Cmd {
	return func() tea.Msg {
		var msg loopCleanupMsg
		for _, loop := range targets {
			snapshot, removed, err := removeLoopSession(loop)
			switch {
			case err != nil:
				msg.errors = append(msg.errors, fmt.Errorf("%s: %w", loop.entry, err))
			case removed:
				msg.removed = append(msg.removed, loop.entry)
				msg.undo = append(msg.undo, serverResurrectSnapshot{session: snapshot, server: loop.server})
			default:
				msg.skipped++
			}
		}
		return msg
	}
}

// loopKillGuard is the format tmux evaluates atomically with the kill, in the
// same command queue. W and P iterate all windows and panes of the target.
func loopKillGuard(loop loopSession) string {
	checks := []string{
		fmt.Sprintf("#{==:#{pid},%s}", loop.serverPID),
		fmt.Sprintf("#{==:#{session_id},%s}", loop.id),
		fmt.Sprintf("#{==:#{session_created},%s}", loop.created),
		fmt.Sprintf("#{==:#{session_name},%s}", tmuxFormatLiteral.Replace(loop.name)),
		"#{==:#{session_attached},0}",
		"#{m/r:^1+$,#{W:#{P:#{pane_dead}}}}",
	}
	guard := checks[0]
	for _, check := range checks[1:] {
		guard = "#{&&:" + guard + "," + check + "}"
	}
	return guard
}

func removeLoopSession(loop loopSession) (ResurrectSession, bool, error) {
	var empty ResurrectSession
	if loop.reason != "" || loop.pinned(loadPinned()) {
		return empty, false, nil
	}
	lines, err := tmuxRunLinesOn(loop.server, "list-panes", "-s", "-t", loop.id, "-F", loopPaneFormat)
	if err != nil {
		// A vanished target and an unreachable server both prevent cleanup.
		return empty, false, nil
	}
	fresh, ok := parseLoopSessions(lines, loop.label)[loop.name]
	if !ok || fresh.id != loop.id || fresh.created != loop.created || fresh.serverPID != loop.serverPID ||
		fresh.server != loop.server || fresh.keepReason(probeLoopRunner) != "" {
		return empty, false, nil
	}
	snapshot, ok := captureResurrectSessionOn(loop.id, loop.server)
	if !ok {
		return empty, false, errors.New("cannot save undo snapshot")
	}
	if loop.pinned(loadPinned()) || fresh.keepReason(probeLoopRunner) != "" {
		return empty, false, nil
	}

	// Single quotes keep the session ID's dollar sign literal in tmux syntax.
	out, err := tmuxRunOutOn(loop.server, "if-shell", "-F", "-t", loop.id, loopKillGuard(loop),
		"kill-session -t '"+loop.id+"'", "display-message -p skipped")
	if err != nil {
		return empty, false, fmt.Errorf("kill-session: %w", err)
	}
	return snapshot, out == "", nil
}
