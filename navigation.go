package main

import (
	"maps"
	"slices"

	tea "github.com/charmbracelet/bubbletea"
)

// returnFrame snapshots the state of a view before entering a nested view or
// modal so Esc can unwind one layer at a time and restore the previous screen.
type returnFrame struct {
	mode               uiMode
	src                sourceKind
	vimMode            vimModeType
	input              string
	inputCursor        int
	historyPos         int
	tagFilter          string
	groupFilter        string
	items              []string
	sourceBaseItems    []string
	loadGeneration     uint64
	fileSearchDir      string
	windowsServerLabel string
	loops              map[string]loopSession
	loopCleanup        loopCleanupState
	cleanups           map[string]cleanupSession
	cleanup            cleanupState
	marked             map[int]bool
	waitingRows        []string

	snippetTarget           paneTarget
	snippetChoices          []SnippetConfig
	allSnippetChoices       []SnippetConfig
	snippetCategory         string
	snippetPreview          string
	snippetActionKey        string
	snippetClipboardPending bool
	snippetEmptyUnavailable bool

	branches   []branchEntry
	repo       string
	branchName string

	selection    selectionIdentity
	hasSelection bool
	cursor       int
	offset       int

	previewEntry      string
	previewContent    string
	previewPaneEnd    int
	previewOffset     int
	previewFollowTail bool
}

func cloneLoopCleanupState(s loopCleanupState) loopCleanupState {
	s.marked = maps.Clone(s.marked)
	s.targets = slices.Clone(s.targets)
	return s
}

func cloneCleanupState(s cleanupState) cleanupState {
	s.marked = maps.Clone(s.marked)
	s.targets = slices.Clone(s.targets)
	s.hiddenEntries = maps.Clone(s.hiddenEntries)
	return s
}

func (m *model) captureReturnFrame() returnFrame {
	frame := returnFrame{
		mode:               m.mode,
		src:                m.src,
		vimMode:            m.vimMode,
		input:              m.input.Value(),
		inputCursor:        m.input.Position(),
		historyPos:         m.historyPos,
		tagFilter:          m.tagFilter,
		groupFilter:        m.groupFilter,
		items:              slices.Clone(m.items),
		sourceBaseItems:    slices.Clone(m.sourceBaseItems),
		loadGeneration:     m.loadGeneration,
		fileSearchDir:      m.fileSearchDir,
		windowsServerLabel: m.windowsServerLabel,
		loops:              maps.Clone(m.loops),
		loopCleanup:        cloneLoopCleanupState(m.loopCleanup),
		cleanups:           maps.Clone(m.cleanups),
		cleanup:            cloneCleanupState(m.cleanup),
		marked:             maps.Clone(m.marked),
		cursor:             m.cursor,
		offset:             m.offset,
		previewEntry:       m.previewEntry,
		previewContent:     m.previewContent,
		previewPaneEnd:     m.previewPaneEnd,
		previewOffset:      m.previewOffset,
		previewFollowTail:  m.previewFollowTail,
	}
	switch m.mode {
	case modeList:
		frame.selection, frame.hasSelection = m.selectedIdentity()
		if m.src == srcWaiting {
			frame.waitingRows = waitingPaneRows(m.waiting)
		}
	case modeSnippetSelect:
		frame.snippetTarget = m.snippetTarget
		frame.snippetChoices = slices.Clone(m.snippetChoices)
		frame.allSnippetChoices = slices.Clone(m.allSnippetChoices)
		frame.snippetCategory = m.snippetCategory
		frame.snippetPreview = m.snippetPreview
		frame.snippetClipboardPending = m.snippetClipboardPending
		frame.snippetEmptyUnavailable = m.snippetEmptyUnavailable
		if m.cursor >= 0 && m.cursor < len(m.filtered) {
			idx := m.filtered[m.cursor]
			if idx >= 0 && idx < len(m.snippetChoices) {
				frame.snippetActionKey = snippetActionKey(m.snippetChoices[idx])
			}
		}
	case modeBranch:
		frame.branches = slices.Clone(m.branches)
		frame.repo = m.repo
		if m.cursor >= 0 && m.cursor < len(m.filtered) {
			idx := m.filtered[m.cursor]
			if idx >= 0 && idx < len(m.branches) {
				frame.branchName = m.branches[idx].name
			}
		}
	}
	return frame
}

func (m *model) pushReturnFrame() {
	m.returnStack = append(m.returnStack, m.captureReturnFrame())
}

func (m *model) dropTopReturnFrame() {
	if len(m.returnStack) > 0 {
		m.returnStack = m.returnStack[:len(m.returnStack)-1]
	}
}

func (m *model) syncEnrichedReturnFrames(generation uint64, items []string) {
	for i := range m.returnStack {
		f := &m.returnStack[i]
		if f.mode == modeList && f.loadGeneration == generation && (f.src == srcDefault || f.src == srcAll) {
			f.items = slices.Clone(items)
		}
	}
}

