package main

import (
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Handlers for the messages model.Update receives. Update only dispatches on
// the message type; each handler takes the model by value, like Update, and
// returns the next model and command.

func (m model) handleWindowSizeMsg(msg tea.WindowSizeMsg) (tea.Model, tea.Cmd) {
	m.width, m.height = msg.Width, msg.Height
	m.resizeNoteEditor()
	m.resizeActionInput()
	m.recalcInputPad()
	m.clampScroll()
	if m.mode == modeActions {
		m.clampActionsScroll()
	}
	if m.width < previewColumnMinWidth {
		m.previewRequest++
		m.previewEntry = ""
		m.previewContent = ""
		m.previewPaneEnd = 0
	} else if m.previewFollowTail {
		m.followPreviewTail()
	} else {
		content := m.previewWithSessionNote(m.previewEntry, m.previewContent)
		m.previewOffset = min(m.previewOffset, previewMaxOffset(content, m.previewHeight()))
	}
	var previewCmd tea.Cmd
	if m.mode == modeList && m.wideLayout() && m.previewEntry == "" {
		// The preview column just appeared; fill it without a cursor move.
		previewCmd = m.updatePreviewCmd()
	}
	if m.themeWatch {
		// 主題依 client 寬度切換，resize 後立即重查。
		return m, tea.Batch(previewCmd, checkThemeNow())
	}
	return m, previewCmd
}

func (m model) handleMsgThemeChecked(msg msgThemeChecked) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	if msg.fromTick && m.themeWatch {
		cmds = append(cmds, watchTheme())
	}
	if applyTheme(msg) {
		cmds = append(cmds, m.applyDisplayMode(), tea.ClearScreen)
	}
	return m, tea.Batch(cmds...)
}

