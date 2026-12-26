package main

import (
	tea "charm.land/bubbletea/v2"
	"fmt"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
)

// layout constants used by View(). Kept here so view-related magic
// numbers live in one place. 80 is the column-count threshold at which
// the right-side preview pane appears.
const (
	previewColumnMinWidth = 80
)

func previewColumnWidthFor(total int) int {
	// At the minimum width retain the historical 39-column preview. Wider
	// terminals, notably e-ink clients, give the preview about 45% of the
	// available space while preserving at least 20 columns for navigation.
	return min(max(39, total*45/100), total-23)
}

func (m model) View() tea.View {
	v := tea.NewView(m.applyHover(m.renderView()))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion
	return v
}

func (m model) renderView() string {
	// Help overlay short-circuits the normal layout.
	if m.mode == modeHelp {
		return m.viewHelp()
	}
	if m.mode == modeSessionNote {
		return m.viewSessionNote()
	}
	if m.mode == modeActionInput {
		return m.viewActionInput()
	}
	if m.mode == modeActions {
		return m.viewActionsMenu()
	}
	if m.mode == modeList && m.src == srcLoopSessions && (m.loopCleanup.running || len(m.loopCleanup.targets) > 0) {
		return m.viewLoopConfirmation()
	}
	if m.mode == modeList && m.src == srcCleanup && (m.cleanup.running || len(m.cleanup.targets) > 0) {
		return m.viewCleanupConfirmation()
	}

	var b strings.Builder

	for i := 0; i < m.inputPad; i++ {
		b.WriteString("\n")
	}

	prompt := m.src.prompt()
	switch m.mode {
	case modeBranch:
		prompt = "🌿  "
	case modeAgentSelect, modeSnippetSelect:
		prompt = "🤖  "
	}
	prompt = glyph(prompt, "Search: ")
	// In vimNormal mode, blur the textinput (no cursor) and show
	// a "NORMAL" indicator instead of the prompt icon. The input
	// text is still visible so the user can see their query.
	if m.mode == modeList && m.searchEdit {
		indicator := m.styles.selected.Render("-- SEARCH --")
		sep := m.styles.dim.Render("│")
		inputPad := m.styles.dim.Render(" ")
		b.WriteString(indicator + " " + sep + " " + inputPad + m.input.View() + "\n")
	} else if m.mode == modeList && m.vimMode == vimNormal {
		m.input.Blur()
		countPrefix := ""
		if m.vimCount != "" {
			countPrefix = m.vimCount
		}
		indicator := m.styles.warn.Render("-- NORMAL --")
		if countPrefix != "" {
			indicator = m.styles.warn.Render("-- NORMAL " + countPrefix + " --")
		}
		// Visual separator between the mode indicator and the
		// user's input. The `│` (U+2502) reuses the same
		// symbol and dim style as the preview-pane left/right
		// divider (line below), so the two visual regions in
		// the popup share one design language. The trailing
		// dim space after the divider adds a small extra gap
		// so the input feels like its own block rather than
		// butting up against the rule.
		sep := m.styles.dim.Render("│")
		inputPad := m.styles.dim.Render(" ")
		b.WriteString(indicator + " " + sep + " " + inputPad + m.input.View() + "\n")
	} else {
		b.WriteString(prompt + m.input.View() + "\n")
	}
	if m.mode == modeSnippetSelect {
		b.WriteString(m.snippetCategoriesLine() + "\n")
		if m.hasSnippetTargetSwitch() {
			b.WriteString(m.snippetTargetBarLine() + "\n")
		}
	} else {
		b.WriteString(m.sourceTabsLine() + "\n")
	}
	b.WriteString(m.styles.dim.Render(m.headerLine()) + "\n")
	if m.mode == modeSnippetSelect && m.width < previewColumnMinWidth {
		b.WriteString(m.viewSnippetInlinePreview())
	}

	h := m.listHeight()
	end := m.offset + m.listItemCapacity()
	if end > len(m.filtered) {
		end = len(m.filtered)
	}

	// Prepare left column lines
	var leftLines []string
	leftWidth := m.listWidth()
	previewWidth := 0
	if m.wideLayout() {
		previewWidth = previewColumnWidthFor(m.width)
	}

	if m.mode == modeSnippetSelect && len(m.filtered) == 0 {
		if m.snippetClipboardPending {
			leftLines = append(leftLines, m.styles.dim.Render("  Reading clipboard…"))
		} else if m.snippetEmptyUnavailable {
			leftLines = append(leftLines, m.styles.dim.Render("  Clipboard unavailable"))
		} else if m.activeSnippetCategory() != "All" && len(m.snippetChoices) == 0 {
			leftLines = append(leftLines, m.styles.dim.Render("  No snippets in "+m.activeSnippetCategory()))
		}
	}
	if m.mode == modeTag && m.tagsLoading && len(m.filtered) == 0 {
		leftLines = append(leftLines, m.styles.dim.Render("  Detecting tags…"))
	}
	if m.mode == modeList && m.src == srcLoopSessions && !m.loading && len(m.items) == 0 && m.errText == "" {
		leftLines = append(leftLines, m.styles.dim.Render("  No loop sessions"))
	}
	if m.mode == modeList && m.src == srcCleanup && !m.loading && len(m.items) == 0 && m.errText == "" {
		leftLines = append(leftLines, m.styles.dim.Render("  No stale sessions"))
	}
	if m.mode == modeList && m.src == srcWaiting && len(m.items) == 0 {
		for _, line := range m.waitingEmptyLines() {
			leftLines = append(leftLines, m.styles.dim.Render(lipgloss.NewStyle().MaxWidth(max(1, leftWidth)).Render("  "+line)))
		}
		leftLines = leftLines[:min(len(leftLines), h)]
	}
	if len(m.filtered) == 0 && len(leftLines) == 0 && !m.loading {
		if m.loadFailed && m.errText != "" {
			leftLines = append(leftLines, m.styles.err.MaxWidth(max(1, leftWidth)).Render("  Load failed: "+m.errText))
		} else {
			for _, line := range m.emptyListLines() {
				leftLines = append(leftLines, m.styles.dim.Render(fitLine("  "+line, max(1, leftWidth))))
			}
			leftLines = leftLines[:min(len(leftLines), h)]
		}
	}

	layout := m.tableLayout()
	m.rowCols = &layout
	for row := m.offset; row < end; row++ {
		idx := m.filtered[row]
		// A terminal expands a tab to the next stop while the width
		// calculation counts it as zero, so a tab can wrap the row.
		line := strings.ReplaceAll(m.renderEntry(idx, row == m.cursor), "\t", " ")
		if leftWidth > 0 {
			line = fitLine(line, leftWidth)
		}
		leftLines = append(leftLines, line)
		// Inline detail line (only used when screen width is narrow, otherwise preview pane is used)
		if (m.showDetail || m.src == srcWaiting) && row == m.cursor && m.width < previewColumnMinWidth {
			if d := m.detailLine(); d != "" {
				detailLines := strings.Split(strings.TrimSuffix(d, "\n"), "\n")
				if limit := m.detailLineCount(); len(detailLines) > limit {
					detailLines = detailLines[:limit]
				}
				for _, dl := range detailLines {
					leftLines = append(leftLines, fitLine(dl, m.layoutWidth()))
				}
			}
		}
	}
	// Pad leftLines to h
	for len(leftLines) < h {
		leftLines = append(leftLines, "")
	}

	// Prepare right column lines (if screen width is wide enough)
	var rightLines []string
	if m.width >= previewColumnMinWidth {
		preview := m.previewContent
		if m.mode == modeSnippetSelect {
			preview = m.snippetPanePreview()
		} else if !m.previewSettling() {
			preview = m.previewWithSessionNote(m.previewEntry, preview)
		}
		facts := m.previewFacts()
		bodyH := h - len(facts)
		lineCount := strings.Count(preview, "\n") + 1
		// Apply scroll offset: skip the first m.previewOffset lines
		// (so the user can scroll DOWN through long previews).
		offset := min(max(0, m.previewOffset), lineCount)
		row := 0
		for l := range strings.SplitSeq(preview, "\n") {
			row++
			if row <= offset {
				continue
			}
			if len(rightLines) >= bodyH {
				break
			}
			styled := l
			if lipgloss.Width(styled) > previewWidth {
				styled = lipgloss.NewStyle().MaxWidth(previewWidth).Render(styled)
			}
			rightLines = append(rightLines, styled)
		}
		// If the preview is scrolled (or can scroll), replace the
		// last visible line with a compact scroll-position indicator
		// like "↓ 12/40" so the user knows there's more content.
		if lineCount > bodyH || offset > 0 {
			// Preserve the indicator on the final content line. Pane-tail
			// following must still show the latest output above Git details.
			if len(rightLines) > 0 && lineCount-offset <= bodyH {
				// Replace last line with the indicator.
				rightLines = append(rightLines[:len(rightLines)-1],
					m.styles.dim.Render(fmt.Sprintf("↓ %d/%d", offset+1, lineCount)))
			}
		}
		rightLines = append(facts, rightLines...)
	}
	// Pad rightLines to h
	for len(rightLines) < h {
		rightLines = append(rightLines, "")
	}

	// Join left and right columns side-by-side
	if m.width >= previewColumnMinWidth {
		leftW := leftWidth
		for i := 0; i < h; i++ {
			leftLine := leftLines[i]
			if leftLen := lipgloss.Width(leftLine); leftLen < leftW {
				leftLine += strings.Repeat(" ", leftW-leftLen)
			}
			b.WriteString(leftLine + m.styles.dim.Render(" │ ") + rightLines[i] + "\n")
		}
	} else {
		for i := 0; i < h; i++ {
			b.WriteString(leftLines[i] + "\n")
		}
	}

	b.WriteString(m.statusLine())
	return b.String()
}

