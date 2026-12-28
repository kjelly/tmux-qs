package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// helpEntry is one searchable item. Keys are never written as plain text when
// the user can rebind them: "{waiting}" expands to the keys bound to that
// [keybindings] action, and "{pgup}" to a key without an action name.
type helpEntry struct {
	keys  string // space-separated keys or actions; ones without a key are left out
	label string // used instead of keys for concepts, mouse input and key pairs
	text  string // "\n" starts a new line
}

type helpCategory struct {
	name    string
	entries []helpEntry
}

// helpNoKey stands in for an action that has no key left.
const helpNoKey = "(no key)"

const (
	helpBasics = iota
	helpAgent
	helpSessions
	helpGit
	helpVim
	helpAdvanced
)

// helpCategories is the content of modeHelp. The first six Basics entries are
// the first screen a new user sees, so keep them short enough for 40x16.
var helpCategories = []helpCategory{
	helpBasics: {"Basics", []helpEntry{
		{label: "Type text", text: "Search this list"},
		{keys: "enter", text: "Switch to the selected row"},
		{keys: "tab", text: "Switch sessions / panes list"},
		{keys: "esc", text: "Back; exits only from first list"},
		{label: "Current", text: "Your workspace now; {space} opens its snippets"},
		{label: "Selected", text: "The > row; Enter and [Actions] use it"},
		{label: "Two targets", text: "Enter, {snippets}, {send}, {rename} and {kill} act on the selected row. {space} uses the current workspace, or the selected row in a pane list"},
		{keys: "down ctrl+n ctrl+j alt+n", text: "move down"},
		{keys: "up ctrl+p ctrl+k alt+p shift+tab", text: "move up"},
		{keys: "alt+/ ctrl+/", text: "search-edit mode: Space inserts a space for multi-word AND\npaste multi-word queries directly; Esc exits search and keeps query"},
		{label: "Mouse", text: "click a tab to switch Sessions / All / Waiting / Panes / Config / Files / Commands; click a row to select it, click the selected row again to open it like Enter; the target under the pointer is underlined; wheel moves the cursor, or scrolls the preview when the pointer is over it"},
		{label: "[Actions]", text: "click to open the Actions menu for the selected target; it shows the keys bound to each action\nuse mouse click (first click selects, a click on the selected item runs it), wheel, ↑/↓, Enter (A), Esc (B); the cursor skips unavailable items; destructive Kill section requires confirm\nthe confirmation starts on [Cancel]: move to [Confirm], then Enter (A)\nGeneral section needs no selected row: Undo last kill, New session, Filter by tag / group, Cleanup, Help"},
		{label: "Gamepad", text: "left stick ↑/↓ move, A Enter, B Esc, Y Space, X Backspace, extra button Tab\nTab switches sessions / panes; in the snippet list it cycles categories"},
		{keys: "[ ]", text: "cycle source tabs when input is empty"},
		{label: "Left / Right", text: "text-input cursor; never changes source"},
		{label: "{preview-up} / {preview-down}", text: "scroll preview pane"},
		{keys: "pgup pgdown", text: "page-scroll preview pane"},
		{keys: "ctrl+up ctrl+down", text: "recall previous/next input-box history"},
		{label: "Header row", text: "[Read-only] / [Actions] appear only where they apply; Current workspace"},
		{label: "Status row", text: "state (✓ done, ⚠ warning, ✗ error, … loading), then row/matches · total, then the keys that work here, Enter / Space / Esc / Tab first; hints that do not fit are left out"},
		{label: "Row order", text: "after your first key or mouse move, background updates keep rows in place; new rows are added at the end\ntyping a search, switching source or reloading sorts again"},
		{label: "Empty list", text: "says how to clear the search or create a workspace; [Actions] still opens"},
		{keys: "?", text: "open or close this help; closing restores the previous screen"},
		{label: "In this help", text: "/ search · Tab, ←/→ or a click changes category · ↑↓, PgUp/PgDn, Home/End or wheel scroll · Esc clears the search, then closes"},
		{keys: "ctrl+c", text: "quit immediately"},
	}},
	helpAgent: {"Agent", []helpEntry{
		{keys: "waiting", text: "waiting agent panes; Enter opens the exact pane"},
		{keys: "space", text: "snippets for current session or explicit pane row"},
		{keys: "snippets", text: "snippets for the selected target"},
		{label: "Snippet list", text: "Enter sends and closes · Space sends and keeps the list open · Esc back"},
		{label: "Snippet target", text: "click Current / Selected (or Ctrl-s) to switch target"},
		{label: "Snippet tabs", text: "Tab / Shift-Tab or [ / ] cycle All / Quick / Blocks / Agent categories (or click tab)"},
		{label: "Snippet order", text: "ordered by state (shell / running / waiting / approval)\nRecent prompts and usage ranking isolated per directory + command\nuser Favorites, 📝 Edit session note, and terminal keys remain available"},
		{label: "Approval", text: "approval: y/n, permission words or an agent 1. Yes menu\napproval needed defaults to Review approval request (no send on Y/A)\nhigh-risk y/allow/C-c/C-d/C-z/Enter require explicit selection\na request appearing after the list opened blocks sends; reopen"},
		{label: "Snippet extras", text: "duplicate actions deduped; paste clipboard snippet\nrecheck target pane; review or snooze agent hints"},
		{keys: "send", text: "open Send editor pinned to target (or last match on 0/N)"},
		{label: "Send editor", text: "Enter send + Enter · Alt-Enter send text only · Esc cancel"},
		{keys: "agent", text: "open AI agent; choose a new worktree from HEAD when available"},
		{keys: "detail", text: "toggle per-pane detail panel"},
		{label: "Waiting rows", text: "state, wait time, session, agent, pane and pending question\napproval / answer / turn complete / error / possible stall / quiet"},
		{label: "Waiting scope", text: "header shows monitored/total workspaces; empty list says why"},
		{label: "Waiting actions", text: "Enter view, {space} / {snippets} respond; [Actions] mark reviewed / snooze 10m"},
		{label: "Output tracking", text: "native activity; hook redraws tolerate 2s, reviewed/snooze expire on output"},
		{label: "Quiet / stalled", text: "output inactivity does not mean task completion"},
		{label: "Agent hooks", text: "tmux-qs agent-event codex|claude updates pane status"},
		{label: "Shell snippets", text: "resume saved Codex / Claude conversation"},
	}},
	helpSessions: {"Sessions", []helpEntry{
		{label: "Sessions / All", text: "running sessions + Config + zoxide directories; both tabs show the same list\ncurrent workspace last until you search; search also matches git branch\nrunning sessions only: {panes}; Config only: {configs}; zoxide only: {zoxide}"},
		{keys: "all", text: "All: same list as Sessions, the startup view"},
		{keys: "panes", text: "Panes: every pane of running sessions (command + title)\ndirectory label follows the session rule: only for same-named folders"},
		{keys: "tmux", text: "same Panes list (kept as an alias)"},
		{keys: "windows", text: "list windows of selected session and jump"},
		{keys: "configs", text: "user-defined sessions (config.toml)"},
		{keys: "zoxide", text: "zoxide directories\nHide only when session name and directory root both match"},
		{keys: "zoxide-root", text: "zoxide under current session root"},
		{keys: "find", text: "subdirs of current session (BFS, max 30)"},
		{keys: "files", text: "fuzzy-search files in selected/current directory"},
		{keys: "ssh", text: "SSH host connections view"},
		{keys: "commands", text: "Command Palette; Kill Server asks first and starts on [Cancel]"},
		{label: "%2789 + Enter", text: "jump directly to that tmux pane and its window"},
		{keys: "read-only", text: "view the selected session read-only (or click [Read-only])\nEsc returns inside tmux. Outside tmux, use prefix d."},
		{label: "{jump-next} / {jump-prev}", text: "jump to next/prev tmux session"},
		{label: "{visit-back} / {visit-fwd}", text: "visit stack back/forward"},
		{keys: "toggle-close", text: "previous/other-client workspace; keep picker on failure\nskips the current workspace's normal/-eink pair"},
		{keys: "new-session", text: "open New session editor (separate name field; empty = qs-…)"},
		{keys: "rename", text: "open Rename editor pinned to target (or last match on 0/N)"},
		{keys: "note", text: "edit selected session note; Enter save, Alt-Enter newline, Esc cancel"},
		{keys: "kill", text: "kill selected tmux session (press twice to confirm)"},
		{keys: "undo", text: "undo last kill (recreate layout/dirs only; process state lost)\nalso in [Actions] → General after a kill"},
		{keys: "pin", text: "toggle pin/unpin workspace"},
		{keys: "template", text: "apply template to selected session"},
		{keys: "toggle-eink", text: "switch selected workspace / its -eink pair"},
		{keys: "tag-filter", text: "filter by tag\nauto tags hidden by default; enable with [tags] show_auto_detected\ndetected in background; Esc returns to workspaces"},
		{keys: "group-filter", text: "filter by group"},
		{keys: "cleanup", text: "Cleanup view (stale/inactive sessions)\nprotects current, attached, pinned, and working-agent sessions\nre-verifies before kill; reports Removed / Skipped / Failed"},
		{label: "Loop Sessions", text: "open from Commands; shows tmux-ai PR / issue / review sessions"},
		{label: "Loop / Cleanup", text: "{space} / {alt+x} mark, {alt+a} mark filtered candidates, {f5} refresh\n{kill} / Clean confirms marked or cursor row (shows server/reason/count)\nEnter confirms, Esc cancels"},
	}},
	helpGit: {"Git", []helpEntry{
		{keys: "branch", text: "enter branch mode (git): Enter switches branch or opens its worktree, Esc back"},
		{keys: "copy", text: "copy entry's directory to clipboard (OSC 52)"},
		{keys: "open-remote", text: "open git remote URL in browser"},
		{keys: "agent", text: "open AI agent; can start in a new worktree from HEAD"},
		{label: "Branch search", text: "typing in Sessions / All also matches the git branch"},
		{label: "Git preview", text: "refreshed separately from live pane output"},
	}},
	helpVim: {"Vim", []helpEntry{
		{label: "--vim", text: "start with vim keys enabled; Esc switches insert/search → normal"},
		{label: "/", text: "clear the search and type a new one"},
		{label: "i / a", text: "re-enter insert mode"},
		{label: "j / k", text: "move down / up; a count such as 5j repeats"},
		{label: "gg / G", text: "first / last row"},
		{label: "dd", text: "kill the selected or marked sessions (press twice to confirm)"},
		{label: "S", text: "send the input text to all marked sessions"},
		{label: "u", text: "unmark all"},
		{label: "Space / Enter", text: "snippets / connect"},
		{label: "Esc", text: "in normal mode return one layer or exit"},
		{label: "Other keys", text: "in normal mode (vim), all insert-mode shortcuts also work, except the keys above and Ctrl-c"},
	}},
	helpAdvanced: {"Advanced", []helpEntry{
		{label: "[keybindings]", text: "config table that changes keys; this help shows the resulting keys\ntoggle-close = [\"alt+q\", \"ctrl+q\"] binds two keys; list the default key to keep it\n" + helpNoKey + " means another action took the key"},
		{label: "Path labels", text: "For distinct roots with the same folder name, only sessions named differently from that folder show parent/folder"},
		{label: "Wide layout", text: "Rows show Git branches (* = uncommitted changes). At 80+ columns the right pane also shows path, branch, window counts and preview"},
		{label: "Session preview", text: "follows the normal/e-ink target's active pane\nopens at latest output; scroll up for older lines"},
		{label: "Fuzzy ranking", text: "exact directory name first, then shortest path"},
		{label: "Loading", text: "source changes keep the newest requested list\nswitching between session and pane lists clears the rows until the new list arrives"},
		{label: "Cached sessions", text: "must still exist; closed sessions fall back to the picker"},
		{label: "Outside tmux", text: "a plain launch attaches to the last active client session\nSSH stale TMUX values fall back to the inline picker"},
		{label: "--last", text: "In tmux, switch to the previous or another client's workspace\nOpen the picker if neither is available"},
		{label: "--toggle", text: "(including Ctrl-q bindings) uses the checked exact target\nLinux ignores old popups whose terminal has closed"},
		{label: "Theme", text: "client override or exact width match from @eink-widths (default 167,165)\ntheme apply makes popup colours and borders inherit each client's terminal theme\ntheme apply limits terminal I/O to 250ms per client; reports failures and continues\nTheme settings never redirect sessions. Use {toggle-eink} or --eink for grouped sessions."},
		{label: "E-ink display", text: "on when the client is e-ink (width match or eink force); keys do not change\none color, reverse-bar cursor, [OK] / [!] / [ERROR] / [pin] / [note] / [x] instead of symbols\npreview waits 300ms after the cursor stops and holds 15s; waiting state changes show at once\nTMUX_QS_THEME only selects colors and turns this display off"},
		{label: "CLI: eink", text: "tmux-qs eink [list|set WIDTHS|add [WIDTHS]|remove [WIDTH]|reset|force|unforce|status]\neink / eink list only show widths; eink add 140,150 registers comma-separated widths\neink add without widths registers the current tmux client width"},
		{label: "Snippet config", text: "name optional; defaults to text or keys\nreuse commands with [snippet_command_sets]\npaths restrict snippets to a directory and its descendants\nsplit snippet files into XDG config snippets/*.toml"},
		{label: "Resurrect", text: "remaps floating geometry; unsupported/legacy layouts fall back to tiled panes"},
		{label: "Waiting events", text: "tmux 3.8 monitor + periodic correction; source refresh keeps selection; event_updates=false uses polling"},
		{label: "Floating backend", text: "modal waits for close before selecting; floating_modal=true opts in (3.8+)"},
	}},
}

