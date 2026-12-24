package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type actionInputKind int

const (
	actionSend actionInputKind = iota
	actionRename
	actionNewSession
)

type actionSendDoneMsg struct {
	target      paneTarget
	text        string
	submit      bool
	clearSearch bool
	err         error
}

type actionRenameDoneMsg struct {
	oldName     string
	newName     string
	server      tmuxServerSpec
	clearSearch bool
	err         error
}

type actionNewSessionErrMsg struct {
	err error
}

func newActionInput() textinput.Model {
	ti := textinput.New()
	ti.Prompt = "> "
	ti.Cursor.SetMode(inputCursorMode())
	ti.Blur()
	return ti
}

func serverDisplayName(label string, server tmuxServerSpec) string {
	if label != "" {
		return label
	}
	if server.flag == "-S" && server.value != "" {
		return filepath.Base(server.value)
	}
	if server.flag == "-L" && server.value != "" {
		return server.value
	}
	return "default"
}

func (m *model) resizeActionInput() {
	m.actionInput.Width = max(20, m.width-6)
}

func (m *model) rememberSelection() {
	if m.mode == modeList {
		if sel, ok := m.selected(); ok {
			m.lastSelected = sel
		}
	}
}

func (m model) resolveActionSelection() (entry, prefill string, clearSearch, ok bool) {
	if sel, hasSel := m.selected(); hasSel {
		return sel, "", false, true
	}
	if len(m.filtered) == 0 && m.lastSelected != "" && m.input.Value() != "" {
		return m.lastSelected, m.input.Value(), true, true
	}
	return "", "", false, false
}

// resolveSessionPaneOn resolves a pane as a member of one exact session.
// Grouped sessions (e.g. the normal/-eink pair) and linked windows share panes,
// so a pane ID alone does not say which session the user selected.
func resolveSessionPaneOn(session, paneID string, server tmuxServerSpec) (paneTarget, error) {
	dest, err := resolvePaneTargetOn(paneID, server)
	if err != nil {
		return paneTarget{}, err
	}
	rows, err := tmuxRunLinesOn(server, "list-panes", "-s", "-t", "="+session+":", "-F", "#{pane_id}\t#{window_index}")
	if err != nil {
		return paneTarget{}, err
	}
	for _, row := range rows {
		if id, window, _ := strings.Cut(row, "\t"); id == dest.paneID {
			dest.session, dest.window = session, window
			return dest, nil
		}
	}
	return paneTarget{}, fmt.Errorf("pane %s is not in session %s", paneID, session)
}

func (m model) resolveActionTarget(entry string, preferWaiting bool) (paneTarget, string, bool, error) {
	switch m.src {
	case srcFiles, srcCommands, srcSSH:
		return paneTarget{}, "", false, fmt.Errorf("not a running tmux target")
	}
	bare, label, server := m.tmuxContextForEntry(entry)
	if !hasPaneEnvelope(entry) && looksLikePath(bare) {
		return paneTarget{}, "", false, fmt.Errorf("not a running tmux target")
	}
	var dest paneTarget
	var err error
	if hasPaneEnvelope(entry) {
		// display\tsession\tpaneID: keep the row's session, not whichever
		// grouped sibling tmux would report for a bare pane ID.
		dest, err = resolveSessionPaneOn(strings.Split(bare, "\t")[1], paneLookupTarget(bare), server)
	} else {
		dest, err = resolvePaneTargetOn("="+bare+":", server)
	}
	if err != nil {
		return paneTarget{}, "", false, err
	}
	isWaiting := false
	if preferWaiting && !hasPaneEnvelope(entry) {
		wantSession := qualifyWatchSession(label, dest.session)
		for _, wp := range m.waiting.panes {
			if wp.session == wantSession {
				if exact, err := resolveSessionPaneOn(dest.session, wp.paneID, server); err == nil {
					dest = exact
					isWaiting = true
				}
				break
			}
		}
	}
	return dest, serverDisplayName(label, server), isWaiting, nil
}

func (m *model) openActionEditor(kind actionInputKind, target paneTarget, serverLabel string, isWaiting, clearSearch bool, placeholder, prefill string) (tea.Model, tea.Cmd) {
	m.pushReturnFrame()
	m.mode = modeActionInput
	m.actionKind = kind
	m.actionTarget = target
	m.actionServerLabel = serverLabel
	m.actionWaitingPane = isWaiting
	m.actionClearSearch = clearSearch
	m.actionPending = false
	m.actionHistoryPos = len(m.inputHistory)
	m.actionInput.Placeholder = placeholder
	m.actionInput.SetValue(prefill)
	m.actionInput.CursorEnd()
	m.actionInput.Focus()
	m.resizeActionInput()
	m.errText = ""
	return *m, nil
}

