package main

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const (
	actionsButton         = "[Actions]"
	actionsConfirmButton  = "[Confirm]"
	actionsCancelButton   = "[Cancel]"
	actionsConfirmHint    = "  Confirm destructive action · ↑↓ choose · Enter / click run · Esc cancel"
	killServerCommand     = "Tmux: Kill Server (Danger)"
	actionsDestructiveHdr = "  ── Destructive ──"
	actionsGeneralHdr     = "  ── General ──"
	actionsNoTargetLabel  = "no target"
)

type actionMenuItemID int

const (
	actionItemConnect actionMenuItemID = iota
	actionItemSnippets
	actionItemReadOnly
	actionItemPin
	actionItemNote
	actionItemAgent
	actionItemAgentWorktree
	actionItemBranch
	actionItemRename
	actionItemEink
	actionItemKill
	actionItemReviewed
	actionItemSnooze
	actionItemWindows
	actionItemCopyPath
	// General items do not act on the selected row.
	actionItemUndo
	actionItemNewSession
	actionItemTagFilter
	actionItemGroupFilter
	actionItemCleanup
	actionItemHelp
)

type actionMenuItem struct {
	id          actionMenuItemID
	label       string
	shortcut    string
	destructive bool
	general     bool // needs no selected row
	disabled    bool
	reason      string
}

type actionsMenuState struct {
	targetEntry  string
	targetLabel  string
	sourceLabel  string
	items        []actionMenuItem
	cursor       int
	offset       int
	confirmKill  bool
	confirmLabel string
	// confirmArmed is true while [Confirm] has the focus. A confirmation
	// opens on [Cancel], so repeating the key that opened it destroys nothing.
	confirmArmed bool
	// confirmNote is the dim line under the question, if any.
	confirmNote string
	// confirmCommand is the Commands entry to run on confirm; "" kills sessions.
	confirmCommand string
}

const killUndoNote = "Undo recreates layout and directories only; process state is lost."

// actionsConfirmButtons lists the confirmation buttons top to bottom.
var actionsConfirmButtons = []string{actionsCancelButton, actionsConfirmButton}

// actionsConfirmButtonRow is the screen row of the first confirmation button.
func (m model) actionsConfirmButtonRow() int {
	if m.actionsMenu.confirmNote != "" {
		return 5
	}
	return 4
}

// openCommandConfirm asks before running a destructive Commands entry.
func (m model) openCommandConfirm(command, question string) (tea.Model, tea.Cmd) {
	m.pushReturnFrame()
	m.mode = modeActions
	m.errText = ""
	m.actionsMenu = actionsMenuState{
		targetLabel:    command,
		sourceLabel:    sourceDisplayName(m.src),
		confirmKill:    true,
		confirmLabel:   question,
		confirmCommand: command,
	}
	return m, nil
}

// cancelActionsConfirm returns to the menu, or to the list when the
// confirmation was opened without one.
func (m model) cancelActionsConfirm() (tea.Model, tea.Cmd) {
	m.errText = ""
	if len(m.actionsMenu.items) == 0 {
		return m, m.leaveActionsMenu()
	}
	m.actionsMenu.confirmKill = false
	m.actionsMenu.confirmArmed = false
	return m, nil
}

type actionsVisualRow struct {
	isHeader bool
	text     string
	itemIdx  int
}

func (m model) actionsVisualRows() []actionsVisualRow {
	rows := make([]actionsVisualRow, 0, len(m.actionsMenu.items)+1)
	sawDestructive, sawGeneral := false, false
	for i, item := range m.actionsMenu.items {
		if item.destructive && !sawDestructive {
			rows = append(rows, actionsVisualRow{isHeader: true, text: actionsDestructiveHdr, itemIdx: -1})
			sawDestructive = true
		}
		if item.general && !sawGeneral {
			rows = append(rows, actionsVisualRow{isHeader: true, text: actionsGeneralHdr, itemIdx: -1})
			sawGeneral = true
		}
		rows = append(rows, actionsVisualRow{itemIdx: i})
	}
	return rows
}

