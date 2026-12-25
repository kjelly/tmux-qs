package main

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// fuzzyParallelThreshold is the entry count at/above which refilter fans
// the per-entry scoring out across workers. Below it the single-threaded
// path (which reuses the engine's slab + Chars cache) is faster because it
// avoids goroutine and per-worker-slab overhead.
const fuzzyParallelThreshold = 1500

// uiMode is the TUI's high-level state — which "screen" is currently
// being shown. Most keybindings only make sense in modeList.
type uiMode int

const (
	modeList uiMode = iota
	modeBranch
	modeHelp
	modeFiles
	modeAgentSelect
	modeTag
	modeGroup
	modeSnippetSelect
	modeSessionNote
	modeActionInput
	modeActions
)

// vimModeType tracks the input modality within modeList. vimInsert is
// the default: the textinput is focused and typing filters the list.
// vimNormal disables the textinput and interprets keys as vim commands
// (j/k, gg/G, dd, yy, etc.). Esc toggles between the two; in vimNormal
// Esc quits the program.
type vimModeType int

const (
	vimInsert vimModeType = iota
	vimNormal
)

type (
	itemsMsg struct {
		backgroundTopology string
		sourceTopology     string
		generation         uint64
		src                sourceKind
		items              []string
		zoxideScores       map[string]float64
		// info is the tmux session snapshot (path + meta), captured in
		// the same background goroutine as the item load so the Update
		// loop never forks tmux synchronously.
		info     map[string]sessionInfo
		loops    map[string]loopSession
		cleanups map[string]cleanupSession
	}
	sourceEnrichmentMsg struct {
		err          error
		generation   uint64
		items        []string
		zoxideScores map[string]float64
	}
	annotMsg struct {
		generation uint64
		entries    []string
		values     map[string]string // raw entry -> git branch (without dirty mark)
	}
	dirtyMsg struct {
		generation uint64
		entries    []string
		values     map[string]bool // raw entry -> isDirty (only entries that are dirty)
	}
	branchesMsg struct {
		generation uint64
		repo       string
		branches   []branchEntry
	}
	windowsMsg struct {
		generation  uint64
		items       []string
		serverLabel string
	}
	switchedMsg        struct{ path string } // branch ready; connect to path
	toggleWorkspaceMsg struct{ err error }
	uiErrMsg           struct{ err error }
	loadErrMsg         struct {
		generation uint64
		err        error
	}
	viewErrMsg struct {
		generation uint64
		err        error
	}
	// copyDoneMsg is delivered after ctrl+y finishes writing to the
	// clipboard. path echoes what was sent (so the UI can show
	// confirmation); err is non-nil if the write failed.
	copyDoneMsg struct {
		path string
		err  error
	}
	// copyClearMsg clears the copy confirmation from the status line.
	copyClearMsg struct{}
	sendClearMsg struct{}
	noteClearMsg struct{}
	// sessionNoteSavedMsg is delivered after a note write finishes. The
	// previous value lets the UI roll back an optimistic update if the cache
	// directory is unavailable.
	sessionNoteSavedMsg struct {
		key      string
		note     string
		previous string
		sequence uint64
		err      error
	}
	previewMsg struct {
		generation uint64
		request    uint64
		entry      string
		content    string
		paneEnd    int // exclusive line index before trailing Git details; 0 for non-pane previews
	}
	// previewTickMsg fires after the preview debounce window. The
	// preview is only loaded if the cursor is still on the same entry,
	// so holding an arrow key doesn't fork git/tmux for every row
	// skimmed past.
	previewTickMsg struct {
		generation uint64
		request    uint64
		entry      string
	}
	filesMsg struct {
		generation uint64
		dir        string
		files      []string
	}
)

const (
	// previewDebounce is how long the cursor must rest on an entry
	// before its preview is loaded.
	previewDebounce = 80 * time.Millisecond
	// previewCacheTTL is how long a loaded preview is reused without
	// reloading when the cursor returns to an entry.
	previewCacheTTL   = 3 * time.Second
	previewCacheLimit = 64
)

// previewCacheEntry is one cached preview panel render.
type previewCacheEntry struct {
	content string
	paneEnd int
	at      time.Time
}

type model struct {
	sourceBaseItems         []string
	watchSourceTopology     string
	watchSourceLoading      bool
	watchSourceGeneration   uint64
	watchSourceRetryAfter   time.Time
	watchEvents             *watchEventHub
	input                   textinput.Model
	mode                    uiMode
	returnStack             []returnFrame
	homeSrc                 sourceKind // list the picker started on; Esc exits only from it
	hoverX, hoverY          int        // pointer cell, valid while hoverSet
	hoverSet                bool
	helpReturnMode          uiMode
	helpOffset              int
	helpCategory            int // index into helpCategories
	helpSearching           bool
	helpInput               textinput.Model
	src                     sourceKind
	items                   []string          // current entries (raw)
	annots                  map[string]string // raw entry -> git branch (without dirty mark)
	dirty                   map[string]bool   // raw entry -> isDirty (only entries confirmed dirty)
	branches                []branchEntry     // branch-mode entries
	repo                    string            // branch-mode repo path
	pinned                  map[string]bool
	zoxideScores            map[string]float64 // entry path -> zoxide frecency score
	fileSearchDir           string
	currentSession          string
	currentSocket           string
	currentPath             string
	agentSelectTarget       string
	agentSelectServer       string
	agentSelectPath         string
	selectedAgent           string
	savedItems              []string
	templateMode            bool // true when Alt-t triggered template selection
	snippetTarget           paneTarget
	snippetTargetKind       snippetTargetKind
	snippetCurrentOpt       snippetTargetOption
	snippetSelectedOpt      snippetTargetOption
	snippetTargetLoading    bool
	snippetChoices          []SnippetConfig
	allSnippetChoices       []SnippetConfig
	snippetCategory         string
	snippetState            snippetTargetState
	selectedSnippet         SnippetConfig
	snippetPreview          string
	snippetGeneration       uint64
	snippetClipboardPending bool
	snippetEmptyUnavailable bool
	openSnippets            bool // open current-pane snippets after the initial list load

	// sessionNotes is keyed by server endpoint + session name. Notes are
	// loaded once at startup and saved through a small background command so
	// editing never blocks the Bubble Tea update loop.
	sessionNotes      map[string]string
	noteEditor        sessionNoteEditor
	noteSession       string
	noteServer        tmuxServerSpec
	noteReturnMode    uiMode
	noteReturnInput   string
	noteReturnHistory int
	noteSaveSequence  uint64
	noteConfirm       string

	// Dedicated editor state for Send (Alt-Enter), Rename (Ctrl-r), and
	// New session (Alt-m), keeping fuzzy search separate from action text.
	actionKind        actionInputKind
	actionInput       textinput.Model
	actionTarget      paneTarget
	actionServerLabel string
	actionWaitingPane bool
	actionClearSearch bool
	actionPending     bool
	actionHistoryPos  int
	lastSelected      string
	actionsMenu       actionsMenuState

	// vimMode is the input modality within modeList. vimInsert is
	// the default; vimNormal disables textinput and accepts vim
	// commands. Esc toggles insert→normal; in normal mode Esc quits.
	vimMode vimModeType
	// vimCount accumulates digit prefix (e.g. "5" before "j" to move
	// 5 lines). Reset after each action.
	vimCount string
	// vimLastKey tracks the last key pressed in normal mode, used
	// to detect double-key sequences like "dd" and "gg" (vim's
	// standard way of expressing "kill" and "go to top"). Reset by
	// any non-matching key.
	vimLastKey string
	// vimEnabled determines if Vim mode is enabled.
	vimEnabled bool
	// searchEdit enables keyboard multi-word search editing in modeList
	// (Space inserts a literal space instead of opening snippets).
	searchEdit bool
	// loadFailed records that the active source failed to load so the
	// empty list renders a load error rather than "No matches".
	loadFailed bool

	filtered []int // indices into items/branches matching the query
	cursor   int   // index into filtered
	offset   int   // scroll offset into filtered
	// matchIdx stores the fuzzy-match character indices for each
	// filtered entry, used by the renderer to highlight matched
	// characters. Indexed by the entry's index in m.items (NOT by
	// position in m.filtered), so the renderer looks it up via
	// m.matchIdx[m.filtered[row]]. Empty (nil) when the query is
	// empty or the entry didn't match.
	matchIdx map[int][]int

	width, height int
	errText       string
	loading       bool
	// loadGeneration invalidates results from an older source request. Bubble
	// Tea commands cannot be cancelled once started, so the receiver must
	// discard completions that no longer describe the visible source.
	loadGeneration     uint64
	previewRequest     uint64
	windowsServerLabel string
	styles             styleBundle // lipgloss styles resolved from config
	// resolvedCfg is the resolved tmux-qs configuration, mirrored
	// on the model so the renderer can consult it on every frame
	// without forking `loadConfig()` (which holds a mutex).
	// Refreshed on configReloadMsg; defaults applied at newModel
	// time.
	resolvedCfg Config
	// themeWatch is true when the running TUI should poll tmux's
	// current client width and @eink-widths, then re-apply the theme when it
	// changes. Set by main() right before tea.NewProgram runs (see
	// theme.go). Off when TMUX_QS_THEME=light|dark or when not in tmux.
	themeWatch bool

	// pane watcher state
	selfPane paneKey        // tmux-qs popup's own pane (excluded from detection)
	waiting  waitingInfo    // latest aggregation result
	watchOpt WatchingConfig // watcher options resolved from config (re-injected on tick)
	// paneCaptures is the per-pane capture snapshot (tty mtime + buffer)
	// from the last watcher tick, fed into the next watchCmd so it can
	// (a) detect "stuck" panes (buffer unchanged across ticks) and
	// (b) skip re-capturing panes whose tty hasn't changed.
	paneCaptures map[paneKey]paneCapture
	// watchErrs counts consecutive watcher failures. Reset to 0 on a
	// successful tick. Drives the exponential backoff in watch.go so a
	// hung tmux server doesn't peg the CPU.
	watchErrs int
	// watchLastErr holds the most recent watcher error message (or
	// "" if the last tick succeeded). Surfaced in the status line so
	// the user can see when the watcher is struggling.
	watchLastErr string

	// inputPad is the number of blank lines printed before the prompt
	// line; used in popup mode to roughly center the input vertically
	// when there is spare vertical space.
	inputPad int

	// copyConfirm holds a "✓ copied <path>" message that briefly
	// replaces the status line after ctrl+y succeeds. expiresAt
	// triggers a copyClearMsg to remove it.
	copyConfirm string
	// sendConfirm is the brief success status for a pane-targeted send.
	sendConfirm      string
	sendConfirmUntil time.Time

	// sessionMeta is a snapshot of `tmux list-sessions` metadata
	// (created time, last-active time) used to render per-row age
	// hints. Refreshed on each itemsMsg.
	sessionMeta map[string]sessionMeta

	// sessionPaths is the most recent snapshot of session-name ->
	// session_path, used by Ctrl-y, Ctrl-b, and Alt-j/Alt-k. Refreshed
	// on each itemsMsg. Caching avoids forking `tmux list-sessions`
	// on every keystroke.
	sessionPaths map[string]string

	// sessionInfo is the most recent snapshot of session-name ->
	// sessionInfo (path, window/pane counts, meta). Refreshed on each
	// itemsMsg. Used by renderEntry for window/pane count display.
	sessionInfo map[string]sessionInfo

	// dupBasenames tracks distinct roots with the same basename for display.
	dupBasenames map[string]bool
	// entryHintPath is the cwd hint for m.items[i] when the row
	// is a tmux session whose directory basename collides with
	// another session's basename (e.g. two sessions whose cwd ends
	// in "/foo"). The hint lets choose() forward the exact target
	// to connect() so the right session is picked. Empty string
	// means "no hint; m.items[i] is its own name."
	entryHintPath map[int]string

	// showDetail toggles a "per-pane detail panel" rendered inline
	// under the cursor row when it's a waiting entry. Toggled by
	// Ctrl-Space (a free binding in the current keymap).
	showDetail bool

	// pendingKill holds the entry the user pressed Ctrl-d on once;
	// the kill only happens when Ctrl-d is pressed a second time on
	// the same entry. Reset on any cursor move or filter change.
	pendingKill string
	loops       map[string]loopSession
	loopCleanup loopCleanupState
	cleanups    map[string]cleanupSession
	cleanup     cleanupState

	// marked is the set of filtered indices that have been toggled
	// with Space for multi-select batch operations. Reset on source
	// reload or mode change.
	marked map[int]bool

	// tagFilter is the currently active tag filter. When non-empty,
	// only entries that have this tag are shown. Set by the tag
	// selection mode (Ctrl-,). Cleared by pressing Ctrl-, again or
	// Esc.
	tagFilter     string
	autoTags      map[string]tagSnapshot
	tagRequest    uint64
	tagGeneration uint64
	tagsLoading   bool
	// groupFilter is the currently active group filter. When
	// non-empty, only entries that have this group are shown. Set
	// by the group selection mode (Ctrl-;). Cleared by pressing
	// Ctrl-; again or Esc.
	groupFilter string

	toggleSwitchPending bool // Alt-q workspace switch is in flight

	// final selection, consumed by main after the program quits
	result           string // final selection (directory, session, or branch)
	resultPaneID     string
	resultPaneTarget string
	resultReadOnly   bool
	resultCommand    string // chosen command from the global command palette
	resultEinkTarget string // selected workspace for the normal/eink pair toggle
	resultServer     string // server name from a "[server] session" entry in all-servers mode; "" otherwise
	resultHintPath   string // path hint from a "name\t<path>" picker entry; "" otherwise
	openWithAgent    bool   // true if chosen via Alt-v

	// preview panel state
	previewEntry      string
	previewContent    string
	previewGit        *gitPreviewCache
	previewCache      map[string]previewCacheEntry
	previewPaneEnd    int
	previewFollowTail bool
	previewPending    bool // the cursor moved; the preview has not loaded yet
	// previewOffset is the number of lines scrolled off the TOP of
	// the preview panel. 0 = top of the preview content. Independent
	// of the list cursor so the user can scroll a long preview
	// without losing their place in the session list. A new pane preview
	// starts at its latest output, while manual scrolling keeps its place.
	previewOffset int

	// configMtime is the mtime of the config file at the last
	// successful hot-reload check. Compared against the file's
	// current mtime on each configCheckTickCmd tick. Zero means
	// "no file is tracked, skip the check".
	configMtime time.Time

	// autoSaveEvery is the resurrect auto-save interval resolved from
	// config. Zero disables periodic auto-save.
	autoSaveEvery time.Duration

	// keymap translates a pressed key to its canonical key before the
	// handleKey switch, implementing the [keybindings] config overrides.
	// nil when no overrides are configured (the common case).
	keymap map[string]string

	// inputHistory is the persisted list of previously submitted input
	// texts (oldest first); historyPos is the recall cursor into it.
	// historyPos == len(inputHistory) means "not currently recalling".
	inputHistory []string
	historyPos   int

	// recentCache is a memoized copy of recent.json, refreshed on
	// init and on every recordTouch. refilter's hot path reads this
	// instead of hitting the disk on every keystroke.
	recentCache recentFile

	// visitStack is a memoized copy of the client's visit-stack.json
	// (see visit_stack.go), loaded once at startup. It's session names
	// in the order this tmux-qs client actually switched to them
	// (most recent first) — recorded only by tmux-qs's own connect
	// flow, so it's immune to a session's #{session_activity} being
	// bumped by unattended background output. refilter's sort uses it
	// as the primary recency signal for tmux-session rows; recordVisit
	// itself only runs after the TUI process has already exited (see
	// main.go), so this never goes stale mid-run.
	visitStack []string

	// floatWaiting mirrors [waiting] float_to_top: when set, sessions
	// with a waiting agent sort just under pinned entries in the
	// default/all list.
	floatWaiting bool

	// killedUndo holds snapshots of the most recently killed session(s)
	// so Alt-u can recreate them (name, path, window/pane layout, and
	// allowed running programs). Captured just before kill-session.
	killedUndo []serverResurrectSnapshot

	// fuzzy is the reusable fzf matcher (slab + Chars cache) used by
	// refilter. Lazily initialized so models built as bare literals in
	// tests still work.
	fuzzy *fuzzyEngine
}

