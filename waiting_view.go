package main

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// watchScope records which workspaces one watcher pass inspected. It stays
// zero for a snapshot seeded from the cross-process cache, which has no scope.
type watchScope struct {
	known         bool
	pinnedOnly    bool
	monitored     int // sessions inspected for waiting agents
	total         int // sessions on the server(s)
	agents        int // agent panes inside monitored sessions
	failedServers int // unreadable servers in all-servers mode
}

func (s watchScope) add(other watchScope) watchScope {
	s.known = s.known || other.known
	s.pinnedOnly = s.pinnedOnly || other.pinnedOnly
	s.monitored += other.monitored
	s.total += other.total
	s.agents += other.agents
	s.failedServers += other.failedServers
	return s
}

func collectWatchScope(states map[paneKey]paneState, self paneKey, opts WatchingConfig, pinned map[string]bool) watchScope {
	scope := watchScope{known: true, pinnedOnly: opts.PinnedOnly}
	seen := map[string]bool{}
	for k, s := range states {
		if isEinkSessionName(k.session) {
			continue
		}
		monitored := !opts.PinnedOnly || pinned[k.session]
		if !seen[k.session] {
			seen[k.session] = true
			scope.total++
			if monitored {
				scope.monitored++
			}
		}
		// The picker's own pane is no agent, but its workspace still counts.
		if monitored && k != self && isAllowedPane(s, opts) {
			scope.agents++
		}
	}
	return scope
}

// detectionConfigured is false when no usable command name is configured, for
// example commands = [""]. An empty list falls back to the defaults.
func (w WatchingConfig) detectionConfigured() bool {
	for _, names := range [][]string{w.Commands, w.IdleShells} {
		for _, name := range names {
			if strings.TrimSpace(name) != "" {
				return true
			}
		}
	}
	return false
}

// waitingScopeLabel is the always-visible scope summary in the Waiting header.
func (m model) waitingScopeLabel() string {
	scope := m.waiting.scope
	coverage := ""
	if scope.known {
		kind := "All"
		if scope.pinnedOnly {
			kind = "Pinned"
		}
		coverage = fmt.Sprintf("%s %d/%d workspaces", kind, scope.monitored, scope.total)
	}
	switch {
	case !m.watchOpt.detectionConfigured():
		return "Detection off"
	case m.watchErrs > 0 && coverage != "":
		return "Read failed · last scan: " + coverage
	case m.watchErrs > 0:
		return "Read failed"
	case coverage == "":
		return "Scanning…"
	case scope.failedServers > 0:
		return fmt.Sprintf("%s · %d server(s) unreadable", coverage, scope.failedServers)
	}
	return fmt.Sprintf("%s · %d agent(s)", coverage, scope.agents)
}

// waitingEmptyLines explains why the Waiting list has no rows: the reason
// first, then what the user can do about it.
func (m model) waitingEmptyLines() []string {
	scope := m.waiting.scope
	pinHint := "Pin a running workspace in Sessions"
	if key := m.shortcutForAction("pin"); key != "" {
		pinHint += " (" + key + ")"
	}
	const allHint = "or set waiting.pinned_only = false"
	hasPins := false
	for _, pinned := range m.pinned {
		hasPins = hasPins || pinned
	}
	switch {
	case !m.watchOpt.detectionConfigured():
		return []string{"Agent detection is not enabled", "Set waiting.commands in config.toml"}
	case m.watchErrs > 0:
		return []string{"Cannot read tmux panes; retrying", briefText(m.watchLastErr, 200)}
	case !scope.known:
		return []string{"Scanning workspaces for agents…"}
	case scope.pinnedOnly && scope.monitored == 0 && scope.failedServers == 0 && !hasPins:
		return []string{"No pinned workspaces to monitor", pinHint, allHint}
	case scope.pinnedOnly && scope.monitored == 0 && scope.failedServers == 0:
		return []string{"No running workspace is pinned", pinHint, allHint}
	}
	lines := []string{"No agents waiting", fmt.Sprintf("%d agent(s) in %d monitored workspace(s)", scope.agents, scope.monitored)}
	if scope.failedServers > 0 {
		lines = append(lines, fmt.Sprintf("%d server(s) could not be read", scope.failedServers))
	} else if scope.monitored < scope.total {
		lines = append(lines, fmt.Sprintf("%d unpinned workspace(s) not monitored", scope.total-scope.monitored))
	}
	return lines
}