func (m model) actionsViewportHeight() int {
	if m.height <= 0 {
		return max(1, len(m.actionsVisualRows()))
	}
	return max(1, m.height-3)
}

func (m *model) clampActionsScroll() {
	n := len(m.actionsMenu.items)
	if n == 0 {
		m.actionsMenu.cursor = 0
		m.actionsMenu.offset = 0
		return
	}
	m.actionsMenu.cursor = max(0, min(m.actionsMenu.cursor, n-1))
	rows := m.actionsVisualRows()
	h := m.actionsViewportHeight()
	maxOffset := max(0, len(rows)-h)
	m.actionsMenu.offset = min(max(0, m.actionsMenu.offset), maxOffset)
	cursorRow := -1
	for r, vr := range rows {
		if !vr.isHeader && vr.itemIdx == m.actionsMenu.cursor {
			cursorRow = r
			break
		}
	}
	if cursorRow < 0 {
		return
	}
	if cursorRow < m.actionsMenu.offset {
		m.actionsMenu.offset = cursorRow
	}
	if cursorRow >= m.actionsMenu.offset+h {
		m.actionsMenu.offset = cursorRow - h + 1
	}
}

func (m *model) moveActionsCursor(delta int) {
	if len(m.actionsMenu.items) == 0 {
		return
	}
	// Disabled items are not cursor stops: step to the next enabled item.
	step := 1
	if delta < 0 {
		step = -1
	}
	items := m.actionsMenu.items
	for remaining := delta * step; remaining > 0; remaining-- {
		next := m.actionsMenu.cursor + step
		for next >= 0 && next < len(items) && items[next].disabled {
			next += step
		}
		if next < 0 || next >= len(items) {
			// Nothing enabled further on; scroll so the rest stays readable.
			m.clampActionsScroll()
			rows, h := m.actionsVisualRows(), m.actionsViewportHeight()
			cursorRow := slices.IndexFunc(rows, func(vr actionsVisualRow) bool { return !vr.isHeader && vr.itemIdx == m.actionsMenu.cursor })
			if step > 0 {
				m.actionsMenu.offset = min(max(0, len(rows)-h), cursorRow)
			} else {
				m.actionsMenu.offset = max(0, cursorRow-h+1)
			}
			return
		}
		m.actionsMenu.cursor = next
	}
	m.clampActionsScroll()
}

func sourceDisplayName(src sourceKind) string {
	switch src {
	case srcDefault:
		return "Sessions"
	case srcAll:
		return "All"
	case srcTmux:
		return "Tmux"
	case srcConfigs:
		return "Config"
	case srcZoxide:
		return "Zoxide"
	case srcZoxideRoot:
		return "Zoxide root"
	case srcFind:
		return "Subdirs"
	case srcWaiting:
		return "Waiting"
	case srcFiles:
		return "Files"
	case srcPanes:
		return "Panes"
	case srcSSH:
		return "SSH"
	case srcCleanup:
		return "Cleanup"
	case srcCommands:
		return "Commands"
	case srcWindows:
		return "Windows"
	case srcLoopSessions:
		return "Loop Sessions"
	default:
		return "Sessions"
	}
}

func actionsTargetLabel(entry string) string {
	entry = strings.TrimSpace(entry)
	if hasPaneEnvelope(entry) {
		parts := strings.Split(entry, "\t")
		return fmt.Sprintf("%s (%s)", parts[1], parts[2])
	}
	return entry
}

func formatShortcutKey(raw string) string {
	k := raw
	if k != " " { // an already normalized Space
		k = normalizeKey(raw)
	}
	switch k {
	case "":
		return ""
	case " ":
		return "Space"
	case "enter":
		return "Enter"
	case "esc":
		return "Esc"
	case "tab":
		return "Tab"
	case "ctrl+@":
		return "Ctrl-Space" // terminals report Ctrl-Space as ctrl+@
	case "ctrl+_":
		return "Ctrl-/" // terminals report Ctrl-/ as ctrl+_
	}
	parts := strings.Split(k, "+")
	for i, p := range parts {
		switch p {
		case "ctrl":
			parts[i] = "Ctrl"
		case "alt":
			parts[i] = "Alt"
		case "shift":
			parts[i] = "Shift"
		case "enter":
			parts[i] = "Enter"
		case "space":
			parts[i] = "Space"
		case "tab":
			parts[i] = "Tab"
		case "left":
			parts[i] = "←"
		case "right":
			parts[i] = "→"
		case "up":
			parts[i] = "↑"
		case "down":
			parts[i] = "↓"
		case "pgup":
			parts[i] = "PgUp"
		case "pgdown":
			parts[i] = "PgDn"
		case "home":
			parts[i] = "Home"
		case "end":
			parts[i] = "End"
		case "f5":
			parts[i] = "F5"
		}
	}
	return strings.Join(parts, "-")
}

