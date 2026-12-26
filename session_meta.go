package main

import (
	"strconv"
	"strings"
	"time"
	"unicode"
)

// sessionMeta holds supplementary info about a tmux session, sourced
// from `tmux list-sessions` format variables. Used to display
// "created Nh ago" and "last active Nm ago" hints in the TUI list.
type sessionMeta struct {
	created    time.Time
	lastActive time.Time
	hasLastAct bool // tmux 3.6+ removed pane_last_activity; only true when we can read it
}

// sessionInfo combines a tmux session's working directory, window/pane
// counts, and metadata into one struct. Returned by tmuxSessionInfo()
// so the UI only needs a single `tmux list-sessions` fork for all.
type sessionInfo struct {
	path    string
	windows int
	panes   int
	// title is the terminal title of the active pane in the session's
	// active window, already filtered by sessionTitle. Empty when the
	// title says nothing the row does not already show.
	title string
	meta  sessionMeta
}

// sessionPaneFormat lists what tmuxSessionInfo reads per pane. The title
// comes last because it is the only field a program in the pane controls.
const sessionPaneFormat = "#{session_name}\t#{@tmux_qs}\t#{window_active}\t#{pane_active}\t#{pane_last}\t#{pane_current_command}\t#{host}\t#{host_short}\t#{pane_title}"

