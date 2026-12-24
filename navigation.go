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
	loading            bool
	fileSearchDir      string
	windowsServerLabel string
	loops              map[string]loopSession
	loopCleanup        loopCleanupState
	cleanups           map[string]cleanupSession
	cleanup            cleanupState
	marked             map[int]bool
	waitingRows        []string

	// Per-source metadata that loading a sub-source overwrites.
	sessionPaths        map[string]string
	sessionMeta         map[string]sessionMeta
	sessionInfo         map[string]sessionInfo
	dupBasenames        map[string]bool
	entryHintPath       map[int]string
	annots              map[string]string
	dirty               map[string]bool
	zoxideScores        map[string]float64
	watchSourceTopology string

	snippetTarget           paneTarget
	snippetTargetKind       snippetTargetKind
	snippetCurrentOpt       snippetTargetOption
	snippetSelectedOpt      snippetTargetOption
	snippetChoices          []SnippetConfig
	allSnippetChoices       []SnippetConfig
	snippetCategory         string
	snippetState            snippetTargetState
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
		sessionPaths:        maps.Clone(m.sessionPaths),
		sessionMeta:         maps.Clone(m.sessionMeta),
		sessionInfo:         maps.Clone(m.sessionInfo),
		dupBasenames:        maps.Clone(m.dupBasenames),
		entryHintPath:       maps.Clone(m.entryHintPath),
		annots:              maps.Clone(m.annots),
		dirty:               maps.Clone(m.dirty),
		zoxideScores:        maps.Clone(m.zoxideScores),
		watchSourceTopology: m.watchSourceTopology,
		loading:             m.loading,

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
		frame.snippetTargetKind = m.snippetTargetKind
		frame.snippetCurrentOpt = m.snippetCurrentOpt
		frame.snippetSelectedOpt = m.snippetSelectedOpt
		frame.snippetChoices = slices.Clone(m.snippetChoices)
		frame.allSnippetChoices = slices.Clone(m.allSnippetChoices)
		frame.snippetCategory = m.snippetCategory
		frame.snippetState = m.snippetState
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
		m.snippetTargetKind = frame.snippetTargetKind
		m.snippetCurrentOpt = frame.snippetCurrentOpt
		m.snippetSelectedOpt = frame.snippetSelectedOpt
		m.snippetTargetLoading = false
		m.snippetChoices = slices.Clone(frame.snippetChoices)
		m.allSnippetChoices = slices.Clone(frame.allSnippetChoices)
		m.snippetCategory = frame.snippetCategory
		m.snippetState = frame.snippetState
		m.snippetPreview = frame.snippetPreview
		m.snippetClipboardPending = frame.snippetClipboardPending
		m.snippetEmptyUnavailable = frame.snippetEmptyUnavailable
	}
	if frame.mode == modeBranch {
		m.branches = slices.Clone(frame.branches)
		m.repo = frame.repo
	}

	crossSource := frame.src != prevSrc
	if crossSource {
		m.sessionPaths = maps.Clone(frame.sessionPaths)
		m.sessionMeta = maps.Clone(frame.sessionMeta)
		m.sessionInfo = maps.Clone(frame.sessionInfo)
		m.dupBasenames = maps.Clone(frame.dupBasenames)
		m.entryHintPath = maps.Clone(frame.entryHintPath)
		m.annots = maps.Clone(frame.annots)
		m.dirty = maps.Clone(frame.dirty)
		m.zoxideScores = maps.Clone(frame.zoxideScores)
		m.watchSourceTopology = frame.watchSourceTopology
		m.loadGeneration++
		m.loading = false
		m.watchSourceLoading = false
	}
	m.errText = ""
	m.searchEdit = false
	m.loadFailed = false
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
			m.previewOffset = min(m.previewOffset, previewMaxOffset(content, m.previewHeight()))
		} else {
			m.previewEntry = ""
			m.previewContent = ""
			m.previewPaneEnd = 0
			m.previewOffset = 0
			m.previewFollowTail = true
		}
		if crossSource {
			return tea.Batch(m.updatePreviewCmd(), m.resumeSourceCmd(frame.loading)), true
		}
		return m.updatePreviewCmd(), true
	}

	return nil, true
}

// resumeSourceCmd re-issues the asynchronous work of a restored source. Its
// earlier results are discarded by the generation bump, or arrived while the
// sub-source was active.
func (m *model) resumeSourceCmd(wasLoading bool) tea.Cmd {
	if wasLoading {
		m.loading = true
		if m.src == srcFiles {
			return loadFilesCmd(m.fileSearchDir, m.loadGeneration)
		}
		return loadCmd(m.src, m.loadGeneration, m.currentSession, m.sessionInfo)
	}
	if m.src == srcFiles || m.src == srcWindows {
		return nil
	}
	cmds := []tea.Cmd{repositoryCmd(m.items, m.sessionPaths, m.loadGeneration), m.updateTagsCmd(true)}
	if (m.src == srcDefault || m.src == srcAll) && !allServersMode {
		cmds = append(cmds, zoxideEnrichmentCmd(m.sessionInfo, m.loadGeneration))
	}
	return tea.Batch(cmds...)
}