func (m model) handleItemsMsg(msg itemsMsg) (tea.Model, tea.Cmd) {
	if msg.backgroundTopology != "" && msg.generation == m.watchSourceGeneration {
		m.watchSourceLoading = false
	}
	if msg.generation != m.loadGeneration {
		return m, nil
	}
	if msg.backgroundTopology != "" {
		m.watchSourceLoading = false
		if m.mode != modeList || m.src != msg.src {
			return m, nil
		}
	}
	previousSelection, hasPreviousSelection := m.selectedIdentity()
	var held map[string]int
	if msg.backgroundTopology != "" {
		held = m.heldOrder()
	} else {
		// A freshly built list may settle (enrichment, git annotations)
		// until the user starts interacting with it.
		m.orderHeld = false
	}
	// This load replaces any overlay opened over msg.src, so the frames
	// those overlays pushed are obsolete. Parent sources stay.
	for n := len(m.returnStack); n > 0 && m.returnStack[n-1].src == msg.src; n-- {
		m.dropTopReturnFrame()
	}
	m.mode = modeList
	m.src = msg.src
	m.loadFailed = false
	m.loops = msg.loops
	m.cleanups = msg.cleanups
	// Reset per-source caches so stale data from a previous
	// source can't bleed into the new list's sort. m.annots
	// is the "is git" signal for the directory group — if
	// we don't clear it here, a session name that happened
	// to coincide with a path from the previous source
	// would inherit the previous source's git annotation.
	// annotateCmd is fired in the same batch below, so the
	// annotations will be repopulated within a few hundred
	// milliseconds.
	if msg.backgroundTopology == "" {
		m.annots = map[string]string{}
		m.dirty = map[string]bool{}
		if m.fuzzy != nil {
			clear(m.fuzzy.chars)
		}
	}
	items := msg.items
	m.sourceBaseItems = append([]string{}, items...)
	if msg.backgroundTopology != "" && (msg.src == srcDefault || msg.src == srcAll) && !allServersMode {
		// The fast loader returns sessions/configs before zoxide. Keep
		// existing directory rows selectable until enrichment arrives.
		for _, item := range m.items {
			if strings.HasPrefix(item, "/") || strings.HasPrefix(item, "~/") {
				items = append(items, item)
			}
		}
		items = dedupeSourceItems(items, einkBaseSession(m.currentSession))
		msg.zoxideScores = m.zoxideScores
	}
	// The initial source command collected these in its background
	// goroutine. Reusing them avoids a second zoxide process and keeps
	// the Bubble Tea update loop free of external I/O.
	m.zoxideScores = msg.zoxideScores
	if msg.src == srcDefault || msg.src == srcAll {
		items = m.recentCache.orderedByFrecency(items)
	}
	m.items = items
	m.loading = false
	if msg.backgroundTopology == "" {
		m.errText = ""
	}
	// Refresh per-render caches (paths + meta) so Ctrl-y,
	// Ctrl-b, Alt-j/Alt-k, and the age hints in renderEntry all
	// see the latest tmux server state without forking tmux
	// per keystroke / per frame. The snapshot was taken in
	// loadCmd's goroutine so this handler never blocks on a
	// tmux fork.
	info := msg.info
	m.sessionPaths = make(map[string]string, len(info))
	m.sessionMeta = make(map[string]sessionMeta, len(info))
	m.sessionInfo = make(map[string]sessionInfo, len(info))
	// Connection hints also cover multiple sessions sharing one root.
	sessionsByBase := make(map[string]int)
	for name, si := range info {
		if si.path != "" {
			sessionsByBase[filepath.Base(filepath.Clean(si.path))]++
		}
		m.sessionPaths[name] = si.path
		m.sessionMeta[name] = si.meta
		m.sessionInfo[name] = si
	}
	m.dupBasenames = findDuplicateBasenames(info)
	if msg.src == srcPanes {
		m.dupBasenames = paneDuplicateBasenames(m.items)
	}
	// For tmux sessions whose cwd basename collides with another
	// session's, record an internal hint path so choose() and
	// connect() can pick the exact one the user pointed at.
	// Non-colliding rows get no hint, so every existing caller of
	// m.items[idx] / m.sessionPaths keeps working unchanged.
	m.entryHintPath = make(map[int]string)
	for i, name := range m.items {
		si, ok := m.sessionInfo[name]
		if !ok || si.path == "" {
			continue
		}
		if sessionsByBase[filepath.Base(filepath.Clean(si.path))] < 2 {
			continue
		}
		m.entryHintPath[i] = si.path
	}
	m.refilter()
	m.applyHeldOrder(held)
	if msg.backgroundTopology == "" {
		m.watchSourceTopology = msg.sourceTopology
	}
	if msg.backgroundTopology != "" {
		m.watchSourceTopology = msg.backgroundTopology
		// Bound repeated metadata refreshes (for example an animated
		// pane title) while polling still delivers the latest state.
		m.watchSourceRetryAfter = time.Now().Add(max(m.watchOpt.Poll, einkOr(einkHold, 0)))
		if hasPreviousSelection {
			m.restoreSelection(previousSelection)
		}
	}
	listItems := m.items
	cmds := []tea.Cmd{repositoryCmd(listItems, m.sessionPaths, msg.generation), m.updateTagsCmd(true), m.updatePreviewCmd()}
	if m.openSnippets {
		m.openSnippets = false
		if cmd, err := m.startCurrentSnippetPicker(); err != nil {
			m.errText = err.Error()
		} else if cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	if (msg.src == srcDefault || msg.src == srcAll) && !allServersMode {
		cmds = append(cmds, zoxideEnrichmentCmd(msg.info, msg.generation))
	}
	return m, tea.Batch(cmds...)
}

func (m model) handleLoopCleanupMsg(msg loopCleanupMsg) (tea.Model, tea.Cmd) {
	m.loopCleanup.running = false
	if len(msg.undo) > 0 {
		m.killedUndo = msg.undo
	}
	for _, entry := range msg.removed {
		delete(m.previewCache, entry)
	}
	m.loopCleanup.result = msg.summary()
	m.loopCleanup.failed = len(msg.errors) > 0
	return m.reload(srcLoopSessions)
}

func (m model) handleCleanupResultMsg(msg cleanupResultMsg) (tea.Model, tea.Cmd) {
	m.cleanup.running = false
	if len(msg.undo) > 0 {
		m.killedUndo = msg.undo
	}
	for _, entry := range msg.removed {
		delete(m.previewCache, entry)
	}
	m.cleanup.result = msg.summary()
	m.cleanup.failed = len(msg.errors) > 0
	return m.reload(srcCleanup)
}

func (m model) handleWatchSourceRefreshErrMsg(msg watchSourceRefreshErrMsg) (tea.Model, tea.Cmd) {
	if msg.generation == m.watchSourceGeneration {
		m.watchSourceLoading = false
	}
	if msg.generation == m.loadGeneration {
		m.watchSourceLoading = false
		m.watchSourceRetryAfter = time.Now().Add(m.watchOpt.Poll)
		m.errText = msg.err.Error()
	}
	return m, nil
}

func (m model) handleSourceEnrichmentMsg(msg sourceEnrichmentMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		return m, nil
	}
	if msg.generation != m.loadGeneration || (m.src != srcDefault && m.src != srcAll) {
		return m, nil
	}
	base := m.sourceBaseItems
	if base == nil {
		base = m.items
		if m.mode != modeList {
			base = m.savedItems
		}
	}
	items := dedupeSourceItems(append(slices.Clone(base), msg.items...), einkBaseSession(m.currentSession))
	if m.mode != modeList {
		m.savedItems = m.recentCache.orderedByFrecency(items)
		m.zoxideScores = msg.zoxideScores
		m.syncEnrichedReturnFrames(msg.generation, m.savedItems)
		return m, m.updateTagsCmd(true)
	}
	prev, hasPrev := m.selectedIdentity()
	held := m.heldOrder()
	m.items = items
	m.zoxideScores = msg.zoxideScores
	m.items = m.recentCache.orderedByFrecency(m.items)
	m.refilter()
	m.applyHeldOrder(held)
	if hasPrev {
		m.restoreSelection(prev)
	}
	return m, tea.Batch(repositoryCmd(m.items, m.sessionPaths, msg.generation), m.updateTagsCmd(true), m.updatePreviewCmd())
}