func (m *model) openSendAction() (tea.Model, tea.Cmd) {
	entry, prefill, clearSearch, ok := m.resolveActionSelection()
	if !ok {
		m.errText = "no target selected"
		return *m, nil
	}
	dest, srvLabel, isWaiting, err := m.resolveActionTarget(entry, true)
	if err != nil {
		m.errText = "cannot resolve target pane"
		return *m, nil
	}
	return m.openActionEditor(actionSend, dest, srvLabel, isWaiting, clearSearch, "Text to send…", prefill)
}

func (m *model) openRenameAction() (tea.Model, tea.Cmd) {
	entry, prefill, clearSearch, ok := m.resolveActionSelection()
	if !ok {
		m.errText = "no target selected"
		return *m, nil
	}
	dest, srvLabel, _, err := m.resolveActionTarget(entry, false)
	if err != nil {
		m.errText = "not a running tmux session"
		return *m, nil
	}
	placeholder := fmt.Sprintf("New name for %s…", dest.session)
	return m.openActionEditor(actionRename, dest, srvLabel, false, clearSearch, placeholder, strings.TrimSpace(prefill))
}

func (m *model) openNewSessionAction() (tea.Model, tea.Cmd) {
	prefill := ""
	clearSearch := false
	if len(m.filtered) == 0 && strings.TrimSpace(m.input.Value()) != "" {
		prefill = strings.TrimSpace(m.input.Value())
		clearSearch = true
	}
	server := getTmuxServer()
	target := paneTarget{server: server}
	return m.openActionEditor(actionNewSession, target, serverDisplayName("", server), false, clearSearch, "New session name (empty for auto qs-…)", prefill)
}

func (m *model) leaveActionInput(clearSearch bool) tea.Cmd {
	m.actionInput.Blur()
	m.actionInput.SetValue("")
	m.actionPending = false
	m.actionWaitingPane = false
	m.actionClearSearch = false
	m.actionHistoryPos = len(m.inputHistory)
	m.actionTarget = paneTarget{}
	m.actionServerLabel = ""
	previewCmd, ok := m.restoreReturnFrame()
	if !ok {
		m.mode = modeList
	}
	if clearSearch && m.mode == modeList {
		m.input.SetValue("")
		m.refilterFromTop()
		return m.updatePreviewCmd()
	}
	return previewCmd
}

func (m *model) recallActionHistory(delta int) {
	if len(m.inputHistory) == 0 {
		return
	}
	pos := m.actionHistoryPos + delta
	if pos < 0 {
		pos = 0
	}
	if pos >= len(m.inputHistory) {
		m.actionHistoryPos = len(m.inputHistory)
		m.actionInput.SetValue("")
		m.actionInput.CursorEnd()
		return
	}
	m.actionHistoryPos = pos
	m.actionInput.SetValue(m.inputHistory[pos])
	m.actionInput.CursorEnd()
}

func (m model) handleActionInputKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	}
	// The in-flight command's result message closes the editor; leaving early
	// would make it pop a second, unrelated return frame.
	if m.actionPending {
		return m, nil
	}
	switch msg.String() {
	case "esc":
		return m, m.leaveActionInput(false)
	case "ctrl+up":
		m.recallActionHistory(-1)
		return m, nil
	case "ctrl+down":
		m.recallActionHistory(1)
		return m, nil
	case "enter":
		switch m.actionKind {
		case actionSend:
			return m.confirmActionSend(true)
		case actionRename:
			return m.confirmActionRename()
		case actionNewSession:
			return m.confirmActionNewSession()
		}
		return m, nil
	case "alt+enter":
		if m.actionKind == actionSend {
			return m.confirmActionSend(false)
		}
		return m, nil
	default:
		var cmd tea.Cmd
		m.actionInput, cmd = m.actionInput.Update(msg)
		return m, cmd
	}
}

func (m *model) confirmActionSend(submit bool) (tea.Model, tea.Cmd) {
	text := m.actionInput.Value()
	if text == "" {
		m.errText = "type a prompt first"
		return *m, nil
	}
	m.actionPending = true
	m.errText = ""
	return *m, actionSendCmd(m.actionTarget, text, submit, m.actionClearSearch)
}