var helpKeyToken = regexp.MustCompile(`\{([^{}]+)\}`)

// helpKey labels an action or a fixed key with the keys that work now.
func (m model) helpKey(name string) string {
	if _, ok := defaultActionKeys[name]; ok {
		return m.shortcutForAction(name)
	}
	if name == "ctrl+/" {
		name = "ctrl+_" // how terminals report Ctrl-/
	}
	return m.fixedKey(name)
}

func (m model) expandHelpKeys(text string) string {
	return helpKeyToken.ReplaceAllStringFunc(text, func(token string) string {
		if key := m.helpKey(token[1 : len(token)-1]); key != "" {
			return key
		}
		return helpNoKey
	})
}

func (m model) helpEntryLabel(entry helpEntry) string {
	if entry.keys == "" {
		return m.expandHelpKeys(entry.label)
	}
	var keys []string
	for _, name := range strings.Fields(entry.keys) {
		if key := m.helpKey(name); key != "" {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return helpNoKey
	}
	return strings.Join(keys, " / ")
}

// helpEntryLines puts the label and the text in two columns. A label wider
// than its column gets a line of its own.
func helpEntryLines(label, text string, width int) []string {
	column := 18
	if width > 0 && width < 60 {
		column = 12
	}
	indent := strings.Repeat(" ", column+4)
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = indent + lines[i]
	}
	if pad := column - lipgloss.Width(label); pad >= 0 {
		lines[0] = "  " + label + strings.Repeat(" ", pad+2) + strings.TrimLeft(lines[0], " ")
		return lines
	}
	return append([]string{"  " + label}, lines...)
}

