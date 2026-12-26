package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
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

// sessionTitleMinWidth is the least room a session's terminal title gets.
// Below it the clipped text says too little to be worth the columns.
const sessionTitleMinWidth = 12

// layoutRow keeps the tail (state and age) at the right edge. The name
// and Git branch share the remaining space before optional details. The
// terminal title comes last and only takes room nothing else claimed; title
// renders it for the columns it is given.
func layoutRow(name, branch, dirtyMark string, details []string, title func(width int) string, tail string, width int) string {
	if width <= 0 {
		parts := []string{name}
		if branch != "" {
			parts = append(parts, branch+dirtyMark)
		}
		parts = append(parts, details...)
		if title != nil {
			parts = append(parts, title(0))
		}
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
	if title != nil {
		if left := room - lipgloss.Width(line) - 1; left >= sessionTitleMinWidth {
			line += " " + title(left)
		}
	}
	if tail == "" {
		return line
	}
	return line + strings.Repeat(" ", max(1, width-lipgloss.Width(line)-lipgloss.Width(tail))) + tail
}

// tableMinListWidth is the list column width from which rows are laid out
// as aligned columns. A narrower list keeps the compact layout of layoutRow.
const tableMinListWidth = 60

// tableGutter separates the columns of a table row.
const tableGutter = "  "

// tableColumns holds the widths of the aligned leading cells of a group of
// rows; the zero value selects the compact layout. Workspace rows use two
// cells (name, Git branch); Panes and Waiting rows use those of rowCellSpans.
// A cell of width 0 is absent from every row and takes no column.
type tableColumns struct {
	cells [4]int
}

// start is the column at which cell i begins; i == len(cells) gives the
// column after the last aligned cell.
func (c tableColumns) start(i int) int {
	x := 0
	for _, w := range c.cells[:i] {
		if w > 0 {
			x += w + len(tableGutter)
		}
	}
	return x
}

// tableLayout is the column layout of one frame. Running sessions and the
// other rows of the workspace list (Config entries, directories) are
// measured apart, so long directory paths do not push the branch of a short
// session name across the row.
type tableLayout struct {
	running, other tableColumns
}

func (l tableLayout) columns(running bool) tableColumns {
	if running {
		return l.running
	}
	return l.other
}

// runningRow reports whether a workspace list row is a running session.
func (m model) runningRow(trimmed string) bool {
	if m.src != srcDefault && m.src != srcAll {
		return false
	}
	_, ok := m.sessionInfo[trimmed]
	return ok
}

// rowText is the visible text of a list entry without its tab envelope.
func (m model) rowText(entry string) string {
	if m.src == srcWindows || m.src == srcPanes || m.src == srcWaiting {
		return strings.SplitN(entry, "\t", 2)[0]
	}
	return entry
}

// rowCellSpans splits the text of a Panes or Waiting row into the byte
// ranges of its table cells. The first fixed cells are aligned; a last,
// optional cell (pane title, agent digest) takes the rest of the row. Other
// sources and unexpected text return nil.
//
//	Panes:   session:win.pane | cmd | title
//	Waiting: state age | session | cmd | pane | digest
func rowCellSpans(src sourceKind, text string) (spans [][2]int, fixed int) {
	switch src {
	case srcPanes:
		head, title := text, -1
		if i := strings.Index(text, "] 「"); i >= 0 && strings.HasSuffix(text, "」") {
			head, title = text[:i+1], i+len("] 「")
		}
		cmd := strings.LastIndex(head, " [")
		if cmd < 0 || !strings.HasSuffix(head, "]") {
			return nil, 0
		}
		spans = [][2]int{{0, cmd}, {cmd + 2, len(head) - 1}}
		if title >= 0 {
			spans = append(spans, [2]int{title, len(text) - len("」")})
		}
		return spans, 2
	case srcWaiting:
		const sep = " · "
		start := 0
		for len(spans) < 4 {
			i := strings.Index(text[start:], sep)
			if i < 0 {
				break
			}
			spans = append(spans, [2]int{start, start + i})
			start += i + len(sep)
		}
		spans = append(spans, [2]int{start, len(text)})
		if len(spans) < 4 {
			return nil, 0
		}
		return spans, 4
	}
	return nil, 0
}

// tableLayout measures the filtered rows, so that the columns stay put
// while the list scrolls. Each column takes its widest cell up to a share
// of the row; a longer cell runs into the next column on its own row only.
func (m model) tableLayout() tableLayout {
	width := m.listWidth()
	if width < tableMinListWidth || m.mode != modeList || m.src == srcLoopSessions || m.src == srcCleanup {
		return tableLayout{}
	}
	var layout tableLayout
	for _, idx := range m.filtered {
		entry := m.items[idx]
		text := m.rowText(entry)
		trimmed := strings.TrimSpace(text)
		cols := &layout.other
		if m.runningRow(trimmed) {
			cols = &layout.running
		}
		lead := 2 + lipgloss.Width(m.rowNamePrefix(idx, entry, trimmed))
		if spans, fixed := rowCellSpans(m.src, text); spans != nil {
			for i, span := range spans[:fixed] {
				cols.cells[i] = max(cols.cells[i], lipgloss.Width(text[span[0]:span[1]]))
			}
			cols.cells[0] = max(cols.cells[0], lead+lipgloss.Width(text[spans[0][0]:spans[0][1]]))
			continue
		}
		cols.cells[0] = max(cols.cells[0], lead+lipgloss.Width(text))
		if branch := m.annots[text]; branch != "" {
			w := lipgloss.Width(branch)
			if m.dirty[text] {
				w++
			}
			cols.cells[1] = max(cols.cells[1], w)
		}
	}
	// The list in its own order keeps each group together. A search ranks
	// the rows across both groups, which then share one set of columns.
	if strings.TrimSpace(m.input.Value()) != "" {
		for i := range layout.other.cells {
			layout.other.cells[i] = max(layout.other.cells[i], layout.running.cells[i])
		}
		layout.running = layout.other
	}
	for _, cols := range []*tableColumns{&layout.running, &layout.other} {
		cols.cells[0] = min(cols.cells[0], width*2/5)
		cols.cells[1] = min(cols.cells[1], width*3/10)
		cols.cells[2] = min(cols.cells[2], width/5)
		cols.cells[3] = min(cols.cells[3], width/5)
	}
	return layout
}

// tableCell is one cell of a table row; suffix is kept when text is cut.
type tableCell struct {
	text, suffix string
}

// layoutTableRow lays a workspace row out in the columns of cols: name,
// branch, then the details, with the tail (state and age) at the right edge.
func layoutTableRow(name, branch, dirtyMark string, details []string, title func(width int) string, tail string, width int, cols tableColumns) string {
	return layoutTableCells([]tableCell{{text: name}, {text: branch, suffix: dirtyMark}}, details, cols.start(2), title, tail, width, cols)
}

// layoutTableCells puts cells[i] at cols.start(i) and the details from
// detailStart on, with the tail at the right edge. A cell wider than its
// column pushes the rest of its row right instead of being cut, so a long
// path stays readable when the row has room for it. A cell or detail that
// no longer fits is left out. As in layoutRow, the terminal title follows the
// details when room is left for it.
func layoutTableCells(cells []tableCell, details []string, detailStart int, title func(width int) string, tail string, width int, cols tableColumns) string {
	room := width
	if tail != "" {
		room = max(1, width-lipgloss.Width(tail)-1)
	}
	// Like layoutRow, a long first cell leaves up to a third of the row to
	// the second one.
	firstRoom := room
	if len(cells) > 1 && cells[1].text != "" && room >= 24 {
		firstRoom -= len(tableGutter) + min(room/3, lipgloss.Width(cells[1].text)+lipgloss.Width(cells[1].suffix))
	}
	line := fitLine(cells[0].text, firstRoom)
	// place adds text at column start, or one gutter after a cell that
	// overran it, when at least keep columns of it fit.
	place := func(start int, text, suffix string, keep int) bool {
		lead := tableGutter
		if w := lipgloss.Width(line); w+len(tableGutter) <= start {
			lead = strings.Repeat(" ", start-w)
		}
		left := room - lipgloss.Width(line) - len(lead) - lipgloss.Width(suffix)
		if left < min(keep, lipgloss.Width(text)) {
			return false
		}
		line += lead + fitLine(text, left) + suffix
		return true
	}
	for i, cell := range cells[1:] {
		if cell.text != "" {
			place(cols.start(i+1), cell.text, cell.suffix, 3)
		}
	}
	for i, detail := range details {
		start := detailStart
		if i > 0 {
			start = 0
		}
		if !place(start, detail, "", 6) {
			break
		}
	}
	if title != nil {
		// With no details the title starts where they would.
		start := 0
		if len(details) == 0 {
			start = detailStart
		}
		lead := len(tableGutter)
		if w := lipgloss.Width(line); w+lead <= start {
			lead = start - w
		}
		if left := room - lipgloss.Width(line) - lead; left >= sessionTitleMinWidth {
			line += strings.Repeat(" ", lead) + title(left)
		}
	}
	if tail == "" {
		return line
	}
	return line + strings.Repeat(" ", max(1, width-lipgloss.Width(line)-lipgloss.Width(tail))) + tail
}

// rowTail is the state and age column of a workspace row.
func (m model) rowTail(session string) string {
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
	if age == "" {
		return ""
	}
	return m.styles.dim.Render(age)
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
