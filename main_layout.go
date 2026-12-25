package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	// previewFactLines is fixed so that late branch data cannot shift the
	// preview below it.
	previewFactLines     = 2
	previewFactMinHeight = 6
	fallbackWidth        = 80 // before the first WindowSizeMsg
	hintSeparator        = " · "
)

// fitLine clips s to width columns and marks the cut. Widths are terminal
// columns, so CJK text and styled text are measured correctly.
func fitLine(s string, width int) string {
	if width <= 0 {
		return ""
	}
	return ansi.Truncate(s, width, "…")
}

func (m model) layoutWidth() int {
	if m.width < 1 {
		return fallbackWidth
	}
	return m.width
}

func (m model) wideLayout() bool { return m.width >= previewColumnMinWidth }

// listWidth is the width of the list column; 0 means the size is unknown.
func (m model) listWidth() int {
	if m.wideLayout() {
		return m.width - previewColumnWidthFor(m.width) - 3
	}
	return m.width
}

// headerButton is a clickable label. Rendering and hit testing share the
// same slice, so a hidden button never leaves a clickable area behind.
type headerButton struct {
	label string
	x     int
}

func (m model) headerButtons() []headerButton {
	if m.mode != modeList || m.searchEdit || m.src == srcLoopSessions || m.src == srcCleanup {
		return nil
	}
	labels := []string{actionsButton}
	switch m.src {
	case srcDefault, srcAll, srcPanes, srcWaiting, srcWindows:
		labels = []string{readOnlyButton, actionsButton}
	}
	x := 2
	buttons := make([]headerButton, 0, len(labels))
	for _, label := range labels {
		buttons = append(buttons, headerButton{label: label, x: x})
		x += lipgloss.Width(label) + 1
	}
	return buttons
}

func (m model) headerButtonAt(x int) string {
	for _, button := range m.headerButtons() {
		if x >= button.x && x < button.x+lipgloss.Width(button.label) {
			return button.label
		}
	}
	return ""
}

// headerContext names what the list is about: the current workspace, that All
// repeats Sessions, the Waiting scope, or a source that has no tab of its own.
func (m model) headerContext() string {
	switch m.src {
	case srcDefault, srcAll:
		var parts []string
		if m.currentSession != "" {
			parts = append(parts, "Current: "+m.currentSession)
		}
		if m.src == srcAll {
			parts = append(parts, "same list as Sessions")
		}
		return strings.Join(parts, hintSeparator)
	case srcWaiting:
		return m.waitingScopeLabel()
	}
	if slices.ContainsFunc(sourceTabs, func(tab sourceTab) bool { return tab.src == m.src }) {
		return ""
	}
	return sourceDisplayName(m.src)
}

func (m model) headerLine() string {
	width := m.layoutWidth()
	line := ""
	switch {
	case m.mode == modeSnippetSelect:
		// Clip the target, not the process and approval state after it.
		prefix, suffix := "  Snippets → ", "  ["+m.snippetTarget.command+"]"
		if m.snippetState == snippetStateAgentApproval {
			suffix = "  [" + m.snippetTarget.command + " · approval]"
		}
		room := max(8, width-lipgloss.Width(prefix+suffix))
		line = prefix + fitLine(m.snippetTarget.label(), room) + suffix
	case m.mode == modeAgentSelect && m.templateMode:
		line = "  Select template to apply"
	case m.mode == modeAgentSelect:
		line = "  Select AI Agent to open workspace with"
	case m.mode == modeBranch:
		line = "  Git branches"
		if m.repo != "" {
			line += " · " + filepath.Base(m.repo)
		}
	case m.mode == modeTag:
		line = "  Filter by tag"
	case m.mode == modeGroup:
		line = "  Filter by group"
	case m.src == srcLoopSessions:
		line = loopSessionsHeader
	case m.src == srcCleanup:
		line = m.cleanupHeaderLine()
	case m.searchEdit:
		line = "  " + fitHints(m.keyHints(), width-2)
	default:
		line = " "
		for _, button := range m.headerButtons() {
			line += " " + button.label
		}
		if context := m.headerContext(); context != "" {
			line += "  " + context
		}
	}
	return fitLine(line, width)
}

// actionHint labels the key actually bound to a configurable action, or
// returns "" when the action has no key.
func (m model) actionHint(action, label string) string {
	key := m.shortcutForAction(action)
	if key == "" {
		return ""
	}
	return compactKey(key) + " " + label
}