func (m model) helpQuery() string { return strings.TrimSpace(m.helpInput.Value()) }

// helpLines renders the current category, or the matches from every category
// while a search is active. All words must match.
func (m model) helpLines() []string {
	words := strings.Fields(strings.ToLower(m.helpQuery()))
	var lines []string
	for i, category := range helpCategories {
		if len(words) == 0 && i != m.helpCategory {
			continue
		}
		titled := false
		for _, entry := range category.entries {
			label, text := m.helpEntryLabel(entry), m.expandHelpKeys(entry.text)
			haystack := strings.ToLower(category.name + " " + label + " " + text)
			if slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(haystack, word) }) {
				continue
			}
			if len(words) > 0 && !titled {
				titled = true
				lines = append(lines, "  "+category.name+":")
			}
			lines = append(lines, helpEntryLines(label, text, m.width)...)
		}
	}
	if len(lines) == 0 {
		lines = []string{"  No help matches this search", "  Esc: clear search"}
	}
	return wrapHelpLines(lines, m.width)
}

type positionedHelpTab struct {
	category int
	text     string
	x, row   int
}

// helpTabLayout wraps whole tabs. Rendering and clicks share it.
func (m model) helpTabLayout() []positionedHelpTab {
	x, row := 2, 0
	layout := make([]positionedHelpTab, 0, len(helpCategories))
	for i, category := range helpCategories {
		text := category.name
		if i == m.helpCategory && m.helpQuery() == "" {
			text = "[" + text + "]"
		}
		if x > 2 && x+lipgloss.Width(text) > m.layoutWidth() {
			x, row = 2, row+1
		}
		layout = append(layout, positionedHelpTab{category: i, text: text, x: x, row: row})
		x += lipgloss.Width(text) + 1
	}
	return layout
}