// sessionTitle reduces a pane title to the part worth a place in a session
// row. Shells set the title to the working directory and tmux defaults it to
// the hostname; both repeat what the row or the preview already shows, as do
// titles equal to the foreground command or the session name. Agents put a
// status symbol (a spinner while working) in front of their task description;
// it is dropped so the row does not change with every spinner frame.
func sessionTitle(title, session, cmd string, hosts ...string) string {
	title = strings.Join(strings.FieldsFunc(title, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
	if strings.HasPrefix(title, "/") || strings.HasPrefix(title, "~") {
		return ""
	}
	title = strings.TrimLeftFunc(title, func(r rune) bool {
		return r == ' ' || unicode.Is(unicode.So, r) || unicode.Is(unicode.Mn, r)
	})
	if title == "" || title == session || title == cmd {
		return ""
	}
	for _, host := range hosts {
		if title == host {
			return ""
		}
	}
	return title
}

// isEinkSessionName identifies the internal grouped session created by the
// explicit --eink workflow. It remains connectable by name, but should not
// appear as a separate workspace in user-facing lists.
func isEinkSessionName(name string) bool {
	return strings.HasSuffix(strings.TrimSpace(name), "-eink")
}

// tmuxSessionInfo returns a single map from session name to its
// sessionInfo (path, window/pane counts, created/last-active). This
// replaces the two separate calls (tmuxSessionPaths + tmuxSessionMeta)
// previously used in the itemsMsg hot path — one tmux fork instead of
// two. A second lightweight fork counts panes per session.
//
// The tmux format includes session_path, session_created,
// session_activity, and session_windows; pane counts are aggregated
// from a separate list-panes pass.
func tmuxSessionInfo() map[string]sessionInfo {
	out := make(map[string]sessionInfo)
	// einkActivity holds each "-eink" twin's own #{session_activity},
	// keyed by its base session name. A base session and its -eink
	// twin share the same windows/panes but track session_activity
	// independently (each has its own "current window" pointer), so
	// whichever twin the user actually attached a client to most
	// recently is the one whose activity keeps advancing. Merged into
	// the base row below so a user working via the -eink twin doesn't
	// make the (never-displayed-separately) base row look stale.
	einkActivity := make(map[string]time.Time)
	lines, err := tmuxRunLines("list-sessions", "-F",
		"#{session_name}\t#{session_path}\t#{session_created}\t#{session_activity}\t#{session_windows}")
	if err != nil {
		return out
	}
	for _, l := range lines {
		parts := strings.Split(l, "\t")
		if len(parts) < 5 {
			continue
		}
		name, path := parts[0], parts[1]
		if isEinkSessionName(name) {
			if parts[3] != "" {
				if act, err := strconv.ParseInt(parts[3], 10, 64); err == nil && act > 0 {
					einkActivity[strings.TrimSuffix(name, "-eink")] = time.Unix(act, 0)
				}
			}
			continue
		}
		created, _ := strconv.ParseInt(parts[2], 10, 64)
		windows, _ := strconv.Atoi(parts[4])
		si := sessionInfo{
			path:    path,
			windows: windows,
			meta:    sessionMeta{created: time.Unix(created, 0)},
		}
		if parts[3] != "" {
			if act, err := strconv.ParseInt(parts[3], 10, 64); err == nil && act > 0 {
				si.meta.lastActive = time.Unix(act, 0)
				si.meta.hasLastAct = true
			}
		}
		out[name] = si
	}
	mergeEinkActivity(out, einkActivity)
	// Count panes per session in a single lightweight fork. The same pass
	// picks the pane whose title represents the session: the active pane of
	// the active window, or the previously active one when the active pane
	// is the picker itself (floating backend).
	if paneLines, err := tmuxRunLines("list-panes", "-a", "-F", sessionPaneFormat); err == nil {
		titled := make(map[string]bool)
		for _, line := range paneLines {
			parts := strings.SplitN(line, "\t", 9)
			name := parts[0]
			if isEinkSessionName(name) {
				continue
			}
			si, ok := out[name]
			if !ok {
				continue
			}
			if len(parts) < 9 {
				// A tmux that does not know every field still counts panes.
				if len(parts) < 2 || !isInternalTmuxQSPane(parts[1]) {
					si.panes++
					out[name] = si
				}
				continue
			}
			if isInternalTmuxQSPane(parts[1]) {
				continue
			}
			si.panes++
			active, last := parts[3] == "1", parts[4] == "1"
			if parts[2] == "1" && (active || (last && !titled[name])) {
				si.title = sessionTitle(parts[8], name, parts[5], parts[6], parts[7])
				titled[name] = titled[name] || active
			}
			out[name] = si
		}
	}
	return out
}

// mergeEinkActivity credits each -eink twin's activity timestamp to
// its base session's meta, when that's more recent than what the
// base session already recorded on its own. Split out from
// tmuxSessionInfo so the merge logic can be unit-tested without
// shelling out to a real tmux server.
func mergeEinkActivity(out map[string]sessionInfo, einkActivity map[string]time.Time) {
	for base, einkAct := range einkActivity {
		si, ok := out[base]
		if !ok {
			continue
		}
		if !si.meta.hasLastAct || einkAct.After(si.meta.lastActive) {
			si.meta.lastActive = einkAct
			si.meta.hasLastAct = true
			out[base] = si
		}
	}
}

// tmuxSessionPaths maps tmux session name -> session working
// directory. Thin wrapper around tmuxSessionInfo() that discards the
// meta half; kept for callers that only need paths.
func tmuxSessionPaths() map[string]string {
	out := make(map[string]string)
	for name, si := range tmuxSessionInfo() {
		out[name] = si.path
	}
	return out
}

// formatAge renders a duration as a short human-readable string suitable
// for inline display: "now", "3m", "2h", "1d", "8mo", "2y".
func formatAge(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if einkDisplay() && d < time.Hour {
		return coarseAge(d)
	}
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return strconv.FormatInt(int64(d/time.Minute), 10) + "m"
	case d < 24*time.Hour:
		return strconv.FormatInt(int64(d/time.Hour), 10) + "h"
	case d < 30*24*time.Hour:
		return strconv.FormatInt(int64(d/(24*time.Hour)), 10) + "d"
	case d < 365*24*time.Hour:
		return strconv.FormatInt(int64(d/(30*24*time.Hour)), 10) + "mo"
	default:
		return strconv.FormatInt(int64(d/(365*24*time.Hour)), 10) + "y"
	}
}
