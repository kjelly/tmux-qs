package main

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const cleanupPaneFormat = "#{session_name}\t#{session_id}\t#{session_created}\t#{session_activity}\t#{pid}\t#{session_attached}\t#{socket_path}\t#{session_path}\t#{pane_dead}\t#{pane_current_command}\t#{pane_title}\t#{@tmux_qs}"

const cleanupInactiveThreshold = 7 * 24 * time.Hour

// tmuxFormatLiteral escapes text used as an argument inside a #{...} format.
var tmuxFormatLiteral = strings.NewReplacer("#", "##", ",", "#,", "}", "#}")

type cleanupSession struct {
	entry, label, name, id, created, serverPID, path string
	staleReason, keepReason                          string
	server                                           tmuxServerSpec
	attached, agentBusy, current, unknown            bool
	lastActive                                       time.Time
	hasLastAct                                       bool
	createdTime                                      time.Time
}

func (c cleanupSession) serverLabel() string {
	if c.label != "" {
		return c.label
	}
	if c.server.value != "" {
		return filepath.Base(c.server.value)
	}
	return "default"
}

func (c cleanupSession) pinned(pinned map[string]bool) bool {
	return pinned[c.entry] || pinned[c.name]
}

func (c cleanupSession) evalKeepReason() string {
	switch {
	case c.current:
		return "current session"
	case c.attached:
		return "client attached"
	case c.agentBusy:
		return "agent working"
	case c.unknown, c.id == "":
		return "state unknown"
	default:
		return ""
	}
}

func isAgentPane(cmd, title string, opts WatchingConfig) bool {
	if isAgentCommand(cmd, opts) {
		return true
	}
	if cmd != "node" && cmd != "nodejs" && cmd != "python" && cmd != "python3" {
		return false
	}
	for _, token := range strings.Fields(title) {
		if isAgentCommand(token, opts) {
			return true
		}
	}
	return false
}

func isCurrentCleanupSession(name, socket, current, activeSocket string) bool {
	if current == "" {
		return false
	}
	if name != current && name != einkBaseSession(current) {
		return false
	}
	return activeSocket == "" || socket == activeSocket
}