func (m model) isRunningTmuxSelection(entry string) bool {
	key := strings.TrimSpace(sessionKeyForItem(entry))
	fallback := ""
	if m.src == srcWindows {
		fallback = m.windowsServerLabel
	}
	bare, _, _ := tmuxTargetContext(key, fallback)
	switch m.src {
	case srcDefault, srcAll:
		_, prefixed := m.sessionPaths[key]
		_, plain := m.sessionPaths[bare]
		return prefixed || plain
	case srcTmux, srcPanes, srcWaiting, srcWindows:
		return hasPaneEnvelope(entry)
	default:
		return false
	}
}

func installedAgentCommands() []string {
	var installed []string
	for _, cmd := range loadConfig().Waiting.Commands {
		if isCommandInstalled(cmd) {
			installed = append(installed, cmd)
		}
	}
	return installed
}

func (m model) openActionsMenu() (tea.Model, tea.Cmd) {
	if m.mode != modeList || m.loading {
		return m, nil
	}
	// Without a selected row the menu still opens with the General items, so
	// an empty list is not a dead end for a controller.
	sel, hasTarget := m.selected()
	sessionSource := false
	var items []actionMenuItem
	switch {
	case !hasTarget:
		sessionSource = m.src != srcCommands && m.src != srcFiles && m.src != srcSSH
	default:
		items, sessionSource = m.targetActionItems(sel)
	}
	// Target actions, then General, then the destructive section last.
	firstDestructive := slices.IndexFunc(items, func(item actionMenuItem) bool { return item.destructive })
	if firstDestructive < 0 {
		firstDestructive = len(items)
	}
	items = slices.Insert(items, firstDestructive, m.generalActionItems(sessionSource)...)

	if hasTarget && m.src == srcWaiting {
		// Directly after Connect and Snippets: view, respond, then triage.
		items = slices.Insert(items, 2,
			actionMenuItem{id: actionItemReviewed, label: "Mark agent reviewed"},
			actionMenuItem{id: actionItemSnooze, label: "Snooze agent 10m"},
		)
	}

	targetLabel := actionsNoTargetLabel
	if hasTarget {
		targetLabel = actionsTargetLabel(sel)
	}
	m.pushReturnFrame()
	m.mode = modeActions
	m.errText = ""
	m.actionsMenu = actionsMenuState{
		targetEntry: sel,
		targetLabel: targetLabel,
		sourceLabel: sourceDisplayName(m.src),
		items:       items,
	}
	// Start on the first enabled item.
	m.actionsMenu.cursor = max(0, slices.IndexFunc(items, func(item actionMenuItem) bool { return !item.disabled }))
	return m, nil
}

// generalActionItems are the actions that need no selected row. They sit
// between the target actions and the destructive section.
func (m model) generalActionItems(sessionSource bool) []actionMenuItem {
	var items []actionMenuItem
	if sessionSource {
		if n := len(m.killedUndo); n > 0 {
			items = append(items, actionMenuItem{id: actionItemUndo, label: fmt.Sprintf("Undo last kill (%d, layout only)", n), shortcut: m.shortcutForAction("undo")})
		}
		items = append(items,
			actionMenuItem{id: actionItemNewSession, label: "New session", shortcut: m.shortcutForAction("new-session")},
			actionMenuItem{id: actionItemTagFilter, label: "Filter by tag", shortcut: m.shortcutForAction("tag-filter")},
			actionMenuItem{id: actionItemGroupFilter, label: "Filter by group", shortcut: m.shortcutForAction("group-filter")},
			actionMenuItem{id: actionItemCleanup, label: "Cleanup stale sessions", shortcut: m.shortcutForAction("cleanup")},
		)
	}
	items = append(items, actionMenuItem{id: actionItemHelp, label: "Help", shortcut: m.fixedKey("?")})
	for i := range items {
		items[i].general = true
	}
	return items
}