// configCheckInterval is how often the config file's mtime is polled. It is
// a variable only so tests that run Init's commands do not wait out the timer.
var configCheckInterval = 5 * time.Second

type configReloadMsg struct {
	cfg   Config
	mtime time.Time
}

// configCheckTickCmd schedules the next config mtime check. The
// returned tea.Cmd fires a configCheckTickMsg after the interval;
// the model decides whether to actually stat the file or trigger a
// reload.
func configCheckTickCmd() tea.Cmd {
	return tea.Tick(configCheckInterval, func(time.Time) tea.Msg {
		return configCheckTickMsg{}
	})
}

type configCheckTickMsg struct{}

// resurrectAutoSaveMsg fires on the resurrect auto-save interval.
type resurrectAutoSaveMsg struct{}

func resurrectAutoSaveTickCmd(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return resurrectAutoSaveMsg{} })
}

// resurrectSaveCmd snapshots the workspace state in the background
// (it forks tmux), staying silent so periodic saves don't flash the
// tmux status line.
func resurrectSaveCmd() tea.Cmd {
	return func() tea.Msg {
		_ = doResurrectSave(false)
		return nil
	}
}

// newModel builds the initial TUI state. Optional positional args:
//
//	themeWatch  — enable live terminal-bg watching via watchTheme()
//	restore     — load the cached "last view" and apply it, so a
//	              reopen within lastViewTTL resumes the previous list
//	              state. Fast-path CLI flags (--last etc.) pass false.
//	openSnippets — open current-pane snippets after the initial list load.
//
// We keep the variadic signature so existing call sites that pass
// just `themeWatch` (and tests that pass nothing) keep compiling.
func newModel(opts ...bool) model {
	themeWatch := false
	if len(opts) > 0 {
		themeWatch = opts[0]
	}
	restore := false
	if len(opts) > 1 {
		restore = opts[1]
	}
	vimEnabled := defaultVimEnabled
	if len(opts) > 2 {
		vimEnabled = opts[2]
	}
	openSnippets := false
	if len(opts) > 3 {
		openSnippets = opts[3]
	}
	ti := textinput.New()
	ti.Prompt = ""
	ti.Focus()
	// Load config here (not in Init) because Init is a value receiver and
	// any mutation is lost. newModel's return value is what gets handed
	// to tea.NewProgram, so the watchOpt is preserved for Update to use.
	cfg := loadConfig()
	// Seed waiting state from the cross-process cache so a quick
	// reopen of the popup can surface the most recent waiting agents
	// before the first watcher tick arrives.
	w, _ := loadWaitingCache()
	if allServersMode {
		w = waitingInfo{}
	}
	hist := loadInputHistory()
	startup := startupTmuxContext()
	m := model{
		input:          ti,
		src:            srcDefault,
		annots:         map[string]string{},
		dirty:          map[string]bool{},
		height:         24,
		width:          80,
		styles:         newStyleBundle(cfg.Style),
		resolvedCfg:    cfg,
		watchOpt:       cfg.toWatchingConfig().compilePatterns(),
		waiting:        w,
		previewCache:   map[string]previewCacheEntry{},
		previewGit:     newGitPreviewCache(),
		sessionNotes:   loadSessionNotes(),
		noteEditor:     newSessionNoteEditor(),
		actionInput:    newActionInput(),
		pinned:         loadPinned(),
		currentSession: startup.session,
		currentSocket:  startup.socket,
		currentPath:    startup.path,
		selfPane:       startup.pane,
		themeWatch:     themeWatch,
		autoSaveEvery:  parseDuration(cfg.Resurrect.AutoSaveInterval, 0),
		keymap:         buildKeymap(cfg),
		inputHistory:   hist,
		historyPos:     len(hist),
		recentCache:    loadRecent(),
		visitStack:     loadVisitStack().entries,
		floatWaiting:   cfg.Waiting.FloatToTop,
		fuzzy:          newFuzzyEngine(),
		vimEnabled:     vimEnabled,
		openSnippets:   openSnippets,
	}
	m.applyDisplayMode()
	m.resizeNoteEditor()
	// Restore the previously-seen list state if the caller opted
	// in. We do this AFTER the default m is fully populated so a
	// missing cache can never leave the model in a half-built
	// state. Items / filtered / marked are intentionally NOT
	// restored — they are recomputed from the source in Init().
	//
	// The log lines below are diagnostic: if the 60s restore ever
	// seems to not work, running the binary directly (not via
	// `make build` without reinstalling) shows whether the cache
	// was found, accepted, and applied. If you see "cache missing
	// or expired" right after a successful exit, the most likely
	// cause is a stale binary in $PATH — the popup child
	// inherited the OLD code that did not write the cache.
	if restore {
		if lv, ok := loadLastView(); ok {
			log.Printf("tmux-qs: restoring last view from %s: src=%v input=%q cursor=%d mode=%v",
				lastViewPath(), sourceKind(lv.Src), lv.Input, lv.Cursor, uiMode(lv.Mode))
			applyLastView(&m, lv)
		} else {
			log.Printf("tmux-qs: no last view to restore (cache missing or expired): %s", lastViewPath())
		}
	}
	if !isSubSource(m.src) {
		// A restored sub-source keeps Sessions as the list Esc returns to.
		m.homeSrc = m.src
	}
	return m
}

// atHomeSource reports whether Esc has no outer list left to return to.
// Sessions and All show the same list, so either one counts as the other.
func (m model) atHomeSource() bool {
	same := func(src sourceKind) bool { return src == srcDefault || src == srcAll }
	return m.src == m.homeSrc || (same(m.src) && same(m.homeSrc))
}

// escapeToHome returns from a source that was opened by a tab or a shortcut
// to the list the picker started on. Esc exits only from that list, so a
// repeated Back press cannot close the picker from a side view.
func (m model) escapeToHome() (tea.Model, tea.Cmd, bool) {
	if m.mode != modeList || m.atHomeSource() {
		return m, nil, false
	}
	next, cmd := m.activateSource(m.homeSrc)
	return next, cmd, true
}