// A question ends its line with "?", optionally followed by its choices.
// Footers such as "? for shortcuts" do not match.
var (
	questionLinePattern = regexp.MustCompile(`\S\s?\?(\s*[\[(].*)?$`)
	yesNoLinePattern    = regexp.MustCompile(`(?i)[\[(]y(es)?/no?[\])]`)
	menuOptionPattern   = regexp.MustCompile(`^\d+[.)]\s`)
	genericAskPattern   = regexp.MustCompile(`(?i)^(do you want to|would you like to)`)
)

// pendingQuestion extracts what the agent is asking from the end of its
// captured screen. A generic "Do you want to proceed?" is followed by the
// lines above it, which name the command or edit being approved.
func pendingQuestion(state, buf string) string {
	if state != "approval needed" && state != "answer needed" {
		return ""
	}
	var lines []string
	for line := range strings.SplitSeq(sanitizePanePreview(buf), "\n") {
		if line = strings.TrimFunc(line, isPromptDecoration); line != "" {
			lines = append(lines, line)
		}
	}
	lines = lines[max(0, len(lines)-15):]
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		if menuOptionPattern.MatchString(line) || !questionLinePattern.MatchString(line) && !yesNoLinePattern.MatchString(line) {
			continue
		}
		if genericAskPattern.MatchString(line) && i > 0 {
			line += " — " + strings.Join(lines[max(0, i-2):i], " · ")
		}
		return briefText(line, 160)
	}
	return ""
}

func isPromptDecoration(r rune) bool {
	return r == ' ' || r == '\t' || r == '\r' || r == '>' || r == '›' || r == '❯' || (r >= '─' && r <= '╿')
}

// digest is the short content summary for a row: the pending question when
// one is visible, else the reported task or last reply.
func (p waitingPane) digest() string {
	for _, text := range []string{p.question, p.task, p.summary} {
		if text != "" {
			return text
		}
	}
	return ""
}

// waitingDetailLine keeps the target pane and question of the selected row
// readable on narrow terminals, where the row is clipped and has no preview.
func (m model) waitingDetailLine(entry string) string {
	parts := strings.SplitN(entry, "\t", 4)
	if len(parts) < 3 {
		return ""
	}
	for _, p := range m.waiting.panes {
		if p.session != parts[1] || p.paneID != parts[2] {
			continue
		}
		text := fmt.Sprintf("    └ %s.%d", p.window, p.index)
		if digest := p.digest(); digest != "" {
			text += " · " + digest
		}
		return m.styles.dim.Render(lipgloss.NewStyle().MaxWidth(max(1, m.width)).Render(text)) + "\n"
	}
	return ""
}

// waitingActionCmd marks the selected Waiting pane reviewed or snoozes it
// without opening the snippet picker. The result reuses the snippet message.
func (m model) waitingActionCmd(action SnippetConfig) (tea.Model, tea.Cmd) {
	selected, ok := m.selected()
	if !ok || !hasPaneEnvelope(selected) {
		m.errText = "no target selected"
		return m, nil
	}
	bare, label, server := m.tmuxContextForEntry(selected)
	return m, func() tea.Msg {
		target, err := resolvePaneTargetOn(bare, server)
		target.serverLabel = label
		if err == nil {
			if action.Snooze {
				err = snoozePaneAgent(target, 10*time.Minute)
			} else {
				err = acknowledgePaneAgent(target)
			}
		}
		return snippetSendMsg{target: target, snippet: action, err: err}
	}
}