func parseCleanupSessions(lines []string, label string, opts WatchingConfig, now time.Time) map[string]cleanupSession {
	all := make(map[string]cleanupSession)
	einkActivity := make(map[string]time.Time)
	einkAttached := make(map[string]bool)
	for _, line := range lines {
		if line == "" {
			continue
		}
		fields := strings.SplitN(line, "\t", 12)
		if len(fields) == 0 || fields[0] == "" {
			continue
		}
		if len(fields) >= 12 && isInternalTmuxQSPane(strings.TrimSpace(fields[11])) {
			continue
		}
		name := fields[0]
		if isEinkSessionName(name) {
			base := strings.TrimSuffix(name, "-eink")
			if len(fields) >= 4 && fields[3] != "" {
				if act, err := strconv.ParseInt(fields[3], 10, 64); err == nil && act > 0 {
					t := time.Unix(act, 0)
					if prev, ok := einkActivity[base]; !ok || t.After(prev) {
						einkActivity[base] = t
					}
				}
			}
			if len(fields) >= 6 {
				if attached, err := strconv.Atoi(fields[5]); err == nil && attached > 0 {
					einkAttached[base] = true
				}
			}
			continue
		}
		c, exists := all[name]
		if !exists {
			c.entry, c.label, c.name = name, label, name
			if label != "" {
				c.entry = "[" + label + "] " + name
			}
		}
		if len(fields) < 11 {
			c.unknown = true
			all[name] = c
			continue
		}
		id, created, activityStr, serverPID := fields[1], fields[2], fields[3], fields[4]
		server := tmuxServerSpec{flag: "-S", value: fields[6]}
		if c.id != "" && (id != c.id || created != c.created || serverPID != c.serverPID || server != c.server) {
			c.unknown = true
		}
		c.id, c.created, c.serverPID, c.server, c.path = id, created, serverPID, server, fields[7]
		if createdSec, err := strconv.ParseInt(created, 10, 64); err == nil && createdSec > 0 {
			c.createdTime = time.Unix(createdSec, 0)
		}
		if activityStr != "" {
			if act, err := strconv.ParseInt(activityStr, 10, 64); err == nil && act > 0 {
				t := time.Unix(act, 0)
				if !c.hasLastAct || t.After(c.lastActive) {
					c.lastActive = t
					c.hasLastAct = true
				}
			}
		}
		attached, err := strconv.Atoi(fields[5])
		c.attached = c.attached || attached > 0
		deadField := fields[8]
		if deadField == "0" && isAgentPane(fields[9], fields[10], opts) {
			c.agentBusy = true
		}
		c.unknown = c.unknown || err != nil || attached < 0 ||
			(deadField != "0" && deadField != "1") || !strings.HasPrefix(server.value, "/") ||
			!loopSessionIdentity.MatchString(strings.Join([]string{id, created, serverPID}, "\t"))
		all[name] = c
	}

	out := make(map[string]cleanupSession)
	for name, c := range all {
		if einkAct, ok := einkActivity[name]; ok {
			if !c.hasLastAct || einkAct.After(c.lastActive) {
				c.lastActive = einkAct
				c.hasLastAct = true
			}
		}
		if einkAttached[name] {
			c.attached = true
		}
		if _, err := os.Stat(c.path); os.IsNotExist(err) {
			c.staleReason = "missing path"
		} else {
			ref := c.lastActive
			if !c.hasLastAct || ref.IsZero() {
				ref = c.createdTime
			}
			if !ref.IsZero() && now.Sub(ref) > cleanupInactiveThreshold {
				days := int(now.Sub(ref) / (24 * time.Hour))
				c.staleReason = fmt.Sprintf("inactive %dd", days)
			}
		}
		if c.staleReason != "" {
			out[name] = c
		}
	}
	return out
}

func loadCleanupSessions(generation uint64, current string, previous map[string]sessionInfo) tea.Msg {
	active := getTmuxServer()
	endpoints := []tmuxServerEndpoint{{spec: active}}
	activeSocket := ""
	if allServersMode {
		endpoints = scanRunningTmuxServers()
		setAllServerEndpoints(endpoints)
		if current != "" {
			activeSocket, _ = tmuxRunOutOn(active, "display-message", "-p", "#{socket_path}")
		}
	} else if current != "" {
		activeSocket, _ = tmuxRunOutOn(active, "display-message", "-p", "#{socket_path}")
	}
	opts := loadConfig().toWatchingConfig().compilePatterns()
	return loadCleanupSessionsOn(endpoints, generation, current, activeSocket, previous, opts)
}

func loadCleanupSessionsOn(endpoints []tmuxServerEndpoint, generation uint64, current, activeSocket string, previous map[string]sessionInfo, opts WatchingConfig) tea.Msg {
	msg := itemsMsg{
		generation: generation,
		src:        srcCleanup,
		info:       maps.Clone(previous),
		cleanups:   make(map[string]cleanupSession),
	}
	if msg.info == nil {
		msg.info = make(map[string]sessionInfo)
	}
	now := time.Now()
	for _, endpoint := range endpoints {
		out, err := tmuxRunOutOn(endpoint.spec, "list-panes", "-a", "-F", cleanupPaneFormat)
		if err != nil {
			if strings.HasPrefix(out, "no server running on ") {
				continue
			}
			return loadErrMsg{generation: generation, err: fmt.Errorf("list stale sessions on %s: %w", cmp.Or(endpoint.label, "active server"), err)}
		}
		for _, c := range parseCleanupSessions(strings.Split(out, "\n"), endpoint.label, opts, now) {
			c.current = isCurrentCleanupSession(c.name, c.server.value, current, activeSocket)
			c.keepReason = c.evalKeepReason()
			msg.cleanups[c.entry] = c
			msg.info[c.entry] = sessionInfo{
				path: c.path,
				meta: sessionMeta{
					created:    c.createdTime,
					lastActive: c.lastActive,
					hasLastAct: c.hasLastAct,
				},
			}
		}
	}
	msg.items = slices.Sorted(maps.Keys(msg.cleanups))
	return msg
}