func (m model) handleAnnotMsg(msg annotMsg) (tea.Model, tea.Cmd) {
	if msg.generation != m.loadGeneration {
		return m, nil
	}
	prev, hasPrev := m.selectedIdentity()
	prevEntry, _ := m.selected()
	for _, entry := range msg.entries {
		delete(m.annots, entry)
	}
	for k, v := range msg.values {
		m.annots[k] = v
	}
	// m.annots is the source of truth for the "is git"
	// sub-group in the directory sort. Until the first
	// annotMsg arrives (and on every source switch —
	// itemsMsg clears m.annots), the directory group sorts
	// by zoxide score alone. Re-running refilter here
	// applies the git-first ordering now that the data is
	// in place. refilter is cheap (purely in-memory sort
	// over m.filtered), so the re-paint is invisible.
	if m.mode == modeList {
		held := m.heldOrder()
		m.refilter()
		m.applyHeldOrder(held)
		if hasPrev {
			m.restoreSelection(prev)
		}
		curEntry, _ := m.selected()
		if curEntry != prevEntry || (m.width >= previewColumnMinWidth && m.previewEntry != curEntry) {
			return m, m.updatePreviewCmd()
		}
	}
	return m, nil
}

func (m model) handleDirtyMsg(msg dirtyMsg) (tea.Model, tea.Cmd) {
	if msg.generation != m.loadGeneration {
		return m, nil
	}
	for _, entry := range msg.entries {
		delete(m.dirty, entry)
	}
	for k := range msg.values {
		m.dirty[k] = true
	}
	return m, nil
}