func (m *model) restoreReturnFrame() (tea.Cmd, bool) {
	n := len(m.returnStack)
	if n == 0 {
		return nil, false
	}
	frame := m.returnStack[n-1]
	m.returnStack = m.returnStack[:n-1]

	prevSrc := m.src
	m.mode = frame.mode
	m.src = frame.src
	if m.vimEnabled {
		m.vimMode = frame.vimMode
	}
	m.input.SetValue(frame.input)
	m.input.SetCursor(frame.inputCursor)
	m.historyPos = frame.historyPos
	m.tagFilter = frame.tagFilter
	m.groupFilter = frame.groupFilter
	m.sourceBaseItems = slices.Clone(frame.sourceBaseItems)
	m.fileSearchDir = frame.fileSearchDir
	m.windowsServerLabel = frame.windowsServerLabel
	m.loops = maps.Clone(frame.loops)
	m.loopCleanup = cloneLoopCleanupState(frame.loopCleanup)
	m.cleanups = maps.Clone(frame.cleanups)
	m.cleanup = cloneCleanupState(frame.cleanup)
	m.marked = maps.Clone(frame.marked)

	if frame.mode == modeList && frame.src == srcWaiting {
		currentRows := waitingPaneRows(m.waiting)
		if !slices.Equal(currentRows, frame.waitingRows) {
			m.items = currentRows
		} else {
			m.items = slices.Clone(frame.items)
		}
	} else {
		m.items = slices.Clone(frame.items)
	}

	if frame.mode == modeSnippetSelect {
		m.snippetTarget = frame.snippetTarget
		m.snippetChoices = slices.Clone(frame.snippetChoices)
		m.allSnippetChoices = slices.Clone(frame.allSnippetChoices)
		m.snippetCategory = frame.snippetCategory
		m.snippetPreview = frame.snippetPreview
		m.snippetClipboardPending = frame.snippetClipboardPending
		m.snippetEmptyUnavailable = frame.snippetEmptyUnavailable
	}
	if frame.mode == modeBranch {
		m.branches = slices.Clone(frame.branches)
		m.repo = frame.repo
	}

	if frame.src != prevSrc {
		m.loadGeneration++
		m.loading = false
		m.watchSourceLoading = false
	}
	m.errText = ""
	m.refilter()

	switch m.mode {
	case modeList:
		restored := false
		if frame.hasSelection {
			restored = m.restoreSelection(frame.selection)
		}
		if restored {
			m.offset = frame.offset
			m.clampScroll()
		} else {
			m.cursor = min(frame.cursor, max(0, len(m.filtered)-1))
			m.offset = frame.offset
			m.clampScroll()
		}
	case modeSnippetSelect:
		restored := false
		if frame.snippetActionKey != "" {
			for i, idx := range m.filtered {
				if idx >= 0 && idx < len(m.snippetChoices) && snippetActionKey(m.snippetChoices[idx]) == frame.snippetActionKey {
					m.cursor = i
					restored = true
					break
				}
			}
		}
		if !restored {
			m.cursor = min(frame.cursor, max(0, len(m.filtered)-1))
		}
		m.offset = frame.offset
		m.clampScroll()
	case modeBranch:
		restored := false
		if frame.branchName != "" {
			for i, idx := range m.filtered {
				if idx >= 0 && idx < len(m.branches) && m.branches[idx].name == frame.branchName {
					m.cursor = i
					restored = true
					break
				}
			}
		}
		if !restored {
			m.cursor = min(frame.cursor, max(0, len(m.filtered)-1))
		}
		m.offset = frame.offset
		m.clampScroll()
	default:
		m.cursor = min(frame.cursor, max(0, len(m.filtered)-1))
		m.offset = frame.offset
		m.clampScroll()
	}

	if m.mode == modeList {
		curSel, ok := m.selected()
		previewMatched := false
		if ok && frame.previewEntry != "" {
			if curSel == frame.previewEntry {
				previewMatched = true
			} else {
				prevID, prevOK := m.selectionIdentityFor(frame.previewEntry)
				curID, curOK := m.selectionIdentityFor(curSel)
				if prevOK && curOK && curID.hasPane && curID.matches(prevID) {
					previewMatched = true
				}
			}
		}
		if previewMatched {
			m.previewEntry = curSel
			m.previewContent = frame.previewContent
			m.previewPaneEnd = frame.previewPaneEnd
			m.previewOffset = frame.previewOffset
			m.previewFollowTail = frame.previewFollowTail
			content := m.previewWithSessionNote(m.previewEntry, m.previewContent)
			m.previewOffset = min(m.previewOffset, previewMaxOffset(content, m.listHeight()))
		} else {
			m.previewEntry = ""
			m.previewContent = ""
			m.previewPaneEnd = 0
			m.previewOffset = 0
			m.previewFollowTail = true
		}
		return m.updatePreviewCmd(), true
	}

	return nil, true
}