// targetActionItems are the actions for the selected row. sessionSource is
// false for the sources whose rows are not workspaces.
func (m model) targetActionItems(sel string) (items []actionMenuItem, sessionSource bool) {
	switch m.src {
	case srcCommands:
		items = []actionMenuItem{
			{id: actionItemConnect, label: "Run command", shortcut: "Enter"},
		}
	case srcFiles:
		items = []actionMenuItem{
			{id: actionItemConnect, label: "Open file", shortcut: "Enter"},
		}
	case srcSSH:
		items = []actionMenuItem{
			{id: actionItemConnect, label: "Connect", shortcut: "Enter"},
		}
	default:
		runningTmux := m.isRunningTmuxSelection(sel)
		// Ctrl-v lists windows for a session row only, not for a pane row.
		sessionRow := runningTmux && (m.src == srcDefault || m.src == srcAll)
		_, _, canNote := m.selectedNoteTarget()
		pinKey := strings.TrimSpace(sessionKeyForItem(sel))
		pinLabel := "Pin workspace"
		if m.pinned[pinKey] {
			pinLabel = "Unpin workspace"
		}
		dir := entryDir(sel, m.sessionPaths)
		isGit := dir != "" && repoRoot(dir) != ""
		hasAgent := len(installedAgentCommands()) > 0

		agentDisabled, agentReason := !hasAgent, ""
		if agentDisabled {
			agentReason = "no monitored AI agents installed"
		}
		worktreeDisabled, worktreeReason := false, ""
		switch {
		case !hasAgent:
			worktreeDisabled = true
			worktreeReason = "no monitored AI agents installed"
		case !isGit:
			worktreeDisabled = true
			worktreeReason = "requires a Git repository"
		}
		branchDisabled, branchReason := false, ""
		switch {
		case dir == "":
			branchDisabled = true
			branchReason = "no directory for this entry"
		case !isGit:
			branchDisabled = true
			branchReason = "requires a Git repository"
		}
		const needTmux = "requires a running tmux session"

		killLabel := "Kill session"
		killDisabled, killReason := !runningTmux, ""
		if len(m.marked) > 0 {
			killLabel = fmt.Sprintf("Kill %d marked session(s)", len(m.marked))
			killDisabled = false
		} else if killDisabled {
			killReason = needTmux
		}

		items := []actionMenuItem{
			{id: actionItemConnect, label: "Connect", shortcut: "Enter"},
			{id: actionItemSnippets, label: "Snippets for target", shortcut: m.shortcutForAction("snippets"), disabled: !runningTmux, reason: needTmux},
			{id: actionItemReadOnly, label: "Read-only", shortcut: m.shortcutForAction("read-only"), disabled: !runningTmux, reason: needTmux},
			{id: actionItemPin, label: pinLabel, shortcut: m.shortcutForAction("pin")},
			{id: actionItemNote, label: "Edit session note", shortcut: m.shortcutForAction("note"), disabled: !canNote, reason: needTmux},
			{id: actionItemAgent, label: "Open AI agent", shortcut: m.shortcutForAction("agent"), disabled: agentDisabled, reason: agentReason},
			{id: actionItemAgentWorktree, label: "New AI agent worktree", shortcut: m.shortcutForAction("agent"), disabled: worktreeDisabled, reason: worktreeReason},
			{id: actionItemBranch, label: "Git branches", shortcut: m.shortcutForAction("branch"), disabled: branchDisabled, reason: branchReason},
			{id: actionItemRename, label: "Rename session", shortcut: m.shortcutForAction("rename"), disabled: !runningTmux, reason: needTmux},
			{id: actionItemEink, label: "Toggle E-ink", shortcut: m.shortcutForAction("toggle-eink"), disabled: !runningTmux, reason: needTmux},
			{id: actionItemWindows, label: "Windows of session", shortcut: m.shortcutForAction("windows"), disabled: !sessionRow, reason: "requires a running session row"},
			{id: actionItemCopyPath, label: "Copy path", shortcut: m.shortcutForAction("copy"), disabled: dir == "", reason: "no directory for this entry"},
			{id: actionItemKill, label: killLabel, shortcut: m.shortcutForAction("kill"), destructive: true, disabled: killDisabled, reason: killReason},
		}
		return items, true
	}
	return items, false
}