func (m model) handleWatchMsg(msg watchMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.watchErrs = msg.consecutiveErrs
		m.watchLastErr = msg.err.Error()
		return m, watchCmd(m.selfPane, m.watchOpt, m.paneCaptures, nextWatchDelay(m.watchOpt, m.watchErrs), m.watchErrs, m.pinned, m.watchEvents)
	}
	// Detect transitions: a pane that newly entered the waiting
	// set, or whose state got more urgent, since the last tick
	// should trigger a notification.
	newPanes := newlyWaitingPanes(m.waiting, msg.info, m.waitingPrimed)
	m.waitingPrimed = true
	prevSelection, hasPrevSelection := m.selectedIdentity()
	selected, _ := m.selected()
	previousPreviewSignal := waitingPreviewSignal(m.waiting, selected, m.sessionPaths) + m.outputPreviewSignal(m.waiting, selected)
	waitingSignalChanged := waitingPreviewSignal(m.waiting, selected, m.sessionPaths) != waitingPreviewSignal(msg.info, selected, m.sessionPaths)
	for entry := range m.previewCache {
		if einkDisplay() && entry == selected && !waitingSignalChanged {
			// New output alone waits for the periodic refresh.
			continue
		}
		if waitingPreviewSignal(m.waiting, entry, m.sessionPaths)+m.outputPreviewSignal(m.waiting, entry) != waitingPreviewSignal(msg.info, entry, m.sessionPaths)+m.outputPreviewSignal(msg.info, entry) {
			delete(m.previewCache, entry)
		}
	}
	orderingChanged := waitingOrderingChanged(m.waiting, msg.info)
	m.waiting = msg.info
	m.paneCaptures = msg.captures
	m.watchErrs = 0
	m.watchLastErr = ""
	reordered := false
	if m.mode == modeList && m.src == srcWaiting {
		rows := waitingPaneRows(m.waiting)
		if !slices.Equal(rows, m.items) {
			held := m.heldOrder()
			m.items = rows
			m.refilter()
			m.applyHeldOrder(held)
			if hasPrevSelection {
				m.restoreSelection(prevSelection)
			}
			reordered = true
		}
	} else if m.mode == modeList && m.floatWaiting && orderingChanged && (m.src == srcDefault || m.src == srcAll) {
		held := m.heldOrder()
		m.refilter()
		m.applyHeldOrder(held)
		if hasPrevSelection {
			m.restoreSelection(prevSelection)
		}
		reordered = true
	}
	next := watchCmd(m.selfPane, m.watchOpt, m.paneCaptures, nextWatchDelay(m.watchOpt, 0), 0, m.pinned, m.watchEvents)
	var refreshSource tea.Cmd
	sourceTopology := m.waiting.sourceTopologies[m.src]
	if m.mode == modeList && !m.loading && !m.watchSourceLoading && !time.Now().Before(m.watchSourceRetryAfter) && sourceTopology != "" && sourceTopology != m.watchSourceTopology && (m.src == srcDefault || m.src == srcAll || m.src == srcPanes) {
		m.loadGeneration++
		m.watchSourceLoading = true
		m.watchSourceGeneration = m.loadGeneration
		refreshSource = watchSourceRefreshCmd(m.src, m.loadGeneration, m.currentSession, m.sessionInfo, sourceTopology)
	}
	currentSelected, _ := m.selected()
	var refreshPreview tea.Cmd
	if currentSelected != selected {
		refreshPreview = m.updatePreviewCmd()
	} else if (waitingSignalChanged || !einkDisplay()) && previousPreviewSignal != waitingPreviewSignal(m.waiting, currentSelected, m.sessionPaths)+m.outputPreviewSignal(m.waiting, currentSelected) {
		delete(m.previewCache, currentSelected)
		refreshPreview = m.updatePreviewCmd()
	} else if reordered && m.width >= previewColumnMinWidth && m.previewEntry != currentSelected {
		refreshPreview = m.updatePreviewCmd()
	}
	if len(newPanes) > 0 {
		return m, tea.Batch(next, refreshSource, refreshPreview, notifyWaitingCmd(newPanes, m.watchOpt.Notify))
	}
	return m, tea.Batch(next, refreshSource, refreshPreview)
}

func (m model) handleBranchesMsg(msg branchesMsg) (tea.Model, tea.Cmd) {
	if msg.generation != m.loadGeneration {
		return m, nil
	}
	if m.mode != modeBranch {
		m.pushReturnFrame()
	}
	m.mode = modeBranch
	m.repo = msg.repo
	m.branches = msg.branches
	m.loading = false
	m.loadFailed = false
	m.errText = ""
	m.input.SetValue("")
	m.refilterFromTop()
	return m, nil
}

func (m model) handleWindowsMsg(msg windowsMsg) (tea.Model, tea.Cmd) {
	if msg.generation != m.loadGeneration {
		return m, nil
	}
	if m.src != srcWindows {
		m.pushReturnFrame()
		m.tagFilter = ""
		m.groupFilter = ""
	}
	m.src = srcWindows
	m.mode = modeList
	m.items = msg.items
	m.windowsServerLabel = msg.serverLabel
	m.input.SetValue("")
	m.errText = ""
	m.loading = false
	m.loadFailed = false
	m.marked = nil
	m.refilterFromTop()
	return m, m.updatePreviewCmd()
}