// startupContext is the one tmux snapshot needed while constructing a model.
// Keeping session, cwd, and pane identity together prevents the old startup
// sequence from forking display-message, list-sessions, then display-message
// again for three values from the same instant.
type startupContext struct {
	socket  string
	session string
	path    string
	pane    paneKey
}

func startupTmuxContext() startupContext {
	args := []string{"display-message", "-p"}
	if paneID := strings.TrimSpace(os.Getenv(popupPaneEnv)); paneID != "" {
		args = append(args, "-t", paneID)
	}
	args = append(args, "#{session_name}\t#{pane_current_path}\t#{window_id}\t#{pane_index}\t#{socket_path}")
	out, err := tmuxRunOut(args...)
	if err != nil {
		return startupContext{path: initialCurrentPath()}
	}
	parts := strings.Split(strings.TrimSpace(out), "\t")
	if len(parts) < 5 {
		return startupContext{path: initialCurrentPath()}
	}
	idx, _ := strconv.Atoi(parts[3])
	path := parts[1]
	if callerPath := strings.TrimSpace(os.Getenv(popupCwdEnv)); callerPath != "" {
		path = callerPath
	}
	return startupContext{
		session: parts[0], path: path, socket: parts[4],
		pane: paneKey{session: parts[0], window: parts[2], paneIndex: idx},
	}
}

func initialCurrentPath() string {
	if path := strings.TrimSpace(os.Getenv(popupCwdEnv)); path != "" {
		return path
	}
	return attachedSessionPath()
}

func (m model) Init() tea.Cmd {
	// Only kick off the initial load and self-pane probe here. The watcher
	// is started by the selfPaneMsg handler so its first tick has the
	// correct self-pane exclusion (avoids a race where the popup's own
	// pane is briefly counted as waiting).
	//
	// Load the source the model is currently set to — usually
	// srcDefault for a fresh launch, but applyLastView may have
	// restored a previous src (e.g. srcPanes) when the picker is
	// reopened within lastViewTTL. We must read m.src, NOT
	// hardcode srcDefault, otherwise the restored view is
	// immediately clobbered by the itemsMsg handler's
	// `m.src = msg.src` reassignment.
	cmds := []tea.Cmd{loadCmd(m.src, m.loadGeneration, m.currentSession, m.sessionInfo), selfPaneValueCmd(m.selfPane), configCheckTickCmd()}
	if m.themeWatch {
		cmds = append(cmds, watchTheme())
	}
	if m.autoSaveEvery > 0 {
		cmds = append(cmds, resurrectAutoSaveTickCmd(m.autoSaveEvery))
	}
	return tea.Batch(cmds...)
}

func loadCmd(src sourceKind, generation uint64, currentSession string, previousInfo map[string]sessionInfo) tea.Cmd {
	return func() tea.Msg {
		if src == srcLoopSessions {
			return loadLoopSessions(generation, currentSession, previousInfo)
		}
		if src == srcCleanup {
			return loadCleanupSessions(generation, currentSession, previousInfo)
		}
		topology := loadWatchSourceTopology(src)
		started := time.Now()
		if (src == srcDefault || src == srcAll) && !allServersMode {
			items, info := loadInitialBase(currentSession)
			log.Printf("tmux-qs: source %v base loaded in %s (%d items)", src, time.Since(started).Round(time.Millisecond), len(items))
			return itemsMsg{generation: generation, src: src, items: items, info: info, sourceTopology: topology}
		}
		items, scores, info, err := loadInitialSource(src, currentSession, previousInfo)
		log.Printf("tmux-qs: source %v loaded in %s (%d items)", src, time.Since(started).Round(time.Millisecond), len(items))
		if err != nil {
			return loadErrMsg{generation: generation, err: err}
		}
		return itemsMsg{generation: generation, src: src, items: items, zoxideScores: scores, info: info, sourceTopology: topology}
	}
}

func loadInitialBase(currentSession string) ([]string, map[string]sessionInfo) {
	info := tmuxSessionInfo()
	hiddenBase := einkBaseSession(currentSession)
	items := make([]string, 0, len(info))
	for name := range info {
		if !isEinkSessionName(name) && name != hiddenBase {
			items = append(items, name)
		}
	}
	configs, _ := loadConfigSessions()
	items = append(items, configs...)
	return dedupeSourceItems(items, hiddenBase), info
}

func zoxideEnrichmentCmd(info map[string]sessionInfo, generation uint64) tea.Cmd {
	return func() tea.Msg {
		started := time.Now()
		items, scores, err := queryZoxide("", sessionInfoPaths(info))
		if err != nil {
			log.Printf("tmux-qs: zoxide enrichment failed in %s: %v", time.Since(started).Round(time.Millisecond), err)
			return sourceEnrichmentMsg{generation: generation, err: err}
		}
		log.Printf("tmux-qs: zoxide enrichment loaded in %s (%d items)", time.Since(started).Round(time.Millisecond), len(items))
		return sourceEnrichmentMsg{generation: generation, items: items, zoxideScores: scores}
	}
}

func branchesCmd(repo string, generation uint64) tea.Cmd {
	return func() tea.Msg {
		branches, err := listBranches(repo)
		if err != nil {
			return viewErrMsg{generation: generation, err: fmt.Errorf("not a git repository: %s", repo)}
		}
		if len(branches) == 0 {
			return viewErrMsg{generation: generation, err: fmt.Errorf("no branches in %s", repo)}
		}
		return branchesMsg{generation: generation, repo: repo, branches: branches}
	}
}

func jumpBranchCmd(repo string, b branchEntry) tea.Cmd {
	return func() tea.Msg {
		if b.worktreePath != "" {
			return switchedMsg{path: b.worktreePath}
		}
		if b.current {
			return switchedMsg{path: repo}
		}
		if err := switchBranch(repo, b.name); err != nil {
			return uiErrMsg{err}
		}
		return switchedMsg{path: repo}
	}
}