func (m *model) leaveActionsMenu() tea.Cmd {
	m.actionsMenu = actionsMenuState{}
	cmd, ok := m.restoreReturnFrame()
	if !ok {
		m.mode = modeList
	}
	return cmd
}

func (m model) viewActionsMenu() string {
	clamp := lipgloss.NewStyle().MaxWidth(max(1, m.width))
	if m.width <= 0 {
		clamp = lipgloss.NewStyle()
	}

	var b strings.Builder
	title := fmt.Sprintf("  Actions · %s (%s)", m.actionsMenu.targetLabel, m.actionsMenu.sourceLabel)
	b.WriteString(m.styles.selected.Render(clamp.Render(title)) + "\n")

	if m.actionsMenu.confirmKill {
		b.WriteString(m.styles.dim.Render(clamp.Render(actionsConfirmHint)) + "\n")
		b.WriteString("\n")
		b.WriteString(m.styles.warn.Render(clamp.Render("  "+glyph("⚠", "[!]")+" "+m.actionsMenu.confirmLabel)) + "\n")
		if m.actionsMenu.confirmNote != "" {
			b.WriteString(m.styles.dim.Render(clamp.Render("  "+m.actionsMenu.confirmNote)) + "\n")
		}
		for _, label := range actionsConfirmButtons {
			focused := m.actionsMenu.confirmArmed == (label == actionsConfirmButton)
			switch {
			case focused && label == actionsConfirmButton:
				b.WriteString(m.styles.cursor.Render("> ") + m.styles.err.Render(label) + "\n")
			case focused:
				b.WriteString(m.styles.cursor.Render("> ") + m.styles.selected.Render(label) + "\n")
			case label == actionsConfirmButton:
				b.WriteString("  " + m.styles.warn.Render(label) + "\n")
			default:
				b.WriteString("  " + label + "\n")
			}
		}
		// Rows after the hint: blank, question, optional note, buttons.
		bodyLines := m.actionsConfirmButtonRow() - 2 + len(actionsConfirmButtons)
		for i := bodyLines; i < m.actionsViewportHeight(); i++ {
			b.WriteString("\n")
		}
		if m.errText != "" {
			b.WriteString(m.styles.err.Render(clamp.Render(glyph("✗", "[ERROR]") + " " + m.errText)))
		} else {
			b.WriteString(m.styles.dim.Render(clamp.Render("  Starts on [Cancel] · move to [Confirm], then Enter · Esc keeps everything")))
		}
		return b.String()
	}

	b.WriteString(m.styles.dim.Render(clamp.Render("  ↑↓ / wheel move · click select · Enter / click again run · Esc back")) + "\n")
	rows := m.actionsVisualRows()
	h := m.actionsViewportHeight()
	start := min(max(0, m.actionsMenu.offset), max(0, len(rows)-h))
	end := min(len(rows), start+h)
	rendered := 0
	for _, vr := range rows[start:end] {
		if vr.isHeader {
			b.WriteString(m.styles.warn.Render(clamp.Render(vr.text)) + "\n")
			rendered++
			continue
		}
		item := m.actionsMenu.items[vr.itemIdx]
		isCursor := vr.itemIdx == m.actionsMenu.cursor
		prefix := "  "
		if isCursor {
			prefix = m.styles.cursor.Render("> ")
		}
		label := item.label
		if item.shortcut != "" {
			label += " [" + item.shortcut + "]"
		}
		var line string
		switch {
		case item.disabled:
			text := label
			if item.reason != "" {
				text += " · " + item.reason
			}
			line = prefix + m.styles.dim.Render(clamp.Render(text))
		case item.destructive && isCursor:
			line = prefix + m.styles.err.Render(clamp.Render(label))
		case item.destructive:
			line = prefix + m.styles.warn.Render(clamp.Render(label))
		case isCursor:
			line = prefix + m.styles.selected.Render(clamp.Render(label))
		default:
			line = prefix + clamp.Render(label)
		}
		b.WriteString(line + "\n")
		rendered++
	}
	for rendered < h {
		b.WriteString("\n")
		rendered++
	}
	if m.errText != "" {
		b.WriteString(m.styles.err.Render(clamp.Render(glyph("✗", "[ERROR]") + " " + m.errText)))
	} else {
		pos := fmt.Sprintf("  %d/%d", min(m.actionsMenu.cursor+1, len(m.actionsMenu.items)), len(m.actionsMenu.items))
		b.WriteString(m.styles.dim.Render(clamp.Render(pos)))
	}
	return b.String()
}

