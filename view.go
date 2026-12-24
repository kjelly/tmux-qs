package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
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

func (m model) View() string {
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
	if m.mode == modeBranch {
		prompt = "🌿  "
	} else if m.mode == modeAgentSelect || m.mode == modeSnippetSelect {
		prompt = "🤖  "
	}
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

	for row := m.offset; row < end; row++ {
		idx := m.filtered[row]
		line := m.renderEntry(idx, row == m.cursor)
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
		} else {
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
	b.WriteString(m.styles.selected.Render("  📝 Session note · "+m.noteSession) + "\n")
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

// viewHelp renders the scrollable help overlay (modeHelp). Help owns the
// full terminal height, wraps long lines to m.width, and displays a compact
// position indicator so short viewports can read both the start and end.
func (m model) viewHelp() string {
	lines := m.helpLines()
	total := len(lines)
	bodyH := m.helpViewportHeight()
	start := min(max(0, m.helpOffset), max(0, total-bodyH))
	end := min(total, start+bodyH)

	clamp := lipgloss.NewStyle().MaxWidth(max(1, m.width))
	body := make([]string, 0, bodyH)
	for _, line := range lines[start:end] {
		if line == "" {
			body = append(body, "")
		} else {
			body = append(body, m.styles.dim.Render(clamp.Render(line)))
		}
	}

	if m.height <= 1 {
		if len(body) == 0 {
			return ""
		}
		return body[0]
	}

	var pos string
	if total == 0 {
		pos = "  0 / 0"
	} else {
		pos = fmt.Sprintf("  %d–%d / %d", start+1, end, total)
		switch {
		case start == 0 && end == total:
			pos += " · All"
		case start == 0:
			pos += " · Top"
		case end == total:
			pos += " · End"
		}
	}
	footer := m.styles.dim.Render(clamp.Render(pos))

	if m.height == 2 {
		first := ""
		if len(body) > 0 {
			first = body[0]
		}
		return strings.Join([]string{first, footer}, "\n")
	}

	headerLine := m.styles.dim.Render(clamp.Render("  Help · ↑↓ / PgUp / PgDn / wheel scroll · ? / Esc close"))
	for len(body) < bodyH {
		body = append(body, "")
	}
	out := make([]string, 0, bodyH+2)
	out = append(out, headerLine)
	out = append(out, body...)
	out = append(out, footer)
	return strings.Join(out, "\n")
}

func (m model) renderEntry(idx int, isCursor bool) string {
	var b strings.Builder
	if isCursor {
		b.WriteString(m.styles.cursor.Render("> "))
	} else {
		b.WriteString("  ")
	}

	if m.mode == modeAgentSelect || m.mode == modeSnippetSelect {
		text := m.items[idx]
		if isCursor {
			text = m.styles.selected.Render(text)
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
			text = m.styles.selected.Render(text)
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
			b.WriteString(m.styles.success.Render("✓ "))
		}
		text := highlightMatches(entry, m.matchIdx[idx], m.styles.highlight)
		if isCursor {
			text = m.styles.selected.Render(text)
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
			b.WriteString(m.styles.success.Render("✓ "))
		}
		text := highlightMatches(entry, m.matchIdx[idx], m.styles.highlight)
		if isCursor {
			text = m.styles.selected.Render(text)
		}
		b.WriteString(m.styles.dim.Render(badge) + "  " + text)
		return b.String()
	}
	rawItem := entry
	if m.src == srcPanes || m.src == srcWindows || m.src == srcTmux || m.src == srcWaiting {
		rawItem = strings.SplitN(rawItem, "\t", 2)[0]
	}
	trimmed := strings.TrimSpace(rawItem)
	// Apply fuzzy-match highlighting to the raw item text BEFORE
	// prepending the mark/pin prefixes (so the prefixes don't get
	// falsely highlighted) and BEFORE the isCursor style (so the
	// highlight's bold attribute persists even on the cursor row).
	//
	// In srcAll / srcDefault mode the fuzzy engine was given
	// "item  branch" (model.compositeEntryText), so the match
	// indices span both segments and are split here.
	//
	// The branch belongs to the preview column when there is one. It still
	// appears in the row when it is the reason that the row matched.
	branch := m.annots[rawItem]
	itemIdx, branchIdx := m.matchIdx[idx], []int(nil)
	if (m.src == srcAll || m.src == srcDefault) && branch != "" {
		itemIdx, branchIdx = splitCompositeMatches(len(rawItem), itemIdx)
	}
	text := highlightMatches(rawItem, itemIdx, m.styles.highlight)
	if m.marked != nil && m.marked[idx] {
		text = m.styles.success.Render("✓ ") + text
	}
	if m.currentWorkspaceRow(entry) {
		text = "[current] " + text
	}
	if m.pinned[trimmed] {
		text = "📌 " + text
	}
	var details []string
	if m.hasSessionNote(entry) {
		if m.src == srcWaiting {
			if session, server, ok := noteTargetForEntry(entry, m.windowsServerLabel); ok {
				first, _, _ := strings.Cut(m.sessionNotes[sessionNoteKey(session, server)], "\n")
				details = append(details, m.styles.dim.Render("📝 "+briefText(first, 40)))
			}
		} else {
			details = append(details, m.styles.dim.Render("📝"))
		}
	}
	if isCursor {
		text = m.styles.selected.Render(text)
	}
	b.WriteString(text)
	if branch != "" && (!m.wideLayout() || len(branchIdx) > 0) {
		label := m.styles.branch.Render(highlightMatches(branch, branchIdx, m.styles.highlight))
		if m.dirty[rawItem] {
			label += m.styles.warn.Render("*")
		}
		details = append(details, label)
	}
	// Window/pane counts for existing tmux sessions.
	if si, ok := m.sessionInfo[trimmed]; ok && si.windows > 0 && !m.wideLayout() {
		details = append(details, m.styles.dim.Render(fmt.Sprintf("%dw %dp", si.windows, si.panes)))
	}
	// Disambiguate when this row's directory basename appears in
	// more than one session on the server. Only rendered for
	// collisions — non-colliding sessions keep their clean
	// single-line layout. Honored only when the user hasn't
	// disabled the behavior via [naming] show_path_when_duplicate.
	if showPathWhenDuplicate(m.cfg()) {
		if si, ok := m.sessionInfo[trimmed]; ok && si.path != "" {
			if m.dupBasenames[filepath.Base(si.path)] {
				details = append(details, m.styles.dim.Render(shortDisambiguator(si.path)))
			}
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
	procs := m.waiting.lookup(rawItem)
	if suffix, _ := formatProcs(procs, m.layoutWidth()); suffix != "" {
		details = append(details, m.styles.dim.Render(suffix))
	}
	return layoutRow(b.String(), details, m.rowTail(trimmed, len(procs) > 0), m.listWidth())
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
	if len(indices) == 0 || s == "" {
		return s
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
					b.WriteString(seg.String())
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
			b.WriteString(seg.String())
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
