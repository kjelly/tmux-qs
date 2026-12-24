package main

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// helpText is the static help overlay shown in modeHelp. It is split
// into a "list of bindings" the user can scan, plus a hint on how to
// dismiss. Kept short and aligned so it reads well inside a popup.
var helpText = []string{
	"  tmux-qs · key bindings",
	"  SSH stale TMUX values fall back to the inline picker",
	"  Outside tmux, a plain launch attaches to the last active client session",
	"  Cached sessions must still exist; closed sessions fall back to the picker",
	"  Theme: client override or exact width match from @eink-widths (default 167,165)",
	"  theme apply makes popup colours and borders inherit each client's terminal theme",
	"  theme apply limits terminal I/O to 250ms per client; reports failures and continues",
	"  Theme settings never redirect sessions. Use Alt-e or --eink for grouped sessions.",
	"  CLI: tmux-qs eink [list|set WIDTHS|add [WIDTHS]|remove [WIDTH]|reset|force|unforce|status]",
	"  eink / eink list only show widths; eink add 140,150 registers comma-separated widths",
	"  eink add without widths registers the current tmux client width",
	"",
	"  ↑ / ↓             move cursor",
	"  Mouse click tabs   switch Sessions / All / Waiting / Tmux / Panes / Config / Files / Commands",
	"  Mouse left click   select a list row",
	"  Mouse wheel        move cursor up/down",
	"  [ / ]              cycle source tabs when input is empty",
	"  Left / Right        text-input cursor; never changes source",
	"  Loading            source changes keep the newest requested list",
	"  Tab               toggle session / window mode",
	"  Shift-Tab         move cursor up",
	"  Ctrl-n / Ctrl-p   move cursor",
	"  Alt-n / Alt-p     move cursor",
	"  Ctrl-j / Ctrl-k   move cursor",
	"  Alt-j / Alt-k     jump to next/prev tmux session",
	"  Alt-← / Alt-→     visit stack back/forward",
	"  Alt-q (default)   previous/other-client workspace; keep picker on failure",
	"                    [keybindings] toggle-close = [\"alt+q\", \"ctrl+q\"]",
	"                    skips the current workspace's normal/-eink pair",
	"                    --toggle (including Ctrl-q bindings) uses the checked exact target",
	"                    Linux ignores old popups whose terminal has closed",
	"  Alt-↑ / Alt-↓     scroll preview pane",
	"  Session preview   follows the normal/e-ink target's active pane",
	"                    opens at latest output; scroll up for older lines",
	"  Git preview       refreshed separately from live pane output",
	"  Ctrl-↑ / Ctrl-↓   recall previous/next input-box history",
	"  PgUp / PgDn       page-scroll preview pane",
	"",
	"  Enter             connect to selected entry",
	"  %2789 + Enter     jump directly to that tmux pane and its window",
	"  Alt-l / Read-only  view the selected session read-only",
	"                    Esc returns inside tmux. Outside tmux, use prefix d.",
	"  Click [Actions]    open Actions menu for selected target (shows actual shortcuts)",
	"                    source-aware actions; destructive Kill section requires confirm",
	"                    use mouse click, wheel, ↑/↓, Enter (A), Esc (B)",
	"  Alt-Enter         open Send editor pinned to target (or last match on 0/N)",
	"  Send editor       Enter send + Enter · Alt-Enter send text only · Esc cancel",
	"  Space             snippets for current session or explicit pane row",
	"  Ctrl-s            snippets for the selected target",
	"  Snippets: Target  click Current / Selected (or Ctrl-s) to switch target",
	"  Alt-/ / Ctrl-/    search-edit mode: Space inserts space for multi-word AND",
	"                    paste multi-word queries directly; Esc exits search and keeps query",
	"  Loop / Cleanup    Space marks the selected candidate",
	"  Snippets: [ / ]     cycle All / Quick / Blocks / Agent categories (or click tab)",
	"                    ordered by state (shell / running / waiting / approval)",
	"                    approval: y/n, permission words or an agent 1. Yes menu",
	"                    approval needed defaults to Review approval request (no send on Y/A)",
	"                    high-risk y/allow/C-c/C-d/C-z/Enter require explicit selection",
	"                    a request appearing after the list opened blocks sends; reopen",
	"                    duplicate actions deduped; paste clipboard snippet",
	"                    recheck target pane; review or snooze agent hints",
	"                    Recent prompts and usage ranking isolated per directory + command",
	"                    user Favorites, 📝 Edit session note, and terminal keys remain available",
	"                    config name optional; defaults to text or keys",
	"                    reuse commands with [snippet_command_sets]",
	"                    paths restrict snippets to a directory and its descendants",
	"                    split snippet files into XDG config snippets/*.toml",
	"  Alt-m             open New session editor (separate name field; empty = qs-…)",
	"  Ctrl-r            open Rename editor pinned to target (or last match on 0/N)",
	"  Ctrl-l            edit selected session note; Enter save, Esc cancel",
	"  Note editor       Alt-Enter inserts a newline",
	"  Ctrl-d            kill selected tmux session (press twice to confirm)",
	"  Alt-u             undo last kill (recreate layout/dirs only; process state lost)",
	"  Ctrl-v            list windows of selected session and jump",
	"  Ctrl-b            enter branch mode (git)",
	"  Ctrl-y            copy entry's directory to clipboard (OSC 52)",
	"  Alt-o             open git remote URL in browser",
	"  Alt-e             switch selected workspace / its -eink pair",
	"  Alt-v             open AI agent; choose a new worktree from HEAD when available",
	"  Alt-t             apply template to selected session",
	"  Alt-i             toggle pin/unpin workspace",
	"  Alt-f             subdirs of current session (BFS, max 30)",
	"  Ctrl-,            filter by tag",
	"  Ctrl-;            filter by group",
	"  Auto tags         hidden by default; enable with [tags] show_auto_detected",
	"                    detected in background; Esc returns to workspaces",
	"  Ctrl-Space        toggle per-pane detail panel",
	"  Esc               exit search-edit mode (keep query), return one layer, or exit",
	"                    cancels Send / Rename / New session editors without changing search",
	"  Esc (vim)         insert/search→normal; in normal mode return one layer or exit",
	"  Ctrl-c            quit immediately",
	"",
	"  Ctrl-a            All: same list as Sessions, the startup view",
	"  Sessions / All    running sessions + Config + zoxide directories",
	"                    current workspace last until you search; search also matches git branch",
	"                    running sessions only: Ctrl-t; Config only: Ctrl-g; zoxide only: Ctrl-x",
	"  Fuzzy ranking     exact directory name first, then shortest path",
	"  Ctrl-w            waiting agent panes; Enter opens the exact pane",
	"  Waiting rows      state, wait time, session, agent, pane and pending question",
	"                    approval / answer / turn complete / error / possible stall / quiet",
	"  Header row        [Read-only] / [Actions] appear only where they apply; Current workspace",
	"  Status row        state (✓ done, ⚠ warning, ✗ error, … loading), then row/matches · total,",
	"                    then the keys that work here; hints that do not fit are left out",
	"  Wide layout       80+ columns: name, state and age on the left; path, branch, windows",
	"                    and preview on the right. Narrower terminals use one column",
	"  Empty list        says how to clear the search or create a workspace",
	"  Waiting scope     header shows monitored/total workspaces; empty list says why",
	"  Waiting actions   Enter view, Space / Ctrl-s respond; [Actions] mark reviewed / snooze 10m",
	"  Output tracking   native activity; hook redraws tolerate 2s, reviewed/snooze expire on output",
	"  Quiet / stalled   output inactivity does not mean task completion",
	"  Agent hooks       tmux-qs agent-event codex|claude updates pane status",
	"  Shell snippets    resume saved Codex / Claude conversation",
	"  Ctrl-t            tmux sessions (per-pane: cwd + title)",
	"  Ctrl-g            user-defined sessions (config.toml)",
	"  Ctrl-x            zoxide directories",
	"                    Hide only when session name and directory root both match",
	"  Alt-r             zoxide under current session root",
	"  Ctrl-f            fuzzy-search files in selected/current directory",
	"  Alt-c             Cleanup view (stale/inactive sessions)",
	"                    Space / Alt-x mark, Alt-a mark filtered candidates, F5 refresh",
	"                    Ctrl-d / Clean confirms marked or cursor row (shows server/reason/count)",
	"                    protects current, attached, pinned, and working-agent sessions",
	"                    re-verifies before kill; reports Removed / Skipped / Failed",
	"  Ctrl-e            active panes view",
	"  Ctrl-h            SSH host connections view",
	"  Ctrl-o            Command Palette",
	"  Loop Sessions     open from Commands; shows tmux-ai PR / issue / review sessions",
	"                    Space / Alt-x mark, Alt-a mark filtered candidates, F5 refresh",
	"                    Ctrl-d / Clean opens confirmation; Enter confirms, Esc cancels",
	"  Resurrect: remaps floating geometry; unsupported/legacy layouts fall back to tiled panes",
	"",
	"  ?                 toggle this help (↑↓ / PgUp / PgDn / wheel scroll)",
	"                    ? or Esc closes help and restores the previous screen",
	"  Waiting: tmux 3.8 monitor + periodic correction; source refresh keeps selection; event_updates=false uses polling",
	"  Floating backend: modal waits for close before selecting; floating_modal=true opts in (3.8+)",
	"",
	"  In normal mode (vim), all insert-mode shortcuts above also work,",
	"  except j/k/G/gg/dd/yy/S/u/Space/Enter/esc/ctrl+c — those have their",
	"  own vim meanings. i/a re-enter insert mode; / clears + enters.",
}