// fixedHint labels a key without an action name, or returns "" when the user
// bound that key to an action.
func (m model) fixedHint(key, label string) string {
	shown := m.fixedKey(key)
	if shown == "" {
		return ""
	}
	return shown + " " + label
}

// keyHints lists the keys that work in the current source and mode, most
// important first. Keys already shown on the source tabs are left out.
func (m model) keyHints() []string {
	switch m.mode {
	case modeSnippetSelect:
		hints := []string{"Enter send/close", "Space send", "Esc back", "Tab category"}
		if m.hasSnippetTargetSwitch() {
			hints = append(hints, "^s toggle target")
		}
		return append(hints, "[ / ] category")
	case modeAgentSelect:
		if m.templateMode {
			return []string{"Enter apply", "Esc back"}
		}
		return []string{"Enter start", "Esc back"}
	case modeBranch:
		return []string{"Enter switch", "Esc back"}
	case modeTag, modeGroup:
		return []string{"Enter filter", "Esc back"}
	}
	if m.searchEdit {
		return []string{"Esc exit search", "Space inserts space", "Enter select", "↑/↓ move"}
	}
	search := m.fixedHint("alt+/", "search")
	if m.vimMode == vimNormal {
		search = "/ search"
	}
	if m.src == srcCleanup || m.src == srcLoopSessions {
		return []string{m.fixedHint("space", "mark"), m.actionHint("kill", "clean"), m.fixedHint("alt+a", "mark visible"), m.fixedHint("f5", "refresh"), "Esc back", search}
	}

	sel, selected := m.selected()
	paneRows := false
	enter := "Enter connect"
	switch m.src {
	case srcPanes, srcWaiting, srcWindows:
		paneRows, enter = true, "Enter open pane"
	case srcFiles:
		enter = "Enter open"
	case srcCommands:
		enter = "Enter run"
	}
	running := selected && m.isRunningTmuxSelection(sel)

	// A controller sends only Enter, Space, Esc and Tab, so those come first
	// and survive on a narrow screen; the keyboard-only keys follow.
	var hints []string
	if selected {
		hints = append(hints, enter)
	}
	switch {
	case running && paneRows:
		// Space and Ctrl-s address the same pane here.
		hints = append(hints, m.fixedHint("space", "snippets"))
	case selected && !paneRows && m.currentSession != "" && (m.src == srcDefault || m.src == srcAll):
		hints = append(hints, m.fixedHint("space", "current snippets"))
	}
	if len(m.returnStack) > 0 || !m.atHomeSource() {
		hints = append(hints, "Esc back")
	}
	if m.src == srcPanes {
		hints = append(hints, m.fixedHint("tab", "sessions"))
	} else {
		hints = append(hints, m.fixedHint("tab", "panes"))
	}
	hints = append(hints, m.fixedHint("?", "help"))
	if running && !paneRows {
		hints = append(hints, m.actionHint("snippets", "snippets"))
	}
	hints = append(hints, search)
	if running {
		hints = append(hints, m.actionHint("kill", "kill"))
	}
	if selected && m.src != srcFiles && entryDir(sel, m.sessionPaths) != "" {
		hints = append(hints, m.actionHint("branch", "branches"), m.actionHint("copy", "copy path"))
	}
	return hints
}

// fitHints joins the hints that fit. A hint is shown whole or not at all.
func fitHints(hints []string, width int) string {
	out := ""
	for _, hint := range hints {
		if hint == "" {
			continue
		}
		next := hint
		if out != "" {
			next = out + hintSeparator + hint
		}
		if lipgloss.Width(next) <= width {
			out = next
		}
	}
	return out
}