func (m model) handleActionSendDoneMsg(msg actionSendDoneMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.actionPending = false
		m.errText = msg.err.Error()
		return m, nil
	}
	m.recordInput(msg.text)
	appendScopedPromptHistory(msg.target.path, msg.target.command, msg.text)
	if einkDisplay() {
		delete(m.previewCache, m.previewEntry) // show the reply without the hold
	}
	previewCmd := m.leaveActionInput(msg.clearSearch)
	if msg.submit {
		m.sendConfirm = "sent + Enter to " + msg.target.label()
	} else {
		m.sendConfirm = "sent text to " + msg.target.label()
	}
	return m, tea.Batch(previewCmd, m.clearSendLater())
}

func (m model) handleActionRenameDoneMsg(msg actionRenameDoneMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.actionPending = false
		m.errText = msg.err.Error()
		return m, nil
	}
	if m.sessionNotes != nil {
		oldKey := sessionNoteKey(msg.oldName, msg.server)
		if note := m.sessionNotes[oldKey]; note != "" {
			delete(m.sessionNotes, oldKey)
			m.sessionNotes[sessionNoteKey(msg.newName, msg.server)] = note
		}
	}
	m.recordInput(msg.newName)
	m.leaveActionInput(msg.clearSearch)
	m.sendConfirm = fmt.Sprintf("renamed %s → %s", msg.oldName, msg.newName)
	next, reloadCmd := m.reload(m.src)
	m = next.(model)
	return m, tea.Batch(reloadCmd, m.clearSendLater())
}

func (m model) handleLoadErrMsg(msg loadErrMsg) (tea.Model, tea.Cmd) {
	if msg.generation != m.loadGeneration {
		return m, nil
	}
	m.loading = false
	m.loadFailed = true
	m.errText = msg.err.Error()
	m.items = nil
	m.filtered = nil
	m.cursor = 0
	m.offset = 0
	return m, nil
}

func (m model) handleCopyDoneMsg(msg copyDoneMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.copyConfirm = ""
		m.errText = "copy failed"
		return m, nil
	}
	m.errText = ""
	m.copyConfirm = msg.path
	// Clear the confirmation after a moment so it doesn't linger
	// indefinitely when the user is busy.
	return m, clearLater(copyClearMsg{})
}

func (m model) handleSessionNoteSavedMsg(msg sessionNoteSavedMsg) (tea.Model, tea.Cmd) {
	if msg.sequence != m.noteSaveSequence {
		return m, nil
	}
	if msg.err != nil {
		if msg.previous == "" {
			delete(m.sessionNotes, msg.key)
		} else {
			m.sessionNotes[msg.key] = msg.previous
		}
		m.noteConfirm = ""
		m.errText = "save note failed"
		return m, nil
	}
	return m, clearLater(noteClearMsg{})
}

func (m model) handleSnippetTargetLoadedMsg(msg snippetTargetLoadedMsg) (tea.Model, tea.Cmd) {
	if msg.generation != m.snippetGeneration || m.mode != modeSnippetSelect {
		return m, nil
	}
	m.snippetTargetLoading = false
	if msg.err != nil {
		m.errText = msg.err.Error()
		// The switch attempt invalidated the old target's clipboard
		// read; issue it again since that target is still shown.
		if m.snippetClipboardPending {
			return m, asyncClipboardCmd(m.snippetGeneration, m.snippetTarget, m.cfg().Clipboard)
		}
		return m, nil
	}
	m.snippetTargetKind = msg.kind
	m.snippetTarget = msg.target
	m.snippetState = msg.state
	m.snippetPreview = msg.preview
	m.allSnippetChoices = msg.choices
	m.snippetClipboardPending = msg.clipboardPending
	m.snippetEmptyUnavailable = false
	m.errText = ""
	m.sendConfirm = ""
	m.snippetCategory = "All"
	m.applySnippetCategory()
	if msg.clipboardPending {
		return m, asyncClipboardCmd(m.snippetGeneration, msg.target, m.cfg().Clipboard)
	}
	return m, nil
}