func (m model) helpLines() []string {
	return wrapHelpLines(helpText, m.width)
}

func (m model) helpViewportHeight() int {
	if m.height >= 3 {
		return m.height - 2
	}
	return 1
}

func (m model) helpMaxOffset() int {
	return max(0, len(m.helpLines())-m.helpViewportHeight())
}

func (m *model) clampHelpScroll() {
	m.helpOffset = min(max(0, m.helpOffset), m.helpMaxOffset())
}

func (m *model) scrollHelp(delta int) {
	m.helpOffset += delta
	m.clampHelpScroll()
}

func (m *model) openHelp() {
	if m.mode != modeHelp {
		m.helpReturnMode = m.mode
		m.mode = modeHelp
		m.helpOffset = 0
	}
}

func (m *model) closeHelp() {
	if m.mode != modeHelp {
		return
	}
	ret := m.helpReturnMode
	if ret == modeHelp {
		ret = modeList
	}
	m.mode = ret
	m.helpReturnMode = modeList
	m.helpOffset = 0
}

func wrapHelpLines(lines []string, width int) []string {
	if width <= 0 {
		out := make([]string, len(lines))
		copy(out, lines)
		return out
	}
	var out []string
	for _, line := range lines {
		if line == "" {
			out = append(out, "")
			continue
		}
		if lipgloss.Width(line) <= width {
			out = append(out, line)
			continue
		}
		out = append(out, wrapHelpLine(line, width)...)
	}
	return out
}