func (m model) viewSessionNote() string {
	var b strings.Builder
	b.WriteString(m.styles.selected.Render("  "+glyph("📝 ", "")+"Session note · "+m.noteSession) + "\n")
	b.WriteString(m.styles.dim.Render("  Enter save · Esc cancel · Alt-Enter newline · Ctrl-C quit") + "\n")
	b.WriteString(m.noteEditor.View())
	b.WriteString("\n")
	b.WriteString(m.styles.dim.Render("  Notes are stored per tmux server and session name."))
	return b.String()
}

func (m model) previewWithSessionNote(entry, content string) string {
	note := m.sessionNoteForEntry(entry)
	if note == "" {
		return content
	}

	var b strings.Builder
	b.WriteString("Session Note:\n")
	for _, line := range strings.Split(note, "\n") {
		b.WriteString("  ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	if content != "" {
		b.WriteByte('\n')
		b.WriteString(content)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func (m model) snippetPanePreview() string {
	head := "Target: " + m.snippetTarget.label() + "\nProcess: " + m.snippetTarget.command + "\nState: " + m.snippetState.label() + "\n\n"
	if m.snippetPreview == "" {
		return head + "(no pane output)"
	}
	return head + m.snippetPreview
}

// viewSnippetInlinePreview shows the latest target output on narrow
// terminals, where the side preview cannot be rendered. The header line above
// it already names the target.
func (m model) viewSnippetInlinePreview() string {
	lines := strings.Split(m.snippetPreview, "\n")
	const maxLines = 3
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	var b strings.Builder
	for _, line := range lines {
		if lipgloss.Width(line) > m.width-2 {
			line = lipgloss.NewStyle().MaxWidth(m.width - 2).Render(line)
		}
		b.WriteString(m.styles.dim.Render("  "+line) + "\n")
	}
	return b.String()
}

func (m model) snippetInlinePreviewLineCount() int {
	lines := strings.Split(m.snippetPreview, "\n")
	return min(len(lines), 3)
}

// detailLine renders the per-pane detail for the cursor row, indented
// under the list. Returns "" if there's nothing useful to show. Used
// when m.showDetail is true.
func (m model) detailLine() string {
	if m.mode != modeList || len(m.filtered) == 0 {
		return ""
	}
	idx := m.filtered[m.cursor]
	entry := strings.TrimSpace(m.items[idx])
	if m.src == srcWaiting {
		return m.waitingDetailLine(entry)
	}
	panes := m.waiting.panesFor(entry)
	if len(panes) == 0 {
		return ""
	}
	var b strings.Builder
	for _, p := range panes {
		age := formatAge(p.ttyIdle)
		b.WriteString(m.styles.dim.Render(fmt.Sprintf("    └ %s @ %s.%d · %s · %s",
			p.cmd, p.window, p.index, p.signal, age)))
		b.WriteString("\n")
	}
	return b.String()
}

func (m model) renderEntry(idx int, isCursor bool) string {
	var b strings.Builder
	if isCursor {
		b.WriteString(m.styles.cursor.Render("> "))
	} else {
		b.WriteString("  ")
	}

	if m.mode == modeAgentSelect || m.mode == modeSnippetSelect {
		text := glyph(m.items[idx], strings.TrimPrefix(m.items[idx], "📝 "))
		if isCursor {
			text = m.renderSelected(text)
		}
		b.WriteString(text)
		return b.String()
	}

	if m.mode == modeBranch {
		e := m.branches[idx]
		text := e.name
		var note string
		switch {
		case e.current:
			note = " *current"
		case e.worktreePath != "":
			note = " ⇒ " + e.worktreePath
		case e.remote:
			note = " (remote)"
		}
		if isCursor {
			text = m.renderSelected(text)
		}
		b.WriteString(text)
		b.WriteString(m.styles.dim.Render(note))
		return b.String()
	}

	entry := m.items[idx]
	if m.mode == modeList && m.src == srcLoopSessions {
		loop := m.loops[entry]
		badge := "CANDIDATE"
		if reason := m.loopKeepReason(loop); reason != "" {
			badge = "KEEP · " + reason
		}
		if m.loopCleanup.marked[entry] {
			b.WriteString(m.styles.success.Render(glyph("✓", "[x]") + " "))
		}
		text := highlightMatches(entry, m.matchIdx[idx], m.styles.highlight)
		if isCursor {
			text = m.renderSelected(text)
		}
		b.WriteString(m.styles.dim.Render(badge) + "  " + text)
		return b.String()
	}
	if m.mode == modeList && m.src == srcCleanup {
		c := m.cleanups[entry]
		badge := "CANDIDATE"
		if reason := m.cleanupKeepReason(c); reason != "" {
			badge = "KEEP · " + reason
		} else if c.staleReason != "" {
			badge = "CANDIDATE · " + c.staleReason
		}
		if m.cleanup.marked[entry] {
			b.WriteString(m.styles.success.Render(glyph("✓", "[x]") + " "))
		}
		text := highlightMatches(entry, m.matchIdx[idx], m.styles.highlight)
		if isCursor {
			text = m.renderSelected(text)
		}
		b.WriteString(m.styles.dim.Render(badge) + "  " + text)
		return b.String()
	}
	rawItem := m.rowText(entry)
	trimmed := strings.TrimSpace(rawItem)
	layout := m.rowCols
	if layout == nil {
		l := m.tableLayout()
		layout = &l
	}
	running := m.runningRow(trimmed)
	cols := layout.columns(running)
	table := cols.cells[0] > 0
	// Apply fuzzy-match highlighting to the raw item text BEFORE
	// prepending the mark/pin prefixes (so the prefixes don't get
	// falsely highlighted) and BEFORE the isCursor style (so the
	// highlight's bold attribute persists even on the cursor row).
	//
	// In srcAll / srcDefault mode the fuzzy engine was given
	// "item  branch" (model.compositeEntryText), so the match
	// indices span both segments and are split here.
	branch := m.annots[rawItem]
	itemIdx, branchIdx := m.matchIdx[idx], []int(nil)
	if (m.src == srcAll || m.src == srcDefault) && branch != "" {
		itemIdx, branchIdx = splitCompositeMatches(len(rawItem), itemIdx)
	}
	// Panes and Waiting rows become table cells in a wide list.
	var spans [][2]int
	if table {
		spans, _ = rowCellSpans(m.src, rawItem)
	}
	cellText := func(span [2]int) string {
		var cellIdx []int
		for _, i := range itemIdx {
			if i >= span[0] && i < span[1] {
				cellIdx = append(cellIdx, i-span[0])
			}
		}
		return highlightMatches(rawItem[span[0]:span[1]], cellIdx, m.styles.highlight)
	}
	var text string
	switch {
	case spans != nil:
		text = cellText(spans[0])
	case !isCursor && !running && m.src != srcFiles && pathParentLen(rawItem) > 0:
		// The directory name identifies the row; its parent path recedes.
		cut := pathParentLen(rawItem)
		text = highlightMatchesOn(rawItem[:cut], itemIdx, m.styles.highlight, func(plain string) string { return m.styles.dim.Render(plain) }) + cellText([2]int{cut, len(rawItem)})
	default:
		text = highlightMatches(rawItem, itemIdx, m.styles.highlight)
	}
	text = m.rowNamePrefix(idx, entry, trimmed) + text
	var details []string
	if m.hasSessionNote(entry) {
		if m.src == srcWaiting {
			if session, server, ok := noteTargetForEntry(entry, m.windowsServerLabel); ok {
				first, _, _ := strings.Cut(m.sessionNotes[sessionNoteKey(session, server)], "\n")
				details = append(details, m.styles.dim.Render(glyph("📝", "[note]")+" "+briefText(first, 40)))
			}
		} else {
			details = append(details, m.styles.dim.Render(glyph("📝", "[note]")))
		}
	}
	if isCursor {
		text = m.renderSelected(text)
	}
	b.WriteString(text)
	var dirtyMark string
	if branch != "" {
		branch = m.styles.branch.Render(highlightMatches(branch, branchIdx, m.styles.highlight))
		if m.dirty[rawItem] {
			dirtyMark = m.styles.warn.Render("*")
		}
	}
	// Window/pane counts for existing tmux sessions.
	if si, ok := m.sessionInfo[trimmed]; ok && si.windows > 0 && !m.wideLayout() {
		details = append(details, m.styles.dim.Render(fmt.Sprintf("%dw %dp", si.windows, si.panes)))
	}
	if si, ok := m.sessionInfo[trimmed]; ok && si.path != "" && showPathWhenDuplicate(m.cfg()) {
		_, session := sessionServer(trimmed)
		if label := sessionPathLabel(session, si.path); label != "" {
			details = append(details, m.styles.dim.Render(label))
		}
	}
	if m.src == srcPanes && showPathWhenDuplicate(m.cfg()) {
		if label := panePathLabel(entry, m.dupBasenames); label != "" {
			details = append(details, m.styles.dim.Render(label))
		}
	}
	// Tags for entries that have them (config-defined, or auto-detected
	// when enabled in [tags]).
	if tags := m.entryDisplayTags(trimmed); len(tags) > 0 {
		details = append(details, m.styles.dim.Render("["+strings.Join(tags, ", ")+"]"))
	}
	// Group for entries that have one (config-defined only). Groups
	// are rendered as a short prefix in the dim color so the user
	// can scan for "is this session in my work group?" at a glance.
	if g := entryGroup(trimmed); g != "" {
		details = append(details, m.styles.dim.Render("≡ "+g))
	}
	if spans != nil {
		cells := []tableCell{{text: b.String()}}
		for _, span := range spans[1:] {
			cell := cellText(span)
			if isCursor {
				cell = m.renderSelected(cell)
			}
			cells = append(cells, tableCell{text: cell})
		}
		if branch != "" {
			details = append([]string{branch + dirtyMark}, details...)
		}
		return layoutTableCells(cells, details, 0, nil, m.rowTail(trimmed), m.listWidth(), cols)
	}
	var title func(int) string
	if si, ok := m.sessionInfo[trimmed]; ok && si.title != "" && m.cfg().UI.ShowSessionTitle() {
		title = func(width int) string {
			text := si.title
			if width > 0 {
				// The brackets take two columns each.
				text = fitLine(text, width-4)
			}
			return m.styles.dim.Render("「" + text + "」")
		}
	}
	if table {
		return layoutTableRow(b.String(), branch, dirtyMark, details, title, m.rowTail(trimmed), m.listWidth(), cols)
	}
	return layoutRow(b.String(), branch, dirtyMark, details, title, m.rowTail(trimmed), m.listWidth())
}

// rowNamePrefix is the pin, current and mark labels ahead of a row's name.
func (m model) rowNamePrefix(idx int, entry, trimmed string) string {
	prefix := ""
	if m.pinned[trimmed] {
		prefix = glyph("📌", "[pin]") + " "
	}
	if m.currentWorkspaceRow(entry) {
		prefix += "[current] "
	}
	if m.marked != nil && m.marked[idx] {
		prefix += m.styles.success.Render(glyph("✓", "[x]") + " ")
	}
	return prefix
}

// highlightMatches returns s with the characters at the given byte
// offsets rendered with the highlight style. Indices are byte offsets
// into the original s; multi-byte runes are handled correctly because
// the function walks the string rune-by-rune and highlights the whole
// rune whenever any byte of it is in the index set.
//
// Out-of-range or empty index sets are a no-op (returns s unchanged).
// Duplicate indices pointing at the same rune are merged (the rune is
// only rendered once).
func highlightMatches(s string, indices []int, style lipgloss.Style) string {
	return highlightMatchesOn(s, indices, style, func(plain string) string { return plain })
}

// pathParentLen is the length of the parent part of a path-like row name,
// up to and including its last slash; 0 when the name is not a path.
func pathParentLen(name string) int {
	if !strings.HasPrefix(name, "~/") && !strings.HasPrefix(name, "/") {
		return 0
	}
	cut := strings.LastIndex(strings.TrimRight(name, "/"), "/") + 1
	if cut >= len(name) {
		return 0
	}
	return cut
}

// highlightMatchesOn is highlightMatches with the unmatched text passed
// through base, for text that as a whole carries a style of its own.
func highlightMatchesOn(s string, indices []int, style lipgloss.Style, base func(string) string) string {
	if s == "" {
		return s
	}
	if len(indices) == 0 {
		return base(s)
	}
	// Mark every byte that belongs to a rune containing at least one
	// match index. Then walk the string rune-by-rune and emit
	// alternating styled / unstyled segments.
	highlight := make(map[int]bool, len(indices))
	for _, i := range indices {
		if i < 0 || i >= len(s) {
			continue
		}
		// Walk back to the rune start (utf8.RuneStart).
		start := i
		for start > 0 && !utf8.RuneStart(s[start]) {
			start--
		}
		// Mark every byte of that rune.
		_, size := utf8.DecodeRuneInString(s[start:])
		for k := 0; k < size && start+k < len(s); k++ {
			highlight[start+k] = true
		}
	}
	var b strings.Builder
	inHighlight := false
	var seg strings.Builder
	for i := 0; i < len(s); {
		_, size := utf8.DecodeRuneInString(s[i:])
		isMatch := false
		for k := 0; k < size; k++ {
			if highlight[i+k] {
				isMatch = true
				break
			}
		}
		if isMatch != inHighlight {
			if seg.Len() > 0 {
				if inHighlight {
					b.WriteString(style.Render(seg.String()))
				} else {
					b.WriteString(base(seg.String()))
				}
				seg.Reset()
			}
			inHighlight = isMatch
		}
		seg.WriteString(s[i : i+size])
		i += size
	}
	if seg.Len() > 0 {
		if inHighlight {
			b.WriteString(style.Render(seg.String()))
		} else {
			b.WriteString(base(seg.String()))
		}
	}
	return b.String()
}

// splitCompositeMatches divides match indices of "item  branch" into the two
// segments, each relative to its own start.
func splitCompositeMatches(itemLen int, indices []int) (item, branch []int) {
	branchStart := itemLen + 2 // two-space separator
	for _, i := range indices {
		switch {
		case i < itemLen:
			item = append(item, i)
		case i >= branchStart:
			branch = append(branch, i-branchStart)
		}
	}
	return item, branch
}