func (m model) handleActionsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.remapKey(msg.String()) {
	case "ctrl+c":
		return m, tea.Quit
	}
	if m.actionsMenu.confirmKill {
		switch m.remapKey(msg.String()) {
		case "esc":
			return m.cancelActionsConfirm()
		case "up", "down", "left", "right", "tab", "shift+tab", "ctrl+p", "ctrl+n", "ctrl+k", "ctrl+j", "alt+p", "alt+n":
			// Two buttons: every move key switches between them.
			m.actionsMenu.confirmArmed = !m.actionsMenu.confirmArmed
			return m, nil
		case "enter":
			if !m.actionsMenu.confirmArmed {
				return m.cancelActionsConfirm()
			}
			return m.confirmActionsKill()
		default:
			return m, nil
		}
	}
	switch m.remapKey(msg.String()) {
	case "esc":
		return m, m.leaveActionsMenu()
	case "up", "ctrl+p", "ctrl+k", "alt+p", "shift+tab":
		m.moveActionsCursor(-1)
		return m, nil
	case "down", "ctrl+n", "ctrl+j", "alt+n", "tab":
		m.moveActionsCursor(1)
		return m, nil
	case "enter":
		if m.actionsMenu.cursor >= 0 && m.actionsMenu.cursor < len(m.actionsMenu.items) {
			return m.triggerActionsMenuItem(m.actionsMenu.cursor)
		}
		return m, nil
	case "?":
		m.openHelp()
		return m, nil
	default:
		return m, nil
	}
}

func actionsButtonHit(line, label string, x int) bool {
	idx := strings.Index(line, label)
	if idx < 0 {
		return false
	}
	// Mouse X counts terminal columns, not bytes ("·" is 2 bytes, 1 column).
	col := lipgloss.Width(line[:idx])
	return x >= col && x < col+len(label)
}

func (m model) handleActionsMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.actionsMenu.confirmKill {
		if msg.Button != tea.MouseButtonLeft || msg.Action != tea.MouseActionPress {
			return m, nil
		}
		idx := msg.Y - m.actionsConfirmButtonRow()
		if idx < 0 || idx >= len(actionsConfirmButtons) {
			return m, nil
		}
		label := actionsConfirmButtons[idx]
		if !actionsButtonHit("  "+label, label, msg.X) {
			return m, nil
		}
		if label == actionsConfirmButton {
			return m.confirmActionsKill()
		}
		return m.cancelActionsConfirm()
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		m.moveActionsCursor(-1)
	case tea.MouseButtonWheelDown:
		m.moveActionsCursor(1)
	case tea.MouseButtonLeft:
		if msg.Action != tea.MouseActionPress {
			return m, nil
		}
		row := msg.Y - 2
		if row < 0 || row >= m.actionsViewportHeight() {
			return m, nil
		}
		rows := m.actionsVisualRows()
		idx := m.actionsMenu.offset + row
		if idx < 0 || idx >= len(rows) || rows[idx].isHeader {
			return m, nil
		}
		itemIdx := rows[idx].itemIdx
		if m.actionsMenu.items[itemIdx].disabled {
			// Not a cursor stop; the click only says why.
			m.errText = m.actionsMenu.items[itemIdx].reason
			return m, nil
		}
		// The first click selects; a click on the selected item runs it.
		if itemIdx != m.actionsMenu.cursor {
			m.actionsMenu.cursor = itemIdx
			m.errText = ""
			m.clampActionsScroll()
			return m, nil
		}
		return m.triggerActionsMenuItem(itemIdx)
	}
	return m, nil
}