func helpContinuationIndent(line string, width int) string {
	lead := 0
	for lead < len(line) && line[lead] == ' ' {
		lead++
	}
	// Detect two-column binding entries: leading spaces, key label, then 2+ spaces, then description.
	i := lead
	for i < len(line) {
		if line[i] == ' ' && i+1 < len(line) && line[i+1] == ' ' {
			j := i
			for j < len(line) && line[j] == ' ' {
				j++
			}
			if j < len(line) {
				descCol := lipgloss.Width(line[:j])
				if descCol <= width-12 {
					return strings.Repeat(" ", descCol)
				}
			}
			break
		}
		i++
	}
	maxIndent := max(0, width-12)
	indent := min(lead+2, maxIndent)
	if lead >= 4 {
		indent = min(lead, maxIndent)
	}
	return strings.Repeat(" ", indent)
}

func wrapHelpLine(line string, width int) []string {
	contIndent := helpContinuationIndent(line, width)
	contIndentWidth := lipgloss.Width(contIndent)
	lead := 0
	for lead < len(line) && line[lead] == ' ' {
		lead++
	}
	prefix := line[:lead]
	if lipgloss.Width(prefix) >= width {
		prefix = ""
	}
	rest := line[lead:]

	// Break rest into alternating runs of non-whitespace tokens, keeping spacing
	// between tokens so two-column alignment is preserved on the first line.
	var parts []string
	start := 0
	for i := 0; i < len(rest); {
		if rest[i] == ' ' {
			start = i
			for i < len(rest) && rest[i] == ' ' {
				i++
			}
			parts = append(parts, rest[start:i])
		} else {
			start = i
			for i < len(rest) && rest[i] != ' ' {
				i++
			}
			parts = append(parts, rest[start:i])
		}
	}

	var out []string
	cur := prefix
	curWidth := lipgloss.Width(cur)
	pendingSpace := ""

	flush := func() {
		out = append(out, strings.TrimRight(cur, " "))
		cur = contIndent
		curWidth = contIndentWidth
		pendingSpace = ""
	}

	appendHard := func(word string) {
		for _, r := range word {
			rs := string(r)
			rw := lipgloss.Width(rs)
			if curWidth+rw > width && strings.TrimSpace(cur) != "" {
				flush()
			}
			if curWidth+rw > width && curWidth > 0 {
				// Even continuation indent leaves no room for this rune; start flush-left.
				cur = ""
				curWidth = 0
			}
			cur += rs
			curWidth += rw
		}
	}

	for _, part := range parts {
		if part[0] == ' ' {
			pendingSpace = part
			continue
		}
		pw := lipgloss.Width(part)
		sw := lipgloss.Width(pendingSpace)
		if curWidth+sw+pw <= width {
			cur += pendingSpace + part
			curWidth += sw + pw
			pendingSpace = ""
			continue
		}
		if strings.TrimSpace(cur) != "" {
			flush()
		}
		pendingSpace = ""
		if curWidth+pw <= width {
			cur += part
			curWidth += pw
			continue
		}
		// Single word exceeds line width; if indent prevents fitting it, try flush-left first.
		if curWidth > 0 && pw <= width {
			cur = part
			curWidth = pw
			continue
		}
		appendHard(part)
	}
	if len(out) == 0 || strings.TrimSpace(cur) != "" {
		out = append(out, strings.TrimRight(cur, " "))
	}
	return out
}