type cleanupResultMsg struct {
	undo    []serverResurrectSnapshot
	removed []string
	skipped int
	errors  []error
}

func (msg cleanupResultMsg) summary() string {
	summary := fmt.Sprintf("Removed %d · Skipped %d · Failed %d", len(msg.removed), msg.skipped, len(msg.errors))
	if len(msg.errors) > 0 {
		summary += " · " + msg.errors[0].Error()
	}
	return summary
}

func cleanupStaleSessions(targets []cleanupSession, opts WatchingConfig, current, currentSocket string) tea.Cmd {
	return func() tea.Msg {
		var msg cleanupResultMsg
		for _, target := range targets {
			snapshot, removed, err := removeCleanupSession(target, opts, current, currentSocket)
			switch {
			case err != nil:
				msg.errors = append(msg.errors, fmt.Errorf("%s: %w", target.entry, err))
			case removed:
				msg.removed = append(msg.removed, target.entry)
				msg.undo = append(msg.undo, serverResurrectSnapshot{session: snapshot, server: target.server})
			default:
				msg.skipped++
			}
		}
		return msg
	}
}

// cleanupKillGuard is the format tmux evaluates atomically with the kill.
func cleanupKillGuard(target cleanupSession) string {
	checks := []string{
		fmt.Sprintf("#{==:#{pid},%s}", target.serverPID),
		fmt.Sprintf("#{==:#{session_id},%s}", target.id),
		fmt.Sprintf("#{==:#{session_created},%s}", target.created),
		fmt.Sprintf("#{==:#{session_name},%s}", tmuxFormatLiteral.Replace(target.name)),
		"#{==:#{session_attached},0}",
	}
	guard := checks[0]
	for _, check := range checks[1:] {
		guard = "#{&&:" + guard + "," + check + "}"
	}
	return guard
}

func removeCleanupSession(target cleanupSession, opts WatchingConfig, current, currentSocket string) (ResurrectSession, bool, error) {
	var empty ResurrectSession
	if target.keepReason != "" || target.pinned(loadPinned()) {
		return empty, false, nil
	}
	out, err := tmuxRunOutOn(target.server, "list-panes", "-s", "-t", target.id, "-F", cleanupPaneFormat)
	if err != nil {
		if strings.Contains(out, "can't find session") || strings.HasPrefix(out, "no server running") {
			return empty, false, nil
		}
		return empty, false, fmt.Errorf("verify session: %w", err)
	}
	fresh, ok := parseCleanupSessions(strings.Split(out, "\n"), target.label, opts, time.Now())[target.name]
	if !ok {
		return empty, false, nil
	}
	fresh.current = isCurrentCleanupSession(fresh.name, fresh.server.value, current, currentSocket)
	if fresh.id != target.id || fresh.created != target.created || fresh.serverPID != target.serverPID ||
		fresh.server != target.server || fresh.staleReason == "" || fresh.evalKeepReason() != "" {
		return empty, false, nil
	}
	snapshot, ok := captureResurrectSessionOn(target.id, target.server)
	if !ok {
		return empty, false, errors.New("cannot save undo snapshot")
	}
	if target.pinned(loadPinned()) {
		return empty, false, nil
	}

	out, err = tmuxRunOutOn(target.server, "if-shell", "-F", "-t", target.id, cleanupKillGuard(target),
		"kill-session -t '"+target.id+"'", "display-message -p skipped")
	if err != nil {
		return empty, false, fmt.Errorf("kill-session: %w", err)
	}
	return snapshot, out == "", nil
}