func (m model) handleSnippetSendMsg(msg snippetSendMsg) (tea.Model, tea.Cmd) {
	m.loading = false
	if msg.err != nil {
		m.errText = "send failed: " + msg.err.Error()
		return m, nil
	}
	name := msg.snippet.Name
	target := msg.target.label()
	if strings.TrimSpace(msg.snippet.Text) != "" && !msg.snippet.NoHistory {
		m.recordInput(msg.snippet.Text)
		appendScopedPromptHistory(msg.target.path, msg.target.command, msg.snippet.Text)
	}
	if msg.snippet.Acknowledge {
		m.sendConfirm = "marked " + target + " reviewed"
	} else if msg.snippet.Snooze {
		m.sendConfirm = "snoozed " + target + " for 10m"
	} else {
		m.sendConfirm = "sent " + name + " to " + target
		if einkDisplay() {
			clear(m.previewCache) // show the reply without the hold
		}
	}
	// A send that finishes after the user left its picker is still
	// recorded and reported, but no longer closes the TUI.
	if msg.closeAfter && msg.generation == m.snippetGeneration {
		return m, tea.Quit
	}
	return m, m.clearSendLater()
}

func (m model) handleClipboardResultMsg(msg clipboardResultMsg) (tea.Model, tea.Cmd) {
	if msg.Generation != m.snippetGeneration ||
		m.mode != modeSnippetSelect ||
		msg.Target.paneID != m.snippetTarget.paneID ||
		msg.Target.server.cacheKey() != m.snippetTarget.server.cacheKey() {
		return m, nil
	}
	m.snippetClipboardPending = false
	sanitized := sanitizeClipboardText(msg.Text, m.cfg().Clipboard.ValidatedMaxBytes())
	if msg.Err != nil || sanitized == "" {
		if len(m.allSnippetChoices) == 0 {
			m.snippetEmptyUnavailable = true
			m.refilter()
		}
		return m, nil
	}
	prevCursor := m.cursor
	prevKey := ""
	if len(m.filtered) > 0 && m.cursor >= 0 && m.cursor < len(m.filtered) {
		idx := m.filtered[m.cursor]
		if idx >= 0 && idx < len(m.snippetChoices) {
			prevKey = snippetActionKey(m.snippetChoices[idx])
		}
	}
	paneEvent := readPaneAgentEvent(m.snippetTarget.server, m.snippetTarget.paneID)
	clipSnippet := SnippetConfig{
		Name:      "Paste Clipboard: " + runeSafePreview(sanitized, 30),
		Text:      sanitized,
		Submit:    false,
		NoHistory: true,
	}
	choices, state := buildSnippetChoices(m.snippetTarget, m.snippetPreview, paneEvent, m.src, m.cfg(), m.watchOpt, &clipSnippet)
	m.snippetState = state
	m.allSnippetChoices = choices
	m.snippetEmptyUnavailable = false
	m.applySnippetCategory()

	newCursor := -1
	if prevKey != "" {
		for i, s := range m.snippetChoices {
			if snippetActionKey(s) == prevKey {
				newCursor = i
				break
			}
		}
	}
	if newCursor >= 0 {
		foundFiltered := -1
		for j, itemIdx := range m.filtered {
			if itemIdx == newCursor {
				foundFiltered = j
				break
			}
		}
		if foundFiltered >= 0 {
			m.cursor = foundFiltered
		} else if prevCursor >= len(m.filtered) {
			m.cursor = max(0, len(m.filtered)-1)
		} else {
			m.cursor = prevCursor
		}
	} else if prevCursor >= len(m.filtered) {
		m.cursor = max(0, len(m.filtered)-1)
	} else {
		m.cursor = prevCursor
	}
	m.clampScroll()
	return m, nil
}

func (m model) handlePreviewTickMsg(msg previewTickMsg) (tea.Model, tea.Cmd) {
	// Debounce window elapsed; only load if the cursor still
	// rests on the same entry.
	if msg.generation == m.loadGeneration && msg.request == m.previewRequest && msg.entry == m.previewEntry {
		if c, hit := m.previewCache[msg.entry]; m.previewSettling() && hit && time.Since(c.at) < previewTTL() {
			m.showCachedPreview(c)
			return m, nil
		}
		_, _, server := m.tmuxContextForEntry(msg.entry)
		return m, loadPreviewCmdOn(msg.entry, m.sessionPaths, m.waiting.panes, msg.generation, msg.request, server, m.previewGit)
	}
	return m, nil
}