// statusState is the one place that picks the icon and color of a result:
// ✓ success, ⚠ warning, ✗ error, … loading.
func (m model) statusState() (string, lipgloss.Style) {
	result, failed := "", false
	if m.mode == modeList && m.src == srcLoopSessions {
		result, failed = m.loopCleanup.result, m.loopCleanup.failed
	} else if m.mode == modeList && m.src == srcCleanup {
		result, failed = m.cleanup.result, m.cleanup.failed
	}
	switch {
	case m.sendConfirm != "":
		return glyph("✓", "[OK]") + " " + m.sendConfirm, m.styles.success
	case m.noteConfirm != "":
		return glyph("✓", "[OK]") + " " + m.noteConfirm, m.styles.success
	case m.copyConfirm != "":
		return glyph("✓", "[OK]") + " copied " + m.copyConfirm, m.styles.success
	case m.errText != "" && m.pendingKill != "":
		return glyph("⚠", "[!]") + " " + m.errText, m.styles.warn
	case m.errText != "":
		return glyph("✗", "[ERROR]") + " " + m.errText, m.styles.err
	case result != "":
		if len(m.killedUndo) > 0 {
			if undo := m.actionHint("undo", "undo layout only"); undo != "" {
				result += hintSeparator + undo
			}
		}
		if failed {
			return glyph("⚠", "[!]") + " " + result, m.styles.warn
		}
		return glyph("✓", "[OK]") + " " + result, m.styles.success
	case m.snippetTargetLoading && m.mode == modeSnippetSelect:
		return "… Switching target", m.styles.dim
	case m.loading:
		return "… Loading", m.styles.dim
	case len(m.killedUndo) > 0:
		text := fmt.Sprintf("%s Killed %d", glyph("✓", "[OK]"), len(m.killedUndo))
		if undo := m.actionHint("undo", "undo"); undo != "" {
			text += hintSeparator + undo
		}
		return text, m.styles.success
	case m.mode == modeList && m.src != srcWaiting && m.waiting.totalWaiting > 0:
		return fmt.Sprintf("%s %d waiting", glyph("⚠", "[!]"), m.waiting.totalWaiting), m.styles.warn
	}
	return "", m.styles.dim
}

// positionLabel reads "row/matches · total".
func (m model) positionLabel() string {
	total := m.entryCount()
	if len(m.filtered) == 0 {
		return fmt.Sprintf("0 matches · %d total", total)
	}
	return fmt.Sprintf("%d/%d · %d total", m.cursor+1, len(m.filtered), total)
}

// statusLine shows the state first, then the position, then as many key
// hints as the remaining width allows.
func (m model) statusLine() string {
	width := m.layoutWidth()
	line, used := "", 0
	add := func(text string, style lipgloss.Style) {
		if used > 0 {
			line += "  "
			used += 2
		}
		line += style.Render(text)
		used += lipgloss.Width(text)
	}
	if text, style := m.statusState(); text != "" {
		add(fitLine(strings.Join(strings.Fields(text), " "), width), style)
	}
	if position := m.positionLabel(); used == 0 || used+2+lipgloss.Width(position) <= width {
		add(fitLine(position, width), m.styles.dim)
	}
	if m.mode == modeList && m.searchEdit && m.src != srcCleanup && m.src != srcLoopSessions {
		return line // the header already shows the search keys
	}
	if hints := fitHints(m.keyHints(), width-used-2); hints != "" {
		add(hints, m.styles.dim)
	}
	return line
}

// emptyListLines explains an empty list and how to leave it.
func (m model) emptyListLines() []string {
	create := ""
	if m.mode == modeList {
		switch m.src {
		case srcDefault, srcAll, srcPanes, srcConfigs, srcZoxide, srcZoxideRoot, srcFind:
			if key := m.shortcutForAction("new-session"); key != "" {
				create = key + ": create workspace"
			}
		}
	}
	// Search-edit mode takes text only; leave it before using a shortcut.
	leave := ""
	if m.searchEdit {
		leave = "Esc, then "
	}
	var lines []string
	filter := m.tagFilter
	if filter == "" {
		filter = m.groupFilter
	}
	switch {
	case strings.TrimSpace(m.input.Value()) != "":
		lines = []string{"No matches", "Ctrl-u: clear search"}
		if m.mode == modeList && m.vimMode == vimNormal {
			lines[1] = "/ then Ctrl-u: clear search"
		}
	case m.mode != modeList:
		return nil
	case filter != "":
		lines = []string{"No matches for filter " + filter}
		if key := m.shortcutForAction("all"); key != "" {
			lines = append(lines, leave+key+": show all")
		}
	case len(m.items) > 0:
		return nil
	case m.src == srcDefault || m.src == srcAll:
		lines = []string{"No sessions, Config entries or directories"}
	case create != "":
		lines = []string{"No entries in " + sourceDisplayName(m.src)}
	default:
		return []string{"No entries in " + sourceDisplayName(m.src)}
	}
	if create != "" {
		lines = append(lines, leave+create)
	}
	return lines
}