func (m model) triggerActionsMenuItem(idx int) (tea.Model, tea.Cmd) {
	if idx < 0 || idx >= len(m.actionsMenu.items) {
		return m, nil
	}
	item := m.actionsMenu.items[idx]
	if item.disabled {
		m.errText = item.reason
		return m, nil
	}
	if item.id == actionItemHelp {
		// Like "?": Help opens over the menu and closes back to it.
		m.openHelp()
		return m, nil
	}
	if item.id == actionItemKill {
		m.actionsMenu.confirmKill = true
		m.actionsMenu.confirmArmed = false
		m.actionsMenu.confirmNote = killUndoNote
		if len(m.marked) > 0 {
			m.actionsMenu.confirmLabel = fmt.Sprintf("Kill %d marked session(s)?", len(m.marked))
		} else {
			m.actionsMenu.confirmLabel = fmt.Sprintf("Kill session %s?", m.actionsMenu.targetLabel)
		}
		m.errText = ""
		return m, nil
	}
	m.leaveActionsMenu()
	switch item.id {
	case actionItemConnect:
		return m.choose()
	case actionItemSnippets:
		return m.openSelectedSnippets()
	case actionItemReviewed:
		return m.waitingActionCmd(SnippetConfig{Name: item.label, Acknowledge: true, NoHistory: true})
	case actionItemSnooze:
		return m.waitingActionCmd(SnippetConfig{Name: item.label, Snooze: true, NoHistory: true})
	case actionItemReadOnly:
		return m.chooseReadOnly()
	case actionItemPin:
		return m.toggleSelectedPin()
	case actionItemNote:
		return m.openSelectedNoteAction()
	case actionItemAgent:
		return m.openAgentSelect(false)
	case actionItemAgentWorktree:
		return m.openAgentSelect(true)
	case actionItemBranch:
		return m.openBranchPicker()
	case actionItemRename:
		return m.openRenameAction()
	case actionItemEink:
		return m.toggleSelectedEink()
	case actionItemWindows:
		return m.openSelectedWindows()
	case actionItemCopyPath:
		return m.copySelectedPath()
	case actionItemUndo:
		return m.undoLastKill()
	case actionItemNewSession:
		return m.openNewSessionAction()
	case actionItemTagFilter:
		return m.openTagFilter()
	case actionItemGroupFilter:
		return m.openGroupFilter()
	case actionItemCleanup:
		return m.enterSubSource(srcCleanup)
	default:
		return m, nil
	}
}

// actionsKillTargets returns the server-qualified session names the menu's
// Kill item acts on: the marked rows, or else the menu target.
func (m model) actionsKillTargets() []string {
	entries := []string{m.actionsMenu.targetEntry}
	if len(m.marked) > 0 {
		entries = entries[:0]
		for idx := range m.marked {
			entries = append(entries, m.items[idx])
		}
	}
	var names []string
	for _, entry := range entries {
		name := strings.TrimSpace(sessionKeyForItem(entry))
		// Window rows carry a bare session name; their server is model state.
		if m.src == srcWindows && m.windowsServerLabel != "" {
			name = "[" + m.windowsServerLabel + "] " + name
		}
		names = append(names, name)
	}
	// Several marked panes can belong to one session.
	slices.Sort(names)
	return slices.Compact(names)
}

func (m model) confirmActionsKill() (tea.Model, tea.Cmd) {
	if command := m.actionsMenu.confirmCommand; command != "" {
		m.leaveActionsMenu()
		m.resultCommand = command
		return m, tea.Quit
	}
	names := m.actionsKillTargets()
	m.leaveActionsMenu()
	return m.executeKillSessions(names, len(m.marked) > 0)
}