func actionSendCmd(target paneTarget, text string, submit, clearSearch bool) tea.Cmd {
	return func() tea.Msg {
		current, err := resolveSessionPaneOn(target.session, target.paneID, target.server)
		if err != nil {
			return actionSendDoneMsg{target: target, text: text, submit: submit, clearSearch: clearSearch, err: fmt.Errorf("target pane is no longer available")}
		}
		if target.command != "" && current.command != target.command {
			return actionSendDoneMsg{
				target: target, text: text, submit: submit, clearSearch: clearSearch,
				err: fmt.Errorf("target pane changed (now %s [%s])", current.label(), current.command),
			}
		}
		if err := sendTextToPaneOn(target.server, target.paneID, text, submit); err != nil {
			return actionSendDoneMsg{target: target, text: text, submit: submit, clearSearch: clearSearch, err: fmt.Errorf("send failed: %w", err)}
		}
		return actionSendDoneMsg{target: target, text: text, submit: submit, clearSearch: clearSearch}
	}
}

func (m *model) confirmActionRename() (tea.Model, tea.Cmd) {
	newName := strings.TrimSpace(m.actionInput.Value())
	if newName == "" {
		m.errText = "type a new name first"
		return *m, nil
	}
	if newName == m.actionTarget.session {
		m.errText = "new name is unchanged"
		return *m, nil
	}
	m.actionPending = true
	m.errText = ""
	return *m, actionRenameCmd(m.actionTarget, newName, m.actionClearSearch)
}

func actionRenameCmd(target paneTarget, newName string, clearSearch bool) tea.Cmd {
	return func() tea.Msg {
		if _, err := resolveSessionPaneOn(target.session, target.paneID, target.server); err != nil {
			return actionRenameDoneMsg{oldName: target.session, newName: newName, server: target.server, clearSearch: clearSearch, err: fmt.Errorf("target session is no longer available")}
		}
		if err := tmuxRunOn(target.server, "rename-session", "-t", "="+target.session, newName); err != nil {
			return actionRenameDoneMsg{oldName: target.session, newName: newName, server: target.server, clearSearch: clearSearch, err: err}
		}
		if err := moveSessionNote(target.session, newName, target.server); err != nil {
			return actionRenameDoneMsg{oldName: target.session, newName: newName, server: target.server, clearSearch: clearSearch, err: err}
		}
		return actionRenameDoneMsg{oldName: target.session, newName: newName, server: target.server, clearSearch: clearSearch}
	}
}

func (m *model) confirmActionNewSession() (tea.Model, tea.Cmd) {
	name := strings.TrimSpace(m.actionInput.Value())
	if name != "" {
		m.recordInput(name)
	}
	m.actionPending = true
	m.errText = ""
	base := newSessionCmdOn(name, m.actionTarget.server)
	return *m, func() tea.Msg {
		msg := base()
		if errMsg, ok := msg.(uiErrMsg); ok {
			return actionNewSessionErrMsg{err: errMsg.err}
		}
		return msg
	}
}

func (m model) viewActionInput() string {
	var b strings.Builder
	var title, targetLine, hint string

	switch m.actionKind {
	case actionSend:
		title = "  Send text"
		paneInfo := fmt.Sprintf("Pane: %s (%s)", m.actionTarget.label(), m.actionTarget.paneID)
		if m.actionTarget.command != "" {
			paneInfo += fmt.Sprintf(" [%s]", m.actionTarget.command)
		}
		if m.actionWaitingPane {
			paneInfo += " (waiting)"
		}
		targetLine = fmt.Sprintf("  Server: %s · Session: %s · %s", m.actionServerLabel, m.actionTarget.session, paneInfo)
		hint = "  Enter send + Enter · Alt-Enter send text only · Esc cancel"
	case actionRename:
		title = "  Rename session"
		targetLine = fmt.Sprintf("  Server: %s · Session: %s · Pane: %s (%s)", m.actionServerLabel, m.actionTarget.session, m.actionTarget.label(), m.actionTarget.paneID)
		hint = "  Enter rename · Esc cancel"
	case actionNewSession:
		title = "  New session"
		targetLine = fmt.Sprintf("  Server: %s", m.actionServerLabel)
		hint = "  Enter create (empty for auto qs-…) · Esc cancel"
	}

	b.WriteString(m.styles.selected.Render(title) + "\n")
	b.WriteString(m.styles.dim.Render(targetLine) + "\n")
	b.WriteString(m.styles.dim.Render(hint) + "\n")
	b.WriteString("  " + m.actionInput.View() + "\n")
	if m.actionPending {
		b.WriteString(m.styles.dim.Render("  …"))
	} else if m.errText != "" {
		b.WriteString(m.styles.err.Render("  " + glyph("✗", "[ERROR]") + " " + m.errText))
	}
	return b.String()
}