// layoutRow keeps the tail (state and age) at the right edge. The name
// and Git branch share the remaining space before optional details.
func layoutRow(name, branch, dirtyMark string, details []string, tail string, width int) string {
	if width <= 0 {
		parts := []string{name}
		if branch != "" {
			parts = append(parts, branch+dirtyMark)
		}
		parts = append(parts, details...)
		if tail != "" {
			parts = append(parts, tail)
		}
		return strings.Join(parts, " ")
	}
	room := width
	if tail != "" {
		room = max(1, width-lipgloss.Width(tail)-1)
	}
	// Reserve up to a third for the branch when the workspace name is long.
	// Short names leave the rest available, including space for the dirty mark.
	nameRoom := room
	if branch != "" && room >= 24 {
		nameRoom -= 1 + min(room/3, lipgloss.Width(branch)+lipgloss.Width(dirtyMark))
	}
	line := fitLine(name, nameRoom)
	if branch != "" {
		left := room - lipgloss.Width(line) - 1 - lipgloss.Width(dirtyMark)
		if left >= min(3, lipgloss.Width(branch)) {
			line += " " + fitLine(branch, left) + dirtyMark
		}
	}
	for _, detail := range details {
		left := room - lipgloss.Width(line) - 1
		if left < min(6, lipgloss.Width(detail)) {
			break
		}
		line += " " + fitLine(detail, left)
	}
	if tail == "" {
		return line
	}
	return line + strings.Repeat(" ", max(1, width-lipgloss.Width(line)-lipgloss.Width(tail))) + tail
}

// rowTail is the state and age column of a workspace row.
func (m model) rowTail(session string, waiting bool) string {
	age := ""
	if meta, ok := m.sessionMeta[session]; ok {
		ref := meta.lastActive
		if !meta.hasLastAct || ref.IsZero() {
			ref = meta.created
		}
		if !ref.IsZero() {
			age = formatAge(time.Since(ref))
		}
	}
	if !waiting {
		return m.styles.dim.Render(age)
	}
	state := m.styles.warn.Render(glyph("⚠", "[!]") + " waiting")
	if age == "" {
		return state
	}
	return state + m.styles.dim.Render(fmt.Sprintf(" %4s", age))
}

// previewFacts is the fixed block above the scrolling preview: path, then
// branch and window counts of the selected row.
func (m model) previewFacts() []string {
	if !m.wideLayout() || m.mode != modeList || (&m).listHeight() < previewFactMinHeight {
		return nil
	}
	sel, ok := m.selected()
	if !ok || m.src == srcCommands || m.src == srcSSH {
		return nil
	}
	path := entryDir(sel, m.sessionPaths)
	if fields := strings.SplitN(sel, "\t", 4); len(fields) == 4 && fields[3] != "" {
		path = fields[3]
	}
	if m.src == srcFiles {
		path = filepath.Join(m.fileSearchDir, sel)
	}
	if path == "" {
		return nil
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if path == home || strings.HasPrefix(path, home+"/") {
			path = "~" + strings.TrimPrefix(path, home)
		}
	}
	if m.previewSettling() {
		return make([]string, previewFactLines)
	}
	width := previewColumnWidthFor(m.width)
	const pathLabel = "Path: "
	if extra := lipgloss.Width(pathLabel+path) - width; extra > 0 {
		// The end of a path identifies it, so clip the start. A cut that
		// lands inside a double-width character removes one cell less
		// than asked, so widen it until the line fits.
		full := path
		for n := extra + 1; n <= lipgloss.Width(full)+1; n++ {
			path = ansi.TruncateLeft(full, n, "…")
			if lipgloss.Width(pathLabel+path) <= width {
				break
			}
		}
	}

	raw := m.items[m.filtered[m.cursor]]
	var facts []string
	for _, key := range []string{raw, strings.SplitN(raw, "\t", 2)[0]} {
		if branch := m.annots[key]; branch != "" {
			if m.dirty[key] {
				branch += "*"
			}
			facts = append(facts, "Branch: "+branch)
			break
		}
	}
	if info, ok := m.sessionInfo[strings.TrimSpace(sessionKeyForItem(sel))]; ok && info.windows > 0 {
		facts = append(facts, fmt.Sprintf("Windows: %d", info.windows), fmt.Sprintf("Panes: %d", info.panes))
	}
	// The counts are short; clip the branch name rather than lose them.
	if len(facts) == 3 {
		counts := strings.Join(facts[1:], hintSeparator)
		facts = []string{fitLine(facts[0], max(9, width-lipgloss.Width(hintSeparator+counts))), counts}
	}
	return []string{
		m.styles.branch.Render(pathLabel + path),
		m.styles.branch.Render(fitLine(strings.Join(facts, hintSeparator), width)),
	}
}

// previewHeight is the number of rows left for the scrolling preview.
func (m *model) previewHeight() int {
	h := m.listHeight()
	if len(m.previewFacts()) > 0 {
		h -= previewFactLines
	}
	return h
}