// copyToClipboardCmd writes path to the system clipboard via OSC 52
// and returns a copyDoneMsg describing the result. Errors are surfaced
// to the UI (status line), never silently dropped.
func copyToClipboardCmd(path string) tea.Cmd {
	return func() tea.Msg {
		err := copyToClipboard(path)
		return copyDoneMsg{path: path, err: err}
	}
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.mode == modeHelp {
		switch msg.(type) {
		case tea.KeyMsg, tea.MouseMsg:
		default:
			return m.updateBehindHelp(msg)
		}
	}
	switch msg := msg.(type) {
	case tagsMsg:
		return m.applyTags(msg)
	case repositoriesMsg:
		if msg.generation != m.loadGeneration {
			return m, nil
		}
		return m, tea.Batch(
			func() tea.Msg {
				return annotMsg{generation: msg.generation, entries: msg.entries, values: resolveBranchesByDir(msg.byDir)}
			},
			func() tea.Msg {
				return dirtyMsg{generation: msg.generation, entries: msg.entries, values: resolveDirtyByDir(msg.byDir)}
			},
		)
	case tea.WindowSizeMsg:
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

	case msgThemeChecked:
		var cmds []tea.Cmd
		if msg.fromTick && m.themeWatch {
			cmds = append(cmds, watchTheme())
		}
		if applyTheme(msg) {
			cmds = append(cmds, m.applyDisplayMode(), tea.ClearScreen)
		}
		return m, tea.Batch(cmds...)

	case itemsMsg:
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

	case loopCleanupMsg:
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

	case cleanupResultMsg:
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

	case watchSourceRefreshErrMsg:
		if msg.generation == m.watchSourceGeneration {
			m.watchSourceLoading = false
		}
		if msg.generation == m.loadGeneration {
			m.watchSourceLoading = false
			m.watchSourceRetryAfter = time.Now().Add(m.watchOpt.Poll)
			m.errText = msg.err.Error()
		}
		return m, nil

	case sourceEnrichmentMsg:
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
		m.items = items
		m.zoxideScores = msg.zoxideScores
		m.items = m.recentCache.orderedByFrecency(m.items)
		m.refilter()
		if hasPrev {
			m.restoreSelection(prev)
		}
		return m, tea.Batch(repositoryCmd(m.items, m.sessionPaths, msg.generation), m.updateTagsCmd(true), m.updatePreviewCmd())

	case annotMsg:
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
			m.refilter()
			if hasPrev {
				m.restoreSelection(prev)
			}
			curEntry, _ := m.selected()
			if curEntry != prevEntry || (m.width >= previewColumnMinWidth && m.previewEntry != curEntry) {
				return m, m.updatePreviewCmd()
			}
		}
		return m, nil

	case dirtyMsg:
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

	case selfPaneMsg:
		m.selfPane = msg.key
		return m, watchCmd(m.selfPane, m.watchOpt, m.paneCaptures, nextWatchDelay(m.watchOpt, m.watchErrs), m.watchErrs, m.pinned, m.watchEvents)

	case watchMsg:
		if msg.err != nil {
			m.watchErrs = msg.consecutiveErrs
			m.watchLastErr = msg.err.Error()
			return m, watchCmd(m.selfPane, m.watchOpt, m.paneCaptures, nextWatchDelay(m.watchOpt, m.watchErrs), m.watchErrs, m.pinned, m.watchEvents)
		}
		// Detect transitions: any session that newly entered the
		// "waiting" set since the last tick should trigger a
		// notification (terminal bell + optional desktop notif).
		var newSessions []string
		prev := m.waiting.bySession
		for name := range msg.info.bySession {
			if _, ok := prev[name]; !ok {
				newSessions = append(newSessions, name)
			}
		}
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
				m.items = rows
				m.refilter()
				if hasPrevSelection {
					m.restoreSelection(prevSelection)
				}
				reordered = true
			}
		} else if m.mode == modeList && m.floatWaiting && orderingChanged && (m.src == srcDefault || m.src == srcAll) {
			m.refilter()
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
		if len(newSessions) > 0 {
			return m, tea.Batch(next, refreshSource, refreshPreview, notifyWaitingCmd(newSessions))
		}
		return m, tea.Batch(next, refreshSource, refreshPreview)

	case branchesMsg:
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

	case windowsMsg:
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

	case toggleWorkspaceMsg:
		m.toggleSwitchPending = false
		if msg.err != nil {
			m.errText = msg.err.Error()
			return m, nil
		}
		m.errText = ""
		return m, tea.Quit

	case switchedMsg:
		m.result = msg.path
		return m, tea.Quit

	case sessionRenamedMsg:
		if m.sessionNotes != nil {
			oldKey := sessionNoteKey(msg.oldName, msg.server)
			if note := m.sessionNotes[oldKey]; note != "" {
				delete(m.sessionNotes, oldKey)
				m.sessionNotes[sessionNoteKey(msg.newName, msg.server)] = note
			}
		}
		return m, nil

	case actionSendDoneMsg:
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

	case actionRenameDoneMsg:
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

	case actionNewSessionErrMsg:
		m.actionPending = false
		m.errText = msg.err.Error()
		return m, nil

	case uiErrMsg:
		m.loading = false
		m.errText = msg.err.Error()
		return m, nil

	case loadErrMsg:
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

	case viewErrMsg:
		if msg.generation != m.loadGeneration {
			return m, nil
		}
		m.loading = false
		m.errText = msg.err.Error()
		return m, nil

	case copyDoneMsg:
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

	case copyClearMsg:
		m.copyConfirm = ""
		return m, nil

	case sendClearMsg:
		if time.Now().Before(m.sendConfirmUntil) {
			return m, nil
		}
		m.sendConfirm = ""
		return m, nil

	case noteClearMsg:
		m.noteConfirm = ""
		return m, nil

	case sessionNoteSavedMsg:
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

	case snippetTargetLoadedMsg:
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

	case snippetSendMsg:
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

	case clipboardResultMsg:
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

	case previewTickMsg:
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

	case previewMsg:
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

	case configCheckTickMsg:
		// Re-check the config file's mtime. If it changed, kick off
		// a reload. Always re-schedule the next tick.
		return m, tea.Batch(configReloadCmd(m.configMtime), configCheckTickCmd(), m.updateTagsCmd(false), m.refreshPreviewIfStaleCmd())

	case resurrectAutoSaveMsg:
		if m.autoSaveEvery <= 0 {
			return m, nil
		}
		return m, tea.Batch(resurrectSaveCmd(), resurrectAutoSaveTickCmd(m.autoSaveEvery))

	case configReloadMsg:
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
			m.floatWaiting = msg.cfg.Waiting.FloatToTop
			// Pick up auto-save interval changes. If it was disabled and
			// is now enabled, start the ticker; if disabled, the tick
			// handler stops rescheduling on its own.
			wasOff := m.autoSaveEvery <= 0
			m.autoSaveEvery = parseDuration(msg.cfg.Resurrect.AutoSaveInterval, 0)
			var cmds []tea.Cmd
			if changed {
				clear(m.previewCache)
				cmds = append(cmds, m.updateTagsCmd(true))
				if m.mode == modeList {
					prev, hasPrev := m.selectedIdentity()
					m.refilter()
					if hasPrev {
						m.restoreSelection(prev)
					}
					cmds = append(cmds, m.updatePreviewCmd())
				} else if m.mode == modeTag {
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

	case filesMsg:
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

	case pinMsg:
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

	case tea.MouseMsg:
		m.trackHover(msg)
		if msg.Action == tea.MouseActionMotion {
			// Moving the pointer only moves the hover underline.
			return m, nil
		}
		prevCursor := m.cursor
		prevFilteredLen := len(m.filtered)
		resModel, cmd := m.handleMouse(msg)
		m = resModel.(model)
		if m.cursor != prevCursor || len(m.filtered) != prevFilteredLen {
			return m, tea.Batch(cmd, m.updatePreviewCmd())
		}
		return m, cmd

	case tea.KeyMsg:
		m.rememberSelection()
		prevCursor := m.cursor
		prevFilteredLen := len(m.filtered)
		prevInputVal := m.input.Value()
		resModel, cmd := m.handleKey(msg)
		m = resModel.(model)
		if m.mode != modeActionInput && (m.cursor != prevCursor || len(m.filtered) != prevFilteredLen || m.input.Value() != prevInputVal) {
			return m, tea.Batch(cmd, m.updatePreviewCmd())
		}
		return m, cmd
	}

	var cmd tea.Cmd
	if m.mode == modeActionInput {
		m.actionInput, cmd = m.actionInput.Update(msg)
		return m, cmd
	}
	// In vimNormal mode the textinput is disabled — keys are
	// interpreted as vim commands, not as input text. Skip the
	// input.Update to prevent stray characters from leaking in.
	if m.vimMode == vimNormal {
		return m, nil
	}
	if m.mode == modeSessionNote {
		return m, m.noteEditor.update(msg)
	}
	before := m.input.Value()
	m.input, cmd = m.input.Update(msg)
	if m.input.Value() != before {
		m.historyPos = len(m.inputHistory)
		m.refilterFromTop()
		return m, tea.Batch(cmd, m.updatePreviewCmd())
	}
	return m, cmd
}

// updateBehindHelp applies a non-input message (async result, tick, resize) to
// the screen underneath Help, so handlers that check m.mode still see it. Any
// mode the handler switches to becomes the screen Help returns to.
func (m model) updateBehindHelp(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.mode = m.helpReturnMode
	next, cmd := m.Update(msg)
	m = next.(model)
	m.helpReturnMode = m.mode
	m.mode = modeHelp
	m.sizeHelpInput()
	m.clampHelpScroll()
	return m, cmd
}

// waitingPreviewSignal includes only state that changes the selected entry's
// preview structure. ttyIdle is deliberately excluded: it advances every
// watcher tick and would force repeated git/tmux subprocesses just to repaint
// an age label.
func waitingPreviewSignal(info waitingInfo, entry string, sessionPaths map[string]string) string {
	entry = strings.TrimSpace(entry)
	if entry == "" {
		return ""
	}
	sessionEntry := entry
	hasPaneTarget := false
	if parts := strings.SplitN(entry, "\t", 4); len(parts) >= 3 {
		sessionEntry = parts[1]
		hasPaneTarget = strings.TrimSpace(parts[2]) != ""
	}
	serverLabel, bareSession := sessionServer(sessionEntry)
	sessionEntry = qualifyWatchSession(serverLabel, bareSession)
	dir := entryDir(entry, sessionPaths)
	var signal strings.Builder
	for _, pane := range info.panes {
		paneLabel, _ := sessionServer(pane.session)
		if paneLabel != serverLabel && serverLabel != "" {
			continue
		}
		if pane.session != sessionEntry && (dir == "" || sessionPaths[pane.session] != dir) {
			continue
		}
		fmt.Fprintf(&signal, "%s\x00%s\x00%d\x00%s\x00%s\x00", pane.paneID, pane.window, pane.index, pane.cmd, pane.signal)
		fmt.Fprintf(&signal, "%s\x00%s\x00%s\x00%s\x00%s\x00", pane.state, pane.task, pane.summary, pane.conversation, pane.session)
		fmt.Fprintf(&signal, "%s\x00", pane.question)
	}
	if !hasPaneTarget && serverLabel == "" && !looksLikePath(entry) {
		if paneID := info.activePanes[sessionEntry]; paneID != "" {
			fmt.Fprintf(&signal, "active-pane\x00%s\x00", paneID)
		}

	}
	return signal.String()
}

func isSubSource(src sourceKind) bool {
	switch src {
	case srcCommands, srcLoopSessions, srcCleanup, srcFiles, srcWindows:
		return true
	default:
		return false
	}
}

// paneRowSource reports whether a source's rows are
// "label\tsession\tpane id\tdirectory".
func paneRowSource(src sourceKind) bool {
	return src == srcWindows || src == srcPanes || src == srcWaiting
}

func (m *model) enterSubSource(src sourceKind) (tea.Model, tea.Cmd) {
	if m.mode == modeList && m.src != src {
		m.pushReturnFrame()
		m.tagFilter = ""
		m.groupFilter = ""
	}
	return m.reload(src)
}

func (m *model) reload(src sourceKind) (tea.Model, tea.Cmd) {
	if !isSubSource(src) {
		m.returnStack = nil
	}
	if src == srcLoopSessions || m.src == srcLoopSessions || src == srcCleanup || m.src == srcCleanup {
		m.items = nil
		m.filtered = nil
		m.loops = nil
		m.cleanups = nil
		m.errText = ""
		m.groupFilter = ""
		m.sourceBaseItems = nil
	}
	if paneRowSource(src) != paneRowSource(m.src) {
		// Pane rows carry tab-separated fields that only pane sources cut
		// off. Drop them so no frame shows rows in the other format.
		m.items = nil
		m.filtered = nil
		m.sourceBaseItems = nil
		m.cursor, m.offset = 0, 0
	}
	if src == srcLoopSessions {
		m.loopCleanup.marked = nil
	} else {
		m.loopCleanup = loopCleanupState{}
	}
	if src == srcCleanup {
		m.cleanup.marked = nil
		m.cleanup.targets = nil
		m.cleanup.hiddenMarked = 0
		m.cleanup.hiddenEntries = nil
	} else {
		m.cleanup = cleanupState{}
	}
	m.watchSourceLoading = false
	m.watchSourceTopology = ""
	m.watchSourceRetryAfter = time.Time{}
	m.loadGeneration++
	m.tagRequest++
	m.tagsLoading = false
	m.loading = true
	m.loadFailed = false
	m.searchEdit = false
	m.input.SetValue("")
	m.src = src
	if src == srcDefault || src == srcAll {
		m.cursor, m.offset = 0, 0
	}
	m.marked = nil
	m.tagFilter = ""
	m.lastSelected = ""
	return *m, loadCmd(src, m.loadGeneration, m.currentSession, m.sessionInfo)
}

func (m model) activateSource(src sourceKind) (tea.Model, tea.Cmd) {
	if src == srcWaiting {
		return m.showWaiting()
	}
	if src == srcFiles {
		dir := m.currentPath
		if selected, ok := m.selected(); ok {
			if selectedDir := entryDir(selected, m.sessionPaths); selectedDir != "" {
				dir = selectedDir
			}
		}
		if dir == "" {
			m.errText = "no directory for files"
			return m, nil
		}
		if m.mode == modeList && m.src != srcFiles {
			m.pushReturnFrame()
			m.tagFilter = ""
			m.groupFilter = ""
		}
		m.loadGeneration++
		m.src = srcFiles
		m.fileSearchDir = dir
		m.loading = true
		m.loadFailed = false
		m.searchEdit = false
		return m, loadFilesCmd(dir, m.loadGeneration)
	}
	if src == srcCommands {
		return m.enterSubSource(srcCommands)
	}
	return m.reload(src)
}

// showWaiting swaps the list to individual panes that currently have
// waiting agents (the ^w binding advertised in the header). The list is
// built from the in-memory watcher snapshot — no external forks — so it
// reflects the most recent tick, not live state.
func (m model) showWaiting() (tea.Model, tea.Cmd) {
	m.returnStack = nil
	m.loadGeneration++
	names := waitingPaneRows(m.waiting)
	m.src = srcWaiting
	m.items = names
	m.input.SetValue("")
	m.errText = ""
	m.loading = false
	m.loadFailed = false
	m.searchEdit = false
	m.refilterFromTop()
	return m, tea.Batch(repositoryCmd(m.items, m.sessionPaths, m.loadGeneration), m.updatePreviewCmd())
}

func waitingSessionNames(info waitingInfo) []string {
	names := make([]string, 0, len(info.bySession))
	for name := range info.bySession {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Each row carries the exact pane ID, like the Panes source. The visible
// label remains searchable while Enter and snippets address the same pane.
func waitingPaneRows(info waitingInfo) []string {
	panes := append([]waitingPane(nil), info.panes...)
	sort.SliceStable(panes, func(i, j int) bool {
		priority := func(state string) int {
			switch state {
			case "approval needed", "answer needed":
				return 0
			case "turn complete", "error", "exited":
				return 1
			case "possibly stalled":
				return 2
			default:
				return 3
			}
		}
		if a, b := priority(panes[i].state), priority(panes[j].state); a != b {
			return a < b
		}
		return panes[i].ttyIdle > panes[j].ttyIdle
	})
	rows := make([]string, 0, len(panes))
	for _, p := range panes {
		// State first: narrow terminals clip the end of the row. Only the
		// all-servers "[server] " prefix precedes it, because target lookup
		// reads the server from the start of the row.
		server, session := sessionServer(p.session)
		label := fmt.Sprintf("%s %s · %s · %s · %s.%d", p.state, formatAge(p.ttyIdle), session, p.cmd, p.window, p.index)
		if server != "" {
			label = "[" + server + "] " + label
		}
		if digest := p.digest(); digest != "" {
			label += " · " + briefText(digest, 80)
		}
		rows = append(rows, label+"\t"+p.session+"\t"+p.paneID)
	}
	return rows
}

type selectionIdentity struct {
	entry   string
	server  string
	session string
	paneID  string
	hasPane bool
}

func (m model) selectionIdentityFor(entry string) (selectionIdentity, bool) {
	trimmed := strings.TrimSpace(entry)
	if trimmed == "" {
		return selectionIdentity{}, false
	}
	parts := strings.SplitN(trimmed, "\t", 4)
	if len(parts) >= 3 && paneIDRegex.MatchString(parts[2]) {
		bare, _, server := m.tmuxContextForEntry(parts[1])
		return selectionIdentity{
			entry:   trimmed,
			server:  server.cacheKey(),
			session: bare,
			paneID:  parts[2],
			hasPane: true,
		}, true
	}
	bare, _, server := m.tmuxContextForEntry(trimmed)
	return selectionIdentity{
		entry:   trimmed,
		server:  server.cacheKey(),
		session: bare,
	}, true
}

func (m model) selectedIdentity() (selectionIdentity, bool) {
	sel, ok := m.selected()
	if !ok {
		return selectionIdentity{}, false
	}
	return m.selectionIdentityFor(sel)
}

func (a selectionIdentity) matches(b selectionIdentity) bool {
	if a.entry == "" || b.entry == "" {
		return false
	}
	if a.hasPane || b.hasPane {
		return a.hasPane && b.hasPane && a.server == b.server && a.session == b.session && a.paneID == b.paneID
	}
	return a.server == b.server && a.session == b.session
}

func (m *model) restoreSelected(entry string) {
	if target, ok := m.selectionIdentityFor(entry); ok {
		m.restoreSelection(target)
	}
}

func (m *model) restoreSelection(target selectionIdentity) bool {
	if target.entry == "" {
		return false
	}
	for i, index := range m.filtered {
		candidate, ok := m.selectionIdentityFor(m.items[index])
		if ok && candidate.matches(target) {
			m.cursor = i
			m.clampScroll()
			return true
		}
	}
	m.clampScroll()
	return false
}

func (m *model) clearPendingKill() {
	if m.pendingKill != "" {
		if strings.HasPrefix(m.errText, "press ") && strings.Contains(m.errText, killAgainText) {
			m.errText = ""
		}
		m.pendingKill = ""
	}
	if m.vimLastKey == "d" {
		m.vimLastKey = ""
	}
}

// showWindows starts the window query outside the Bubble Tea update loop.
func (m model) showWindows(session string) (tea.Model, tea.Cmd) {
	return m.showWindowsOnServer(session, getTmuxServer(), "")
}

func (m model) showWindowsOnServer(session string, server tmuxServerSpec, serverLabel string) (tea.Model, tea.Cmd) {
	session = strings.TrimSpace(session)
	m.loadGeneration++
	m.loading = true
	return m, windowsCmd(session, server, serverLabel, m.loadGeneration)
}

func windowsCmd(session string, server tmuxServerSpec, serverLabel string, generation uint64) tea.Cmd {
	return func() tea.Msg {
		args := append(server.args(), "list-panes", "-s", "-t", session, "-F",
			"#{window_index}\t#{window_name}\t#{pane_active}\t#{pane_id}\t#{pane_current_command}\t#{@tmux_qs}")
		lines, err := runLines("tmux", args...)
		if err != nil || len(lines) == 0 {
			return viewErrMsg{generation: generation, err: fmt.Errorf("no windows for this session")}
		}
		type win struct {
			index    int
			name     string
			activePn string
			firstPn  string
			cmds     []string
			seen     map[string]bool
		}
		var order []int
		wins := map[int]*win{}
		for _, l := range lines {
			p := strings.Split(l, "\t")
			if len(p) < 5 {
				continue
			}
			if len(p) >= 6 && isInternalTmuxQSPane(p[5]) {
				continue
			}
			idx, _ := strconv.Atoi(p[0])
			w, ok := wins[idx]
			if !ok {
				w = &win{index: idx, name: p[1], seen: map[string]bool{}}
				wins[idx] = w
				order = append(order, idx)
			}
			if w.firstPn == "" {
				w.firstPn = p[3]
			}
			if p[2] == "1" {
				w.activePn = p[3]
			}
			if cmd := p[4]; cmd != "" && !w.seen[cmd] {
				w.seen[cmd] = true
				w.cmds = append(w.cmds, cmd)
			}
		}
		sort.Ints(order)
		var items []string
		for _, idx := range order {
			w := wins[idx]
			pane := w.activePn
			if pane == "" {
				pane = w.firstPn
			}
			display := fmt.Sprintf("%-3d %-20s [%s]", w.index, w.name, strings.Join(w.cmds, ", "))
			// display \t session \t paneID — same envelope as srcPanes so
			// choose() can reuse the pane-jump branch.
			items = append(items, fmt.Sprintf("%s\t%s\t%s", display, session, pane))
		}
		return windowsMsg{generation: generation, items: items, serverLabel: serverLabel}
	}
}

func (m model) choose() (tea.Model, tea.Cmd) {
	if m.mode == modeList {
		switch m.src {
		case srcDefault, srcAll, srcPanes, srcWindows, srcWaiting:
			if paneID := strings.TrimSpace(m.input.Value()); paneIDRegex.MatchString(paneID) {
				label := ""
				if m.src == srcWindows {
					label = m.windowsServerLabel
				}
				target, err := paneSwitchTarget(serverSpecForLabel(label), paneID)
				if err != nil {
					m.errText = err.Error()
					return m, nil
				}
				m.resultServer = label
				m.resultPaneTarget = target
				return m, tea.Quit
			}
		}
	}
	if len(m.filtered) == 0 {
		return m, nil
	}
	idx := m.filtered[m.cursor]
	if m.mode == modeTag {
		m.dropTopReturnFrame()
		m.tagFilter = strings.TrimSpace(m.items[idx])
		m.items = m.savedItems
		m.mode = modeList
		m.input.SetValue("")
		m.refilterFromTop()
		return m, nil
	}
	if m.mode == modeGroup {
		m.dropTopReturnFrame()
		m.groupFilter = strings.TrimSpace(m.items[idx])
		m.items = m.savedItems
		m.mode = modeList
		m.input.SetValue("")
		m.refilterFromTop()
		return m, nil
	}
	if m.mode == modeAgentSelect {
		selected := strings.TrimSpace(m.items[idx])
		if m.templateMode {
			m.dropTopReturnFrame()
			dir := m.agentSelectPath
			if dir != "" {
				applyTemplateByNameOn(selected, m.agentSelectTarget, dir, serverSpecForLabel(m.agentSelectServer))
			}
			m.items = m.savedItems
			m.mode = modeList
			m.agentSelectTarget = ""
			m.agentSelectServer = ""
			m.agentSelectPath = ""
			m.templateMode = false
			m.input.SetValue("")
			m.refilter()
			return m, nil
		}
		m.result = m.agentSelectTarget
		m.resultServer = m.agentSelectServer
		m.resultHintPath = m.agentSelectPath
		m.selectedAgent = selected
		m.openWithAgent = true
		return m, tea.Quit
	}
	if m.mode == modeSnippetSelect {
		if len(m.filtered) == 0 || idx < 0 {
			return m, nil
		}
		return m.sendSelectedSnippet(idx, true)
	}
	if m.mode == modeBranch {
		m.loading = true
		return m, jumpBranchCmd(m.repo, m.branches[idx])
	}
	selected := strings.TrimSpace(m.items[idx])
	if m.src == srcCommands {
		if selected == loopSessionsCommand {
			return m.enterSubSource(srcLoopSessions)
		}
		if selected == killServerCommand {
			return m.openCommandConfirm(selected, "Kill the tmux server? Every session and process in it ends.")
		}
		m.resultCommand = selected
		return m, tea.Quit
	}
	if m.src == srcWindows || m.src == srcPanes || m.src == srcWaiting {
		parts := strings.Split(m.items[idx], "\t")
		if len(parts) >= 3 {
			m.result = parts[1]
			m.resultPaneID = parts[2]
			if m.src == srcWindows {
				m.resultServer = m.windowsServerLabel
			}
			return m, tea.Quit
		}
	}
	if m.src == srcFiles {
		m.result = filepath.Join(m.fileSearchDir, selected)
		return m, tea.Quit
	}
	// Record the selection so the next TUI can bubble it up in
	// the recency-sorted list view. Only record for entries that
	// are real tmux sessions (i.e. not arbitrary paths).
	if _, ok := m.sessionPaths[selected]; ok {
		m.recentCache = loadRecent().recordTouch(selected)
		m.recentCache.save()
	}
	// In all-servers mode, entries have the form "[server] session".
	// Extract the server so the connect path can target the right
	// server. The bare session name is what we pass to connect().
	if server, bare := sessionServer(selected); server != "" {
		m.resultServer = server
		selected = bare
	}
	// If the picker entry carries a "\t<path>" hint (i.e. the session
	// had a colliding basename with another session), forward the
	// hint to connect() so it can pick the exact one. The chosen
	// name is still the user-facing session name.
	if hint, ok := m.entryHintPath[idx]; ok {
		m.resultHintPath = hint
	}
	m.result = selected
	// If there is a waiting pane for this session, save its paneID!
	// Skip this lookup for sources whose rows already carry an exact
	// paneID in their tab envelope (srcWindows, srcPanes):
	// those rows have a more precise target than "any waiting pane
	// in this session" and shouldn't be hijacked.
	if m.src != srcWindows && m.src != srcPanes && m.src != srcWaiting && m.src != srcLoopSessions && m.src != srcCleanup {
		for _, wp := range m.waiting.panes {
			if wp.session == selected {
				m.resultPaneID = wp.paneID
				break
			}
		}
	}
	return m, tea.Quit
}

func (m model) selected() (string, bool) {
	if m.mode != modeList || len(m.filtered) == 0 {
		return "", false
	}
	return strings.TrimSpace(m.items[m.filtered[m.cursor]]), true
}

func (m model) tmuxContextForEntry(entry string) (bare, label string, server tmuxServerSpec) {
	if loop, ok := m.loops[entry]; m.src == srcLoopSessions && ok {
		return loop.name, loop.label, loop.server
	}
	if c, ok := m.cleanups[entry]; m.src == srcCleanup && ok {
		return c.name, c.label, c.server
	}
	fallbackLabel := ""
	if m.src == srcWindows {
		fallbackLabel = m.windowsServerLabel
	}
	return tmuxTargetContext(entry, fallbackLabel)
}

// cfg returns the model's current resolved Config. Convenience for
// the renderer, which would otherwise have to call loadConfig() on
// every frame and pay for a mutex acquire.
func (m model) cfg() Config { return m.resolvedCfg }

// captureForUndo snapshots the named sessions (those still alive) into the
// kill-undo buffer. Call it immediately BEFORE kill-session so the layout
// is still readable.
type serverResurrectSnapshot struct {
	session ResurrectSession
	server  tmuxServerSpec
}

func (m *model) captureForUndo(names []string) error {
	var snaps []serverResurrectSnapshot
	for _, n := range names {
		bare, _, server := tmuxTargetContext(strings.TrimSpace(n), "")
		if s, ok := captureResurrectSessionOn(bare, server); ok {
			snaps = append(snaps, serverResurrectSnapshot{session: s, server: server})
		} else {
			return fmt.Errorf("cannot save undo snapshot for %s; session was not killed", n)
		}
	}
	m.killedUndo = snaps
	return nil
}

// undoKillCmd recreates the sessions captured in the undo buffer.
func undoKillCmd(snaps []serverResurrectSnapshot) tea.Cmd {
	return func() tea.Msg {
		allowed := restoreProgramSet()
		var errs []error
		for _, snapshot := range snaps {
			if err := restoreSessionDetailedOn(snapshot.session, allowed, snapshot.server); err != nil {
				errs = append(errs, fmt.Errorf("restore %s: %w", snapshot.session.Name, err))
			}
		}
		if err := errors.Join(errs...); err != nil {
			return uiErrMsg{err}
		}
		return nil
	}
}

// recordInput persists text to the input history and resets the recall
// cursor to the end (so the next Ctrl-Up starts from the newest entry).
func (m *model) recordInput(text string) {
	m.inputHistory = appendInputHistory(m.inputHistory, text)
	m.historyPos = len(m.inputHistory)
}

// recallHistory moves the recall cursor by delta (-1 = older, +1 = newer)
// and loads that entry into the input box. Moving past the newest entry
// clears the input. No-op when history is empty.
func (m *model) recallHistory(delta int) {
	if len(m.inputHistory) == 0 {
		return
	}
	pos := m.historyPos + delta
	if pos < 0 {
		pos = 0
	}
	if pos >= len(m.inputHistory) {
		// Past the newest entry: clear the input ("live" line).
		m.historyPos = len(m.inputHistory)
		m.input.SetValue("")
		m.input.CursorEnd()
		m.refilterFromTop()
		return
	}
	m.historyPos = pos
	m.input.SetValue(m.inputHistory[pos])
	m.input.CursorEnd()
	m.refilterFromTop()
}

func (m *model) move(delta int) {
	if len(m.filtered) == 0 {
		return
	}
	// Wrap around at list boundaries — pressing Up on the first row
	// wraps to the last row (which displays the current workspace/directory),
	// and pressing Down on the last row wraps to the first row.
	next := m.cursor + delta
	if next < 0 {
		next = len(m.filtered) - 1
	} else if next >= len(m.filtered) {
		next = 0
	}
	m.cursor = next
	m.clearPendingKill()
	m.clampScroll()
	m.rememberSelection()
}

// jumpToSession moves the cursor to the next/prev entry in the filtered
// list that corresponds to an *existing* tmux session. delta = +1 jumps
// down, -1 jumps up. If no other session exists in the chosen direction
// (e.g. cursor is on the only session), the cursor is left where it was.
// Uses the cached m.sessionPaths so the keystroke does not fork tmux.
func (m *model) jumpToSession(delta int) {
	if len(m.filtered) == 0 || len(m.sessionPaths) == 0 {
		return
	}
	n := len(m.filtered)
	// Walk up to n steps; skip the current cursor slot so we never
	// re-find ourselves. The first match in the chosen direction wins.
	for step := 1; step <= n; step++ {
		next := (m.cursor + delta*step + n) % n
		if next == m.cursor {
			continue
		}
		entry := strings.TrimSpace(m.items[m.filtered[next]])
		if _, ok := m.sessionPaths[entry]; ok {
			m.cursor = next
			m.clampScroll()
			return
		}
	}
}

// entryTextMemo returns a memoizing wrapper around entryText. The sort
// comparators call entryText O(n log n) times; for srcPanes/srcWindows
// that means repeated SplitN + allocation per comparison. The memo
// computes each entry's display text at most once per refilter. Not safe
// for concurrent use — only the single-threaded sequential match path and
// the (single-threaded) comparators call it.
func (m *model) entryTextMemo() func(int) string {
	cache := make(map[int]string)
	return func(i int) string {
		if s, ok := cache[i]; ok {
			return s
		}
		s := m.entryText(i)
		cache[i] = s
		return s
	}
}

func (m *model) entryText(i int) string {
	if m.mode == modeBranch {
		return m.branches[i].name
	}
	item := m.items[i]
	if m.src == srcWindows || m.src == srcPanes || m.src == srcWaiting {
		return strings.SplitN(item, "\t", 2)[0]
	}
	return item
}

// compositeEntryText is the text fed to the fuzzy engine for
// matching. For sources that carry an associated git branch
// (currently srcAll / srcDefault, which call loadAllSources and
// trigger annotateCmd), we append "  " + branch so the user's
// query can also match the branch — typing "main" then finds
// every repo on the main branch. The match indices stored in
// m.matchIdx are interpreted relative to this composite string;
// renderEntry's highlight path maps them back to either the
// rawItem or the branch segment when highlighting.
//
// When m.annots has not yet been populated (the first paint
// before annotMsg arrives, or an entry with no .git directory
// at any ancestor), the branch segment is empty and
// compositeEntryText returns just the item — matching the
// pre-existing behavior of entryText. This means the user
// sees one paint with item-only matching, then a second
// paint (driven by the existing annotMsg handler that calls
// refilter) where branch matches start showing up.
//
// Non-all sources are unaffected: srcPanes, srcWindows
// already embed the cmd in the item string and ignore the
// annots map; srcZoxide / srcConfigs / srcFind don't carry
// branch info, so there's nothing to extend.
func (m *model) compositeEntryText(i int) string {
	if m.mode == modeBranch {
		return m.branches[i].name
	}
	item := m.items[i]
	if m.src != srcAll && m.src != srcDefault {
		return item
	}
	if br, ok := m.annots[item]; ok && br != "" {
		return item + "  " + br
	}
	return item
}

// compositeEntryTextMemo is the memoizing wrapper that
// refilter's sequential path uses. Mirrors entryTextMemo; the
// only difference is that it reads from compositeEntryText so
// the fuzzy engine sees the branch-augmented text. The memo
// is keyed on the entry's raw item (the i-th call always
// produces the same item) plus m.annots, so it stays correct
// across the second refilter triggered by annotMsg.
func (m *model) compositeEntryTextMemo() func(int) string {
	var lastI = -1
	var last string
	return func(i int) string {
		if i == lastI {
			return last
		}
		lastI = i
		last = m.compositeEntryText(i)
		return last
	}
}

func (m *model) entryCount() int {
	if m.mode == modeBranch {
		return len(m.branches)
	}
	return len(m.items)
}

// refilterFromTop resets selection and viewport to the top before refiltering.
// Use it for active search/filter changes so the user starts from the best match.
func (m *model) refilterFromTop() {
	m.cursor = 0
	m.offset = 0
	m.refilter()
}

// refilter applies fzf-like subsequence matching. With an empty query
// the source order is preserved (the original workspace script runs fzf
// with --no-sort); once the user types, matches are ranked by fuzzy
// score (boundary/consecutive bonuses), with source order as the
// stable tie-break.
//
// When tagFilter is non-empty, only entries that have that tag are
// included in the filtered list.
//
// The match indices returned by fuzzyScore (positions of matched
// characters in the entry text) are stored on the model so the
// renderer can highlight them.
func (m *model) refilter() {
	query := prepareFuzzyQuery(m.input.Value())
	hasQuery := len(query.terms) > 0
	m.filtered = m.filtered[:0]
	if m.matchIdx == nil {
		m.matchIdx = make(map[int][]int)
	} else {
		clear(m.matchIdx)
	}
	if m.fuzzy == nil {
		m.fuzzy = newFuzzyEngine()
	}
	matches := m.fuzzy.scoreList(m.entryCount(), m.compositeEntryText, query)
	for i, match := range matches {
		if !match.ok {
			continue
		}
		if m.tagFilter != "" && m.mode == modeList && !slices.Contains(m.entryTags(m.items[i]), m.tagFilter) {
			continue
		}
		if m.groupFilter != "" && m.mode == modeList && entryGroup(m.items[i]) != m.groupFilter {
			continue
		}
		m.filtered = append(m.filtered, i)
		if hasQuery {
			m.matchIdx[i] = match.indices
		}
	}
	sessionOrder := m.sourceUsesSessionOrdering()
	if len(m.filtered) > 1 && (hasQuery || sessionOrder) {
		keys := m.entrySortKeys(m.filtered, query)
		slices.SortStableFunc(m.filtered, func(i, j int) int {
			a, b := keys[i], keys[j]
			if sessionOrder && a.tier != b.tier {
				return cmp.Compare(a.tier, b.tier)
			}
			if hasQuery {
				if a.basenameExact != b.basenameExact {
					if a.basenameExact {
						return -1
					}
					return 1
				}
				if a.score != b.score {
					return cmp.Compare(b.score, a.score)
				}
				if len(a.name) != len(b.name) {
					return cmp.Compare(len(a.name), len(b.name))
				}
				if a.hasZoxide != b.hasZoxide {
					if a.hasZoxide {
						return -1
					}
					return 1
				}
				if a.hasZoxide && a.zoxide != b.zoxide {
					return cmp.Compare(b.zoxide, a.zoxide)
				}
				return compareRecency(a, b)
			}
			if a.tier != 2 {
				return compareRecency(a, b)
			}
			if a.group != b.group {
				return cmp.Compare(a.group, b.group)
			}
			if a.group == groupTmuxSession {
				return compareRecency(a, b)
			}
			if a.git != b.git {
				if a.git {
					return -1
				}
				return 1
			}
			if a.hasZoxide != b.hasZoxide {
				if a.hasZoxide {
					return -1
				}
				return 1
			}
			if a.hasZoxide && a.zoxide != b.zoxide {
				return cmp.Compare(b.zoxide, a.zoxide)
			}
			if a.hasRecent != b.hasRecent {
				if a.hasRecent {
					return -1
				}
				return 1
			}
			if a.hasRecent {
				return cmp.Compare(b.recent, a.recent)
			}
			return 0
		})
	}
	m.cursor = max(0, min(m.cursor, len(m.filtered)-1))
	m.clearPendingKill()
	m.recalcInputPad()
	m.clampScroll()
	m.rememberSelection()
}

// exactBasenameMatch reports whether a single-term query exactly matches the
// final path component. Fuzzy scoring intentionally treats an exact basename
// and a longer path containing that basename as equal in many cases, so this
// explicit key keeps the directory the user named at the top of the results.
// It follows the same smart-case behavior as fuzzyScore.
func exactBasenameMatch(item, query string) bool {
	return prepareFuzzyQuery(query).exactBasename(item)
}

// A session name is only unique within its tmux server.
func (m *model) currentWorkspaceRow(entry string) bool {
	if m.mode != modeList || (m.src != srcDefault && m.src != srcAll) || m.currentSession == "" {
		return false
	}
	if allServersMode {
		label, bare := sessionServer(entry)
		server, ok := allServerEndpoint(label)
		if !ok || server.flag != "-S" || server.value != m.currentSocket {
			return false
		}
		entry = bare
	}
	return sameSessionWorkspace(entry, m.currentSession)
}

// sortTier returns the ordering tier for an entry: 0 pinned (top),
// 1 waiting agent, 2 normal, 3 current workspace when browsing without a query.
// Lower tiers sort earlier.
func (m *model) sortTier(name string, hasQuery bool) int {
	switch {
	case !hasQuery && m.currentWorkspaceRow(name):
		return 3
	case m.src == srcLoopSessions && m.loopKeepReason(m.loops[name]) == "":
		return 0
	case m.src == srcLoopSessions:
		return 1
	case m.src == srcCleanup && m.cleanupKeepReason(m.cleanups[name]) == "":
		return 0
	case m.src == srcCleanup:
		return 1
	case m.pinned[name]:
		return 0
	case m.floatWaiting && (m.src == srcDefault || m.src == srcAll) && m.isWaitingEntry(name):
		return 1
	default:
		return 2
	}
}

// sourceUsesSessionOrdering reports whether a source contains session rows
// whose order should reflect tmux activity. Files and Commands have their own
// loader-defined order and must not be reordered as workspace entries.
func (m *model) sourceUsesSessionOrdering() bool {
	return m.src != srcFiles && m.src != srcCommands && m.src != srcWaiting
}

// isWaitingEntry reports whether the entry currently has a waiting agent
// according to the latest watcher snapshot.
func (m *model) isWaitingEntry(name string) bool {
	return len(m.waiting.lookup(strings.TrimSpace(name))) > 0
}

// entryGroupKind classifies a list entry into one of the two
// user-facing sort groups that apply within the normal tier
// (sortTier == 2). Pinned, waiting, and current-session tiers
// don't use this grouping — see refilter's end-sort for the
// full decision tree.
type entryGroupKind int

const (
	// groupTmuxSession: the entry is a currently running tmux
	// session, identified by being present in m.sessionInfo. In
	// the default list these bubble to the top of the normal
	// tier, sorted by #{session_activity} (most recent first).
	groupTmuxSession entryGroupKind = iota
	// groupDirectory: anything that isn't a tmux session —
	// configured sessions, zoxide paths, in --all-servers mode
	// the synthetic "[server] name" entries that didn't resolve
	// to a running session. Sorted by zoxide score, with
	// recent.json as fallback.
	groupDirectory
)

// entryGroup returns the group that name belongs to for the
// group-sort step. It uses m.sessionInfo as the source of truth
// (populated from `tmux list-sessions`). All-servers mode entries
// have the "[server] " prefix; the bare name is extracted via
// sessionServer before lookup so the prefix doesn't fool the
// classification.
func (m *model) entryGroup(name string) entryGroupKind {
	if m.isTmuxSessionEntry(name) {
		return groupTmuxSession
	}
	return groupDirectory
}

// isTmuxSessionEntry reports whether name corresponds to a
// currently running tmux session, as far as the model knows. The
// check is m.sessionInfo lookup with the all-servers prefix
// stripped. A configured session whose path happens to match a
// running tmux session path will be classified as a tmux session
// here (and surface the session's lastActivity through the
// recencyOf path), which is the right behavior — the user is
// looking at the same workspace either way.
func (m *model) isTmuxSessionEntry(name string) bool {
	_, ok := m.sessionInfo[sessionKeyForItem(name)]
	return ok
}

func sessionKeyForItem(item string) string {
	_, rest, found := strings.Cut(item, "\t")
	if !found {
		return item
	}
	session, _, _ := strings.Cut(rest, "\t")
	return session
}

// sessionNameForItem returns the bare tmux session name represented by an
// item. Pane and window sources carry a tab envelope of
// "display\tsession\tpane"; all-server entries instead have a "[server] "
// prefix. Plain session rows pass through unchanged.
func sessionNameForItem(item string) string {
	item = sessionKeyForItem(item)
	_, session := sessionServer(item)
	return session
}

// zoxideScore returns the zoxide frecency score for name, if any.
// Returns (0, false) when the entry has no zoxide record — either
// zoxide isn't installed (m.zoxideScores is nil) or the entry is
// a configured session that was never zoxide'd. The directory
// group uses this as its primary sort key.
func (m *model) zoxideScore(name string) (float64, bool) {
	if m.zoxideScores == nil {
		return 0, false
	}
	s, ok := m.zoxideScores[name]
	return s, ok
}

// isGitEntry reports whether name corresponds to a directory that
// lives inside a git repository. The signal is sourced from
// m.annots, populated by annotateCmd's resolveBranches pass via
// branchOfDir — that helper already walks up the directory tree
// looking for a .git entry, so a non-empty branch name implies
// "yes, this is a git directory". The directory group uses this
// as the primary sub-group key: git directories outrank non-git
// directories regardless of zoxide score.
//
// Trade-off: on the first paint, before annotMsg has arrived,
// the result is always false (m.annots is empty). The annotMsg
// handler triggers a re-refilter so the final git-first ordering
// applies within a few hundred milliseconds of the picker
// opening. itemsMsg also clears m.annots on each source switch
// so stale annotations from a previous source can't bleed into
// the new list's ordering.
func (m *model) isGitEntry(name string) bool {
	return m.annots[name] != ""
}

func (m *model) listHeight() int {
	// inputPad is rendered above the prompt in popup mode, so it consumes
	// terminal rows just like the prompt, source tabs, header, and status line. Omitting
	// it makes View render past the popup's bottom edge; tmux then scrolls
	// the whole frame upward on the next redraw.
	h := m.height - 4 - m.inputPad // padding + prompt + tabs + header + error/status line
	if m.mode == modeSnippetSelect {
		h -= (snippetCategoryRowCount(m.activeSnippetCategory(), m.width) - 1) + m.snippetTargetRowCount()
	} else {
		h -= m.sourceTabRowCount() - 1
	}
	if m.mode == modeSnippetSelect && m.width < previewColumnMinWidth {
		h -= m.snippetInlinePreviewLineCount()
	}
	if h < 1 {
		h = 1
	}
	return h
}

func (m *model) listItemCapacity() int {
	h := m.listHeight() - m.detailLineCount()
	if h < 1 {
		return 1
	}
	return h
}

func (m *model) listStartRow() int {
	if m.mode == modeSnippetSelect {
		row := m.inputPad + 2 + snippetCategoryRowCount(m.activeSnippetCategory(), m.width) + m.snippetTargetRowCount()
		if m.width < previewColumnMinWidth {
			row += m.snippetInlinePreviewLineCount()
		}
		return row
	}
	return m.inputPad + 2 + m.sourceTabRowCount()
}

func (m *model) detailLineCount() int {
	if (!m.showDetail && m.src != srcWaiting) || m.width >= previewColumnMinWidth {
		return 0
	}
	detail := strings.TrimSuffix(m.detailLine(), "\n")
	if detail == "" {
		return 0
	}
	return min(len(strings.Split(detail, "\n")), max(0, m.listHeight()-1))
}

func (m *model) clampScroll() {
	if len(m.filtered) == 0 {
		// Keep the cursor: a restored last view sets it before items load.
		m.offset = 0
		return
	}
	m.cursor = max(0, min(m.cursor, len(m.filtered)-1))
	h := m.listItemCapacity()
	maxOffset := max(0, len(m.filtered)-h)
	m.offset = min(max(0, m.offset), maxOffset)
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+h {
		m.offset = m.cursor - h + 1
	}
}

// recalcInputPad keeps the prompt anchored at the top of the terminal.
//
// Centering a short popup list made its input line and entries move whenever
// the result set changed. In a terminal UI that is especially disorienting:
// a blank focused input can look as though it vanished, then reappear when
// the user types. Popup and inline modes deliberately share this stable
// top-aligned layout.
func (m *model) recalcInputPad() {
	m.inputPad = 0
}

// updatePreviewCmd schedules a preview refresh for the selected entry.
// A fresh cache hit is applied synchronously (no forks); otherwise a
// debounce tick is scheduled and the actual load only happens if the
// cursor is still on the entry when it fires.
func (m *model) updatePreviewCmd() tea.Cmd {
	if m.width < previewColumnMinWidth {
		m.previewPending = false
		m.previewRequest++
		m.previewEntry = ""
		m.previewContent = ""
		m.previewPaneEnd = 0
		return nil
	}
	sel, ok := m.selected()
	if !ok {
		m.previewPending = false
		m.previewEntry = ""
		m.previewContent = ""
		m.previewPaneEnd = 0
		m.previewOffset = 0
		return nil
	}
	// A new entry opens at its latest pane output, if it has one.
	// Refreshing the same entry keeps a manually selected scroll position.
	// A pane row relabels as its state or age changes; it is the same entry.
	prev, _ := m.selectionIdentityFor(m.previewEntry)
	cur, _ := m.selectionIdentityFor(sel)
	if m.previewEntry != sel && !(cur.hasPane && cur.matches(prev)) {
		m.previewOffset = 0
		m.previewContent = ""
		m.previewPaneEnd = 0
		m.previewFollowTail = true
		m.previewPending = true
	}
	m.previewEntry = sel
	m.previewRequest++
	if c, hit := m.previewCache[sel]; hit && time.Since(c.at) < previewTTL() && !m.previewSettling() {
		m.showCachedPreview(c)
		return nil
	}
	entry, generation, request := sel, m.loadGeneration, m.previewRequest
	return tea.Tick(previewDelay(), func(time.Time) tea.Msg {
		return previewTickMsg{generation: generation, request: request, entry: entry}
	})
}

func (m *model) showCachedPreview(c previewCacheEntry) {
	m.previewPending = false
	m.previewContent = c.content
	m.previewPaneEnd = c.paneEnd
	if m.previewFollowTail {
		m.followPreviewTail()
	}
}

// configReloadCmd returns a tea.Cmd that calls reloadConfigIfStale
// in a background goroutine and delivers the result as a
// configReloadMsg. Used by the hot-reload tick to detect edits to
// config.toml and update derived state (styles, watch options)
// without restarting the TUI.
func configReloadCmd(_ time.Time) tea.Cmd {
	return func() tea.Msg {
		cfg, mtime := reloadConfigIfStale()
		return configReloadMsg{cfg: cfg, mtime: mtime}
	}
}

// scrollPreview moves the preview pane up (delta < 0) or down
// (delta > 0) by |delta| lines. The offset is clamped to [0, maxOffset]
// where maxOffset is the number of preview content lines that don't
// fit in the visible pane. If the preview is empty or the entry
// hasn't been loaded yet, this is a no-op.
func (m *model) scrollPreview(delta int) {
	if m.width < previewColumnMinWidth {
		// No preview pane visible — nothing to scroll.
		return
	}
	content := m.previewWithSessionNote(m.previewEntry, m.previewContent)
	if content == "" {
		return
	}
	maxOffset := previewMaxOffset(content, m.previewHeight())
	next := m.previewOffset + delta
	if next < 0 {
		next = 0
	}
	if next > maxOffset {
		next = maxOffset
	}
	if next != m.previewOffset {
		m.previewFollowTail = false
	}
	m.previewOffset = next
}

// followPreviewTail places the final pane-output line at the bottom of the
// panel. Git details after the pane remain available by scrolling down.
func (m *model) followPreviewTail() {
	if m.previewPaneEnd <= 0 {
		m.previewOffset = 0
		return
	}
	content := m.previewWithSessionNote(m.previewEntry, m.previewContent)
	noteLines := strings.Count(content, "\n") - strings.Count(m.previewContent, "\n")
	m.previewOffset = min(max(0, m.previewPaneEnd+noteLines-m.previewHeight()), previewMaxOffset(content, m.previewHeight()))
}

// previewMaxOffset returns the maximum legal scroll offset for a
// preview with the given content rendered into a panel of height h.
// It's the number of "extra" content lines that don't fit in the
// visible area. A no-op return of 0 means the content already fits.
func previewMaxOffset(content string, height int) int {
	if height <= 0 {
		return 0
	}
	lines := strings.Split(content, "\n")
	total := len(lines)
	// Right column has its own width limit but height is bounded by
	// the list height shared with the left column. We just need to
	// know how many lines overflow.
	if total <= height {
		return 0
	}
	return total - height
}

func loadPreviewCmd(entry string, sessionPaths map[string]string, waitingPanes []waitingPane, generation, request uint64) tea.Cmd {
	return loadPreviewCmdOn(entry, sessionPaths, waitingPanes, generation, request, getTmuxServer())
}

func loadPreviewCmdOn(entry string, sessionPaths map[string]string, waitingPanes []waitingPane, generation, request uint64, selectedServer tmuxServerSpec, caches ...*gitPreviewCache) tea.Cmd {
	var cache *gitPreviewCache
	if len(caches) > 0 {
		cache = caches[0]
	}
	return func() tea.Msg {
		paneID := ""
		paneDir := ""
		sessionEntry := entry
		if parts := strings.SplitN(entry, "\t", 4); len(parts) >= 3 {
			sessionEntry, paneID = parts[1], parts[2]
			if len(parts) == 4 {
				paneDir = parts[3]
			}
		}
		dir := paneDir
		if dir == "" {
			dir = entryDir(sessionEntry, sessionPaths)
		}
		var lines []string
		paneEnd := 0

		// 1. Prepend waiting agent details if any (highest priority)
		var wps []waitingPane
		for _, wp := range waitingPanes {
			if (paneID != "" && wp.paneID == paneID) || (paneID == "" && (wp.session == entry || (dir != "" && sessionPaths[wp.session] == dir))) {
				wps = append(wps, wp)
			}
		}
		if len(wps) > 0 {
			lines = append(lines, "Waiting Agents:")
			for _, wp := range wps {
				age := formatAge(wp.ttyIdle)
				lines = append(lines, fmt.Sprintf("  %s %s @ %s.%d · %s (%s)", glyph("⏳", "-"), wp.cmd, wp.window, wp.index, wp.state, age))
				if wp.question != "" {
					lines = append(lines, "  Asks: "+wp.question)
				}
				if wp.task != "" {
					lines = append(lines, "  Task: "+wp.task)
				}
				if wp.summary != "" {
					lines = append(lines, "  Last reply: "+wp.summary)
				}
				if wp.conversation != "" {
					lines = append(lines, "  Conversation: "+wp.conversation)
				}
			}
			lines = append(lines, "")
		}

		// Show the tmux pane before repository details so the live terminal
		// state is the primary content of the preview.
		// If it's a tmux session, show the currently active window's
		// active pane and its last 20 lines of capture buffer. Other
		// windows / panes are intentionally omitted — the preview is
		// meant to be a quick "what's happening right now" snapshot,
		// not a full session dump.
		if !looksLikePath(sessionEntry) {
			session, server := sessionEntry, selectedServer
			if label, bare := sessionServer(sessionEntry); label != "" {
				server = serverSpecForLabel(label)
				session = bare
			}
			if paneID != "" {
				buf, err := tmuxRunOutOn(server, "capture-pane", "-p", "-t", paneID, "-S", "-30")
				if err == nil && buf != "" {
					lines = append(lines, "Pane Output:")
					for _, line := range strings.Split(strings.TrimSpace(sanitizePanePreview(buf)), "\n") {
						if strings.TrimSpace(line) != "" {
							lines = append(lines, "  "+line)
						}
					}
					paneEnd = len(lines)
				}
				lines = appendCachedGitPreview(lines, dir, loadConfig().Preview, cache)
				return previewMsg{generation: generation, request: request, entry: entry, content: strings.Join(lines, "\n"), paneEnd: paneEnd}
			}
			// The leading sentinel preserves an unset @tmux_qs field when the
			// command output is trimmed. pane_id is never empty, so it goes
			// last for the same reason: a new pane has no pane_current_path
			// until its child takes the terminal.
			format := "x#{@tmux_qs}\t#{window_index}\t#{pane_index}\t#{pane_current_command}\t#{pane_current_path}\t#{pane_id}"
			activeLine, err := tmuxRunOutOn(server, "display-message", "-p", "-t", session, format)
			parts := strings.Split(activeLine, "\t")
			// pane_id is the last field, so a tab inside the path stays in it.
			last := len(parts) - 1
			if err == nil && last >= 5 && parts[last] != "" {
				type paneInfo struct {
					windowIdx int
					paneIdx   int
					id        string
					cmd       string
					dir       string
				}
				var active *paneInfo
				if !isInternalTmuxQSPane(strings.TrimPrefix(parts[0], "x")) {
					wIdx, _ := strconv.Atoi(parts[1])
					pIdx, _ := strconv.Atoi(parts[2])
					active = &paneInfo{
						windowIdx: wIdx,
						paneIdx:   pIdx,
						id:        parts[last],
						cmd:       parts[3],
						dir:       strings.Join(parts[4:last], "\t"),
					}
				}

				if active != nil {
					// Single capture-pane call: no goroutine / mutex /
					// wait group needed.
					pBuf, bufErr := tmuxRunOutOn(server, "capture-pane", "-p", "-t", active.id, "-S", "-20")

					dirStr := active.dir
					if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(dirStr, home) {
						dirStr = "~" + strings.TrimPrefix(dirStr, home)
					}
					lines = append(lines, fmt.Sprintf("  %d.%d [%s] @ %s", active.windowIdx, active.paneIdx, active.cmd, dirStr))
					if bufErr == nil && pBuf != "" {
						for _, bl := range strings.Split(strings.TrimSpace(sanitizePanePreview(pBuf)), "\n") {
							if strings.TrimSpace(bl) != "" {
								lines = append(lines, "    │ "+bl)
							}
						}
					}
					paneEnd = len(lines)
					lines = append(lines, "")
				}
			}
		}

		lines = appendCachedGitPreview(lines, dir, loadConfig().Preview, cache)
		return previewMsg{generation: generation, request: request, entry: entry, content: strings.Join(lines, "\n"), paneEnd: paneEnd}
	}
}

func appendGitPreview(lines []string, dir string, cfg PreviewConfig) []string {
	showStatus, showLog := cfg.ShowGitStatus(), cfg.ShowGitLog()
	if dir == "" || (!showStatus && !showLog) {
		return lines
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return lines
	}

	var statusOut, logOut []string
	var statusErr, logErr error
	var wg sync.WaitGroup
	if showStatus {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statusOut, statusErr = runLines("git", "-C", dir, "status", "-s")
		}()
	}
	if showLog {
		wg.Add(1)
		go func() {
			defer wg.Done()
			logOut, logErr = runLines("git", "-C", dir, "log", "-n", "5", "--oneline")
		}()
	}
	wg.Wait()
	return renderGitPreview(lines, cfg, statusOut, statusErr, logOut, logErr)
}

func renderGitPreview(lines []string, cfg PreviewConfig, statusOut []string, statusErr error, logOut []string, logErr error) []string {
	showStatus, showLog := cfg.ShowGitStatus(), cfg.ShowGitLog()
	if showStatus {
		lines = append(lines, "Git Status:")
		if statusErr != nil {
			lines = append(lines, "  unavailable: "+statusErr.Error())
		} else if len(statusOut) > 0 {
			for i, s := range statusOut {
				if i >= 5 {
					lines = append(lines, "  ...")
					break
				}
				lines = append(lines, "  "+s)
			}
		} else {
			lines = append(lines, "  clean")
		}
		lines = append(lines, "")
	}
	if showLog {
		lines = append(lines, "Recent Commits:")
		if logErr != nil {
			lines = append(lines, "  unavailable: "+logErr.Error())
		} else {
			for _, l := range logOut {
				lines = append(lines, "  "+l)
			}
		}
		lines = append(lines, "")
	}
	return lines
}

func loadFilesCmd(dir string, generation uint64) tea.Cmd {
	return func() tea.Msg {
		files, err := findFiles(dir)
		if err != nil {
			return loadErrMsg{generation: generation, err: err}
		}
		return filesMsg{generation: generation, dir: dir, files: files}
	}
}

func sessionResources(session string) (float64, float64, []string) {
	ttys, err := tmuxRunLines("list-panes", "-s", "-t", session, "-F", "#{pane_tty}\t#{@tmux_qs}")
	if err != nil || len(ttys) == 0 {
		return 0, 0, nil
	}
	var cleanTty []string
	for _, t := range ttys {
		parts := strings.Split(t, "\t")
		if len(parts) >= 2 && isInternalTmuxQSPane(parts[1]) {
			continue
		}
		tty := strings.TrimPrefix(parts[0], "/dev/")
		if tty != "" {
			cleanTty = append(cleanTty, tty)
		}
	}
	if len(cleanTty) == 0 {
		return 0, 0, nil
	}
	psLines, err := runLines("ps", "--no-headers", "-o", "%cpu,%mem,comm", "-t", strings.Join(cleanTty, ","))
	if err != nil {
		return 0, 0, nil
	}
	var totalCPU, totalMem float64
	procsMap := make(map[string]bool)
	for _, l := range psLines {
		l = strings.TrimSpace(l)
		fields := strings.Fields(l)
		if len(fields) < 3 {
			continue
		}
		cpu, _ := strconv.ParseFloat(fields[0], 64)
		mem, _ := strconv.ParseFloat(fields[1], 64)
		comm := fields[2]
		totalCPU += cpu
		totalMem += mem
		procsMap[comm] = true
	}
	var procs []string
	for p := range procsMap {
		procs = append(procs, p)
	}
	sort.Strings(procs)
	return totalCPU, totalMem, procs
}

func currentSessionName() string {
	name, err := tmuxRunOut("display-message", "-p", "#S")
	if err != nil {
		return ""
	}
	return name
}