// helpTabRows is 0 when the terminal is too short for tabs and one body line.
func (m model) helpTabRows() int {
	layout := m.helpTabLayout()
	rows := layout[len(layout)-1].row + 1
	if m.height < rows+3 {
		return 0
	}
	return rows
}

func (m model) helpViewportHeight() int {
	if m.height >= 3 {
		return m.height - 2 - m.helpTabRows()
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

// helpCategoryForScreen picks the category that explains the current screen.
func (m model) helpCategoryForScreen() int {
	switch {
	case m.mode == modeSnippetSelect, m.mode == modeAgentSelect && !m.templateMode,
		m.mode == modeList && m.src == srcWaiting:
		return helpAgent
	case m.mode == modeBranch:
		return helpGit
	case m.mode == modeAgentSelect, m.mode == modeTag, m.mode == modeGroup,
		m.mode == modeList && (m.src == srcCleanup || m.src == srcLoopSessions):
		return helpSessions
	}
	return helpBasics
}

func (m *model) openHelp() {
	if m.mode != modeHelp {
		m.helpCategory = m.helpCategoryForScreen()
		m.helpReturnMode = m.mode
		m.mode = modeHelp
		m.helpOffset = 0
		m.helpSearching = false
		m.helpInput = textinput.New()
		m.helpInput.Prompt = ""
		// Ctrl-v's result would reach the screen behind Help (updateBehindHelp);
		// a terminal paste still works, via tea.PasteMsg.
		m.helpInput.KeyMap.Paste.SetEnabled(false)
		m.styleHelpInput()
		m.sizeHelpInput()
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

const helpSearchPrompt = "  Search: "

func (m *model) styleHelpInput() {
	styles := inputStyles()
	styles.Cursor.Blink = false
	m.helpInput.SetStyles(styles)
}

func (m *model) sizeHelpInput() {
	m.helpInput.SetWidth(max(1, m.layoutWidth()-lipgloss.Width(helpSearchPrompt)-1))
}

func (m *model) startHelpSearch() {
	m.helpSearching = true
	m.helpInput.Focus()
}

func (m *model) stopHelpSearch() {
	m.helpSearching = false
	m.helpInput.Blur()
}

func (m *model) clearHelpSearch() {
	m.stopHelpSearch()
	m.helpInput.SetValue("")
	m.helpOffset = 0
}

func (m *model) setHelpCategory(category int) {
	m.clearHelpSearch()
	m.helpCategory = (category + len(helpCategories)) % len(helpCategories)
}

// handleHelpKey owns every key while Help is open. Search is a separate state
// because letters, "?" and Space are text there.
func (m model) handleHelpKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := m.remapKey(keyName(msg))
	switch key {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		if m.helpSearching || m.helpQuery() != "" {
			m.clearHelpSearch()
		} else {
			m.closeHelp()
		}
		return m, nil
	case "tab":
		m.setHelpCategory(m.helpCategory + 1)
		return m, nil
	case "shift+tab":
		m.setHelpCategory(m.helpCategory - 1)
		return m, nil
	case "down", "ctrl+n", "ctrl+j", "alt+n":
		m.scrollHelp(1)
		return m, nil
	case "up", "ctrl+p", "ctrl+k", "alt+p":
		m.scrollHelp(-1)
		return m, nil
	case "pgdown":
		m.scrollHelp(m.helpViewportHeight())
		return m, nil
	case "pgup":
		m.scrollHelp(-m.helpViewportHeight())
		return m, nil
	}
	if m.helpSearching {
		if key == "enter" {
			m.stopHelpSearch()
			return m, nil
		}
		before := m.helpInput.Value()
		var cmd tea.Cmd
		m.helpInput, cmd = m.helpInput.Update(msg)
		if m.helpInput.Value() != before {
			m.helpOffset = 0
		}
		return m, cmd
	}
	switch key {
	case "?":
		m.closeHelp()
	case "/", "alt+/", "ctrl+_":
		m.startHelpSearch()
	case "right", "]":
		m.setHelpCategory(m.helpCategory + 1)
	case "left", "[":
		m.setHelpCategory(m.helpCategory - 1)
	case "j":
		m.scrollHelp(1)
	case "k":
		m.scrollHelp(-1)
	case "home", "g":
		m.helpOffset = 0
	case "end", "G":
		m.helpOffset = m.helpMaxOffset()
	}
	return m, nil
}

func (m model) handleHelpMouse(msg tea.Mouse) (tea.Model, tea.Cmd) {
	switch msg.Button {
	case tea.MouseWheelUp:
		m.scrollHelp(-1)
	case tea.MouseWheelDown:
		m.scrollHelp(1)
	case tea.MouseLeft:
		if m.height < 3 {
			return m, nil
		}
		if msg.Y == 0 {
			if button := m.helpSearchButton(); !m.helpSearching && msg.X >= 2 && msg.X < 2+lipgloss.Width(button) {
				m.startHelpSearch()
			}
			return m, nil
		}
		if msg.Y > m.helpTabRows() {
			return m, nil
		}
		for _, tab := range m.helpTabLayout() {
			if tab.row == msg.Y-1 && msg.X >= tab.x && msg.X < tab.x+lipgloss.Width(tab.text) {
				m.setHelpCategory(tab.category)
				break
			}
		}
	}
	return m, nil
}

func (m model) helpSearchButton() string {
	if key := m.fixedKey("/"); key != "" {
		return "[" + key + " Search]"
	}
	return "[Search]"
}

func (m model) helpHeaderLine() string {
	if m.helpSearching {
		return helpSearchPrompt + m.helpInput.View()
	}
	width := m.layoutWidth()
	line := "  " + m.helpSearchButton()
	if query := m.helpQuery(); query != "" {
		return m.styles.dim.Render(fitLine(line+" "+query, width))
	}
	hints := fitHints([]string{"Esc close", m.fixedHint("tab", "category"), "↑↓ / PgUp / PgDn / wheel scroll"}, width-lipgloss.Width(line)-2)
	return m.styles.dim.Render(fitLine(line+"  "+hints, width))
}

func (m model) helpTabsLines() []string {
	rows := make([]string, m.helpTabRows())
	for _, tab := range m.helpTabLayout() {
		if tab.row >= len(rows) {
			break
		}
		style := m.styles.dim
		if tab.category == m.helpCategory && m.helpQuery() == "" {
			style = m.styles.selected
		}
		if rows[tab.row] == "" {
			rows[tab.row] = " "
		}
		rows[tab.row] += " " + style.Render(tab.text)
	}
	return rows
}

// helpFooterLine shows the page, the visible lines and the search keys.
func (m model) helpFooterLine(start, end, total int) string {
	bodyH := m.helpViewportHeight()
	pages := (total + bodyH - 1) / bodyH
	page := start/bodyH + 1
	if end == total {
		page = pages
	}
	line := fmt.Sprintf("  Page %d/%d · %d–%d / %d", page, pages, start+1, end, total)
	switch {
	case start == 0 && end == total:
		line += " · All"
	case start == 0:
		line += " · Top"
	case end == total:
		line += " · End"
	}
	if m.helpSearching {
		line += " · Enter keep results · Esc clear"
	} else if m.helpQuery() != "" {
		line += " · Esc clear search"
	}
	return m.styles.dim.Render(fitLine(line, m.layoutWidth()))
}

// viewHelp renders the help overlay (modeHelp) over the full terminal: search
// row, category tabs, scrollable body and position. Short terminals drop the
// tabs first, then the search row, then the position.
func (m model) viewHelp() string {
	lines := m.helpLines()
	total := len(lines)
	bodyH := m.helpViewportHeight()
	start := min(max(0, m.helpOffset), max(0, total-bodyH))
	end := min(total, start+bodyH)

	var out []string
	if m.height >= 3 {
		out = append(out, m.helpHeaderLine())
		out = append(out, m.helpTabsLines()...)
	}
	for i := range bodyH {
		line := ""
		if start+i < end {
			line = m.styles.dim.Render(lines[start+i])
		}
		out = append(out, line)
	}
	if m.height >= 2 {
		out = append(out, m.helpFooterLine(start, end, total))
	}
	return strings.Join(out, "\n")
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
