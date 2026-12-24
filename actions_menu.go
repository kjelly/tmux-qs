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
	actionsConfirmHint    = "  Confirm destructive action · [Confirm] [Cancel] · Enter confirm · Esc cancel"
	actionsConfirmBtnLine = "  [Confirm]  [Cancel]"
	actionsDestructiveHdr = "  ── Destructive ──"
)

func actionsButtonSpan() (start, end int) {
	start = 2 + len(readOnlyButton) + 1
	return start, start + len(actionsButton)
}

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
)

type actionMenuItem struct {
	id          actionMenuItemID
	label       string
	shortcut    string
	destructive bool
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
}

type actionsVisualRow struct {
	isHeader bool
	text     string
	itemIdx  int
}

func (m model) actionsVisualRows() []actionsVisualRow {
	rows := make([]actionsVisualRow, 0, len(m.actionsMenu.items)+1)
	sawDestructive := false
	for i, item := range m.actionsMenu.items {
		if item.destructive && !sawDestructive {
			rows = append(rows, actionsVisualRow{isHeader: true, text: actionsDestructiveHdr, itemIdx: -1})
			sawDestructive = true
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
	m.actionsMenu.cursor = max(0, min(m.actionsMenu.cursor+delta, len(m.actionsMenu.items)-1))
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
	k := normalizeKey(raw)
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
		}
	}
	return strings.Join(parts, "-")
}

func (m model) shortcutForAction(action string) string {
	if keys := m.resolvedCfg.Keybindings[action]; len(keys) > 0 {
		var out []string
		for _, k := range keys {
			if formatted := formatShortcutKey(k); formatted != "" {
				out = append(out, formatted)
			}
		}
		if len(out) > 0 {
			return strings.Join(out, "/")
		}
	}
	def, ok := defaultActionKeys[action]
	if !ok {
		return ""
	}
	if m.keymap != nil && m.keymap[def] != "" {
		return ""
	}
	return formatShortcutKey(def)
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
	sel, ok := m.selected()
	if !ok {
		m.errText = "no target selected"
		return m, nil
	}
	var items []actionMenuItem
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

		items = []actionMenuItem{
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
			{id: actionItemKill, label: killLabel, shortcut: m.shortcutForAction("kill"), destructive: true, disabled: killDisabled, reason: killReason},
		}
	}

	if m.src == srcWaiting {
		// Directly after Connect and Snippets: view, respond, then triage.
		items = slices.Insert(items, 2,
			actionMenuItem{id: actionItemReviewed, label: "Mark agent reviewed"},
			actionMenuItem{id: actionItemSnooze, label: "Snooze agent 10m"},
		)
	}

	m.pushReturnFrame()
	m.mode = modeActions
	m.errText = ""
	m.actionsMenu = actionsMenuState{
		targetEntry: sel,
		targetLabel: actionsTargetLabel(sel),
		sourceLabel: sourceDisplayName(m.src),
		items:       items,
	}
	return m, nil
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
		b.WriteString(m.styles.warn.Render(clamp.Render("  ⚠ "+m.actionsMenu.confirmLabel)) + "\n")
		b.WriteString(m.styles.dim.Render(clamp.Render("  Undo recreates layout and directories only; process state is lost.")) + "\n")
		b.WriteString(m.styles.selected.Render(clamp.Render(actionsConfirmBtnLine)) + "\n")
		bodyLines := 4
		for i := bodyLines; i < m.actionsViewportHeight(); i++ {
			b.WriteString("\n")
		}
		if m.errText != "" {
			b.WriteString(m.styles.err.Render(clamp.Render("✗ " + m.errText)))
		} else {
			b.WriteString(m.styles.dim.Render(clamp.Render("  Enter / click [Confirm] to kill · Esc / click [Cancel] to keep")))
		}
		return b.String()
	}

	b.WriteString(m.styles.dim.Render(clamp.Render("  ↑↓ / wheel move · Enter / click run · Esc back")) + "\n")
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
		b.WriteString(m.styles.err.Render(clamp.Render("✗ " + m.errText)))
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
			m.actionsMenu.confirmKill = false
			m.errText = ""
			return m, nil
		case "enter":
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
		var line string
		switch msg.Y {
		case 1:
			line = actionsConfirmHint
		case 5:
			line = actionsConfirmBtnLine
		default:
			return m, nil
		}
		if actionsButtonHit(line, actionsConfirmButton, msg.X) {
			return m.confirmActionsKill()
		}
		if actionsButtonHit(line, actionsCancelButton, msg.X) {
			m.actionsMenu.confirmKill = false
			m.errText = ""
			return m, nil
		}
		return m, nil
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
		m.actionsMenu.cursor = itemIdx
		m.clampActionsScroll()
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
	if item.id == actionItemKill {
		m.actionsMenu.confirmKill = true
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
	names := m.actionsKillTargets()
	m.leaveActionsMenu()
	return m.executeKillSessions(names, len(m.marked) > 0)
}