func (m model) handlePreviewMsg(msg previewMsg) (tea.Model, tea.Cmd) {
	if msg.generation != m.loadGeneration || msg.request != m.previewRequest {
		return m, nil
	}
	if m.previewCache == nil {
		m.previewCache = map[string]previewCacheEntry{}
	}
	if _, exists := m.previewCache[msg.entry]; !exists && len(m.previewCache) >= previewCacheLimit {
		oldest := ""
		at := time.Now()
		for entry, cache := range m.previewCache {
			if cache.at.Before(at) {
				oldest, at = entry, cache.at
			}
		}
		delete(m.previewCache, oldest)
	}
	m.previewCache[msg.entry] = previewCacheEntry{content: msg.content, paneEnd: msg.paneEnd, at: time.Now()}
	if msg.entry == m.previewEntry {
		m.previewPending = false
		m.previewContent = msg.content
		m.previewPaneEnd = msg.paneEnd
		if m.previewFollowTail {
			m.followPreviewTail()
		} else {
			m.previewOffset = min(m.previewOffset, previewMaxOffset(m.previewWithSessionNote(m.previewEntry, m.previewContent), m.previewHeight()))
		}
	}
	return m, nil
}

func (m model) handleConfigReloadMsg(msg configReloadMsg) (tea.Model, tea.Cmd) {
	changed := !reflect.DeepEqual(m.resolvedCfg, msg.cfg)
	m.configMtime = msg.mtime
	// If a non-zero mtime came back, the file is tracked and
	// (if changed) the config was reloaded. Re-derive the things
	// that depend on config: styles, watcher options.
	if !msg.mtime.IsZero() {
		m.styles = newStyleBundle(msg.cfg.Style)
		m.resolvedCfg = msg.cfg
		m.watchOpt = msg.cfg.toWatchingConfig().compilePatterns()
		m.keymap = buildKeymap(msg.cfg)
		m.floatWaiting = msg.cfg.Waiting.floatToTop()
		// Pick up auto-save interval changes. If it was disabled and
		// is now enabled, start the ticker; if disabled, the tick
		// handler stops rescheduling on its own.
		wasOff := m.autoSaveEvery <= 0
		m.autoSaveEvery = parseDuration(msg.cfg.Resurrect.AutoSaveInterval, 0)
		var cmds []tea.Cmd
		if changed {
			clear(m.previewCache)
			cmds = append(cmds, m.updateTagsCmd(true))
			switch m.mode {
			case modeList:
				prev, hasPrev := m.selectedIdentity()
				m.refilter()
				if hasPrev {
					m.restoreSelection(prev)
				}
				cmds = append(cmds, m.updatePreviewCmd())
			case modeTag:
				m.items = m.allTags()
				m.refilter()
			}
		}
		if wasOff && m.autoSaveEvery > 0 {
			cmds = append(cmds, resurrectAutoSaveTickCmd(m.autoSaveEvery))
		}
		return m, tea.Batch(cmds...)
	}
	return m, nil
}

func (m model) handleFilesMsg(msg filesMsg) (tea.Model, tea.Cmd) {
	if msg.generation != m.loadGeneration {
		return m, nil
	}
	m.loading = false
	m.loadFailed = false
	m.items = msg.files
	m.errText = ""
	m.input.SetValue("")
	m.refilterFromTop()
	return m, nil
}

func (m model) handlePinMsg(msg pinMsg) (tea.Model, tea.Cmd) {
	if m.pinned == nil {
		m.pinned = make(map[string]bool)
	}
	if msg.pinned {
		m.pinned[msg.entry] = true
	} else {
		delete(m.pinned, msg.entry)
	}
	if m.mode != modeList {
		return m, nil
	}
	prev, hasPrev := m.selectedIdentity()
	m.refilter()
	if hasPrev {
		m.restoreSelection(prev)
	}
	return m, m.updatePreviewCmd()
}
