package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const (
	longCJKName   = "一個非常非常長的中文工作區名稱用來測試截斷行為是否正確以及狀態欄位"
	longASCIIName = "long-session-name-that-keeps-going-and-going-past-the-edge-of-the-list"
)

var layoutWidths = []int{48, 80, 102, 120}

func newLayoutTestModel(t *testing.T, width, height int) model {
	t.Helper()
	withIsolatedEnv(t)
	resetConfigCache()
	t.Cleanup(resetConfigCache)
	m := newModel()
	m.width, m.height, m.loading = width, height, false
	m.src = srcDefault
	m.currentSession = longCJKName
	m.items = []string{"api", longCJKName, longASCIIName, "web"}
	m.sessionPaths = map[string]string{}
	m.sessionInfo = map[string]sessionInfo{}
	m.sessionMeta = map[string]sessionMeta{}
	m.annots = map[string]string{}
	for _, name := range m.items {
		m.sessionPaths[name] = "/srv/projects/" + name
		m.sessionInfo[name] = sessionInfo{path: "/srv/projects/" + name, windows: 2, panes: 3}
		m.sessionMeta[name] = sessionMeta{created: time.Now().Add(-3 * time.Hour)}
		m.annots[name] = "topic"
	}
	m.waiting = waitingInfo{totalWaiting: 1, bySession: map[string][]procCount{longCJKName: {{name: "claude", count: 1}}}}
	m.refilter()
	return m
}

func resizeTo(t *testing.T, m model, width, height int) model {
	t.Helper()
	next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return next.(model)
}

func clickAt(m model, x, y int) (model, tea.Cmd) {
	next, cmd := m.handleMouse(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	return next.(model), cmd
}

// requireClicksMatchText finds each label in the rendered text and clicks its
// first and last column, and the columns just outside it.
func requireClicksMatchText(t *testing.T, m model) {
	t.Helper()
	lines := strings.Split(stripANSIForPTY(m.View()), "\n")
	for _, item := range m.sourceTabLayout() {
		row := m.inputPad + 1 + item.row
		column := item.x
		if got := lines[row][column : column+len(item.text)]; got != item.text {
			t.Fatalf("width %d: tab text at (%d,%d) = %q, want %q", m.width, column, row, got, item.text)
		}
		for _, x := range []int{column, column + len(item.text) - 1} {
			if src, ok := m.sourceTabAtPosition(x, item.row); !ok || src != item.tab.src {
				t.Fatalf("width %d: tab %q not hit at column %d", m.width, item.text, x)
			}
		}
	}

	header := lines[m.listStartRow()-1]
	for _, button := range []string{readOnlyButton, actionsButton} {
		column := strings.Index(header, button)
		if column < 0 {
			for x := range m.width {
				if m.headerButtonAt(x) == button {
					t.Fatalf("width %d: hidden %s still clickable at %d", m.width, button, x)
				}
			}
			continue
		}
		end := column + len(button)
		if m.headerButtonAt(column) != button || m.headerButtonAt(end-1) != button ||
			m.headerButtonAt(column-1) == button || m.headerButtonAt(end) == button {
			t.Fatalf("width %d: %s click area differs from its text", m.width, button)
		}
	}

	for position, idx := range m.filtered {
		prefix := string([]rune(m.items[idx])[:3])
		row := slices.IndexFunc(lines[m.listStartRow():], func(line string) bool {
			return strings.HasPrefix(strings.TrimLeft(line, "> "), prefix) || strings.Contains(line, "[current] "+prefix)
		})
		if row < 0 {
			t.Fatalf("width %d: row %q not rendered", m.width, prefix)
		}
		if got, _ := clickAt(m, 3, m.listStartRow()+row); got.cursor != position {
			t.Fatalf("width %d: click on %q selected %d, want %d", m.width, prefix, got.cursor, position)
		}
	}
}

func TestMainLayoutFitsAndClicksMatchText(t *testing.T) {
	for _, width := range layoutWidths {
		for _, height := range []int{12, 30} {
			m := newLayoutTestModel(t, width, height)
			view := requireViewFits(t, m)
			for _, want := range []string{"[Read-only] [Actions]  Current: 一個", "1/4 · 4 total", "Enter connect", "[current] 一"} {
				if !strings.Contains(view, want) {
					t.Fatalf("%dx%d missing %q:\n%s", width, height, want, view)
				}
			}
			requireClicksMatchText(t, m)
		}
	}
}

func TestMainLayoutLiveResize(t *testing.T) {
	m := newLayoutTestModel(t, 120, 12)
	m.move(2)
	want, _ := m.selected()
	for _, width := range []int{48, 102, 80, 79, 120, 48, 80} {
		m = resizeTo(t, m, width, 12)
		requireViewFits(t, m)
		requireClicksMatchText(t, m)
		if got, _ := m.selected(); got != want {
			t.Fatalf("resize to %d moved the selection to %q", width, got)
		}
	}
}

func TestResizeToWideLoadsPreview(t *testing.T) {
	m := newLayoutTestModel(t, 48, 12)
	next, cmd := m.Update(tea.WindowSizeMsg{Width: 102, Height: 12})
	if got := next.(model); got.previewEntry != "api" || cmd == nil {
		t.Fatalf("preview entry = %q, cmd nil = %v", got.previewEntry, cmd == nil)
	}
}

func TestLongNamesKeepAgeWithoutWaitingState(t *testing.T) {
	for _, width := range layoutWidths {
		m := newLayoutTestModel(t, width, 12)
		for _, idx := range m.filtered {
			row := stripANSIForPTY(m.renderEntry(idx, false))
			if lipgloss.Width(row) != m.listWidth() || !strings.HasSuffix(row, " 3h") {
				t.Fatalf("width %d: row = %q (%d columns)", width, row, lipgloss.Width(row))
			}
			if strings.Contains(row, "waiting") {
				t.Fatalf("width %d: waiting state in %q", width, row)
			}
		}
	}
}

func TestWorkspaceRowsShowBranchAlongsidePreview(t *testing.T) {
	split := func(m model) (left, right string) {
		for _, line := range strings.Split(requireViewFits(t, m), "\n")[m.listStartRow():] {
			if l, r, ok := strings.Cut(line, " │ "); ok {
				left, right = left+l+"\n", right+r+"\n"
			}
		}
		return left, right
	}
	for _, width := range layoutWidths[1:] {
		m := newLayoutTestModel(t, width, 12)
		m.dirty = map[string]bool{"api": true}
		m.previewEntry, m.previewContent = "api", "pane text"
		left, right := split(m)
		for _, detail := range []string{"Path: /srv/projects/api", "Branch: topic*", "Windows: 2", "Panes: 3", "pane text"} {
			if !strings.Contains(right, detail) {
				t.Fatalf("width %d: right column missing %q:\n%s", width, detail, right)
			}
		}
		// A wide list aligns the branch in its own column.
		rows := strings.Join(strings.Fields(left), " ")
		if !strings.Contains(rows, "api topic*") || !strings.Contains(rows, "web topic") || strings.Contains(rows, "2w 3p") {
			t.Fatalf("width %d: unexpected workspace rows:\n%s", width, left)
		}
		// A branch that explains the match stays visible in the row.
		m.input.SetValue("topic")
		m.refilter()
		if left, _ = split(m); !strings.Contains(left, "topic") {
			t.Fatalf("width %d: matching branch not shown:\n%s", width, left)
		}
	}
	m := newLayoutTestModel(t, 48, 12)
	if view := requireViewFits(t, m); !strings.Contains(view, "api topic 2w 3p") || strings.Contains(view, "│") {
		t.Fatalf("narrow layout should be one column:\n%s", view)
	}
}

func TestLongBranchKeepsDirtyMarkAndAge(t *testing.T) {
	for _, width := range layoutWidths {
		m := newLayoutTestModel(t, width, 12)
		m.src = srcAll
		m.annots[longASCIIName] = "fix/" + longCJKName
		m.dirty = map[string]bool{longASCIIName: true}
		row := stripANSIForPTY(m.renderEntry(2, false))
		if !strings.Contains(row, " fix/") || !strings.Contains(row, "…*") || !strings.HasSuffix(row, " 3h") || lipgloss.Width(row) != m.listWidth() {
			t.Fatalf("width %d: unexpected row %q", width, row)
		}
	}
}

func TestPreviewScrollStaysBelowFacts(t *testing.T) {
	m := newLayoutTestModel(t, 102, 12)
	lines := make([]string, 30)
	for i := range lines {
		lines[i] = "row"
	}
	lines[29] = "last output"
	m.previewEntry, m.previewContent, m.previewPaneEnd = "api", strings.Join(append(lines, "git details"), "\n"), 30
	m.followPreviewTail()
	if view := requireViewFits(t, m); !strings.Contains(view, "last output") || !strings.Contains(view, "Path: ") {
		t.Fatalf("latest output hidden:\n%s", view)
	}
	m.scrollPreview(1000)
	if want := 31 - m.previewHeight(); m.previewOffset != want {
		t.Fatalf("offset = %d, want %d", m.previewOffset, want)
	}
}

func TestClickOnPreviewColumnKeepsSelection(t *testing.T) {
	m := newLayoutTestModel(t, 102, 12)
	if got, _ := clickAt(m, m.listWidth()+5, m.listStartRow()+2); got.cursor != 0 {
		t.Fatalf("preview click selected row %d", got.cursor)
	}
}

func TestHeaderAndHintsPerSource(t *testing.T) {
	paneRow := "api:0.0 [zsh] /srv\tapi\t%1\t/srv"
	for _, tc := range []struct {
		src      sourceKind
		item     string
		readOnly bool
		want     []string
		reject   []string
	}{
		{srcDefault, "api", true, []string{"^s snippets", "Space current snippets", "^d kill"}, []string{"^a all", "^t tmux"}},
		{srcPanes, paneRow, true, []string{"Space snippets", "Enter open pane", "Tab sessions"}, []string{"^s snippets"}},
		{srcPanes, paneRow, true, []string{"Space snippets"}, []string{"^s snippets"}},
		{srcCommands, "Tmux: Detach Client", false, []string{"Enter run"}, []string{"snippets", "^d kill"}},
		{srcFiles, "main.go", false, []string{"Enter open"}, []string{"snippets", "^d kill"}},
		{srcSSH, "ssh host", false, []string{"Enter connect", "SSH"}, []string{"snippets", "^d kill"}},
		{srcConfigs, "configured", false, []string{"Enter connect"}, []string{"snippets", "^d kill"}},
		{srcCleanup, "api", false, []string{"[Mark]", "Space mark", "^d clean"}, []string{"snippets", actionsButton}},
		{srcLoopSessions, "api", false, []string{"[Mark]", "Space mark", "^d clean"}, []string{"snippets", actionsButton}},
	} {
		t.Run(sourceDisplayName(tc.src), func(t *testing.T) {
			for _, width := range append([]int{200}, layoutWidths...) {
				m := newLayoutTestModel(t, width, 12)
				m.src, m.items, m.waiting = tc.src, []string{tc.item}, waitingInfo{}
				m.refilter()
				view := requireViewFits(t, m)
				if strings.Contains(view, readOnlyButton) != tc.readOnly {
					t.Fatalf("width %d: Read-only shown = %v:\n%s", width, !tc.readOnly, view)
				}
				for _, hint := range tc.reject {
					if strings.Contains(view, hint) {
						t.Fatalf("width %d: unavailable or repeated %q:\n%s", width, hint, view)
					}
				}
				if width == 200 {
					for _, hint := range tc.want {
						if !strings.Contains(view, hint) {
							t.Fatalf("missing %q:\n%s", hint, view)
						}
					}
				}
			}
		})
	}
}

func TestCommandsHeaderClickOpensActionsNotReadOnly(t *testing.T) {
	m := newLayoutTestModel(t, 48, 12)
	m.src, m.items = srcCommands, []string{"Tmux: Detach Client"}
	m.refilter()
	got, _ := clickAt(m, 2, m.listStartRow()-1)
	if got.mode != modeActions || got.resultReadOnly || got.errText != "" {
		t.Fatalf("mode=%v readOnly=%v err=%q", got.mode, got.resultReadOnly, got.errText)
	}
}

func TestHintsFollowConfiguredKeys(t *testing.T) {
	m := newLayoutTestModel(t, 200, 12)
	m.resolvedCfg.Keybindings = map[string][]string{"snippets": {"alt+s"}}
	m.keymap = buildKeymap(m.resolvedCfg)
	if hints := m.keyHints(); !slices.Contains(hints, "Alt-s snippets") || slices.Contains(hints, "^s snippets") {
		t.Fatalf("hints = %q", hints)
	}
}

func TestTransientModesShowOnlyTheirOwnKeys(t *testing.T) {
	for mode, want := range map[uiMode]string{modeBranch: "Git branches", modeTag: "Filter by tag", modeGroup: "Filter by group", modeAgentSelect: "Select AI Agent"} {
		m := newLayoutTestModel(t, 48, 12)
		m.mode = mode
		if mode == modeBranch {
			m.branches = []branchEntry{{name: "main"}}
		}
		m.refilter()
		view := requireViewFits(t, m)
		if !strings.Contains(view, want) || !strings.Contains(view, "Esc back") || strings.Contains(view, "snippets") || strings.Contains(view, actionsButton) {
			t.Fatalf("mode %v:\n%s", mode, view)
		}
	}
}

func TestSnippetKeysVisibleAt48(t *testing.T) {
	m := newLayoutTestModel(t, 48, 12)
	m.mode = modeSnippetSelect
	m.snippetTarget = paneTarget{session: longCJKName, command: "claude"}
	m.snippetState = snippetStateAgentApproval
	m.items = []string{"Continue"}
	m.snippetChoices = []SnippetConfig{{Name: "Continue"}}
	m.refilter()
	view := requireViewFits(t, m)
	for _, want := range []string{"Snippets → 一", "[claude · approval]", "Enter send/close", "Space send"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q:\n%s", want, view)
		}
	}
}

func TestStatusShowsPositionMatchesAndTotal(t *testing.T) {
	m := newLayoutTestModel(t, 48, 12)
	m.input.SetValue("a")
	m.refilter()
	matches := len(m.filtered)
	if matches < 2 || matches == len(m.items) {
		t.Fatalf("test needs a partial match, got %d", matches)
	}
	m.move(1)
	if got, want := m.positionLabel(), "2/"+string(rune('0'+matches))+" · 4 total"; got != want {
		t.Fatalf("position = %q, want %q", got, want)
	}
}

func TestStatusStatesShareIcons(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*model)
		want  string
	}{
		{"success", func(m *model) { m.copyConfirm = "/srv" }, "✓ copied /srv"},
		{"warning", func(m *model) { m.pendingKill, m.errText = "api", "press Ctrl-d again to kill api" }, "⚠ press Ctrl-d again to kill api"},
		{"error", func(m *model) { m.errText = "first line\nsecond line" }, "✗ first line second line"},
		{"loading", func(m *model) { m.loading = true }, "… Loading"},
		{"cleanup done", func(m *model) { m.src, m.cleanup.result = srcCleanup, "Removed 1" }, "✓ Removed 1"},
		{"cleanup failed", func(m *model) { m.src, m.cleanup.result, m.cleanup.failed = srcCleanup, "Failed 1", true }, "⚠ Failed 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newLayoutTestModel(t, 48, 12)
			tc.setup(&m)
			lines := strings.Split(requireViewFits(t, m), "\n")
			if last := lines[len(lines)-1]; !strings.HasPrefix(last, tc.want) {
				t.Fatalf("status = %q, want prefix %q", last, tc.want)
			}
		})
	}
}

func TestEmptySearchOffersClearAndCreate(t *testing.T) {
	for _, width := range layoutWidths {
		m := newLayoutTestModel(t, width, 12)
		m.input.SetValue("zzzz")
		m.refilter()
		view := requireViewFits(t, m)
		for _, want := range []string{"No matches", "Ctrl-u: clear search", "Alt-m: create workspace", "0 matches · 4 total"} {
			if !strings.Contains(view, want) {
				t.Fatalf("width %d missing %q:\n%s", width, want, view)
			}
		}
		// Both advertised keys work from this state.
		create, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}, Alt: true})
		if create.(model).mode != modeActionInput {
			t.Fatalf("Alt-m mode = %v", create.(model).mode)
		}
		cleared, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
		if got := cleared.(model); got.input.Value() != "" || len(got.filtered) != 4 {
			t.Fatalf("Ctrl-u left %q with %d rows", got.input.Value(), len(got.filtered))
		}
		m.searchEdit = true
		if view = requireViewFits(t, m); !strings.Contains(view, "Esc, then Alt-m: create workspace") || !strings.Contains(view, "Esc exit search") {
			t.Fatalf("search-edit view:\n%s", view)
		}
	}
	m := newLayoutTestModel(t, 48, 12)
	next, _ := m.Update(loadErrMsg{generation: m.loadGeneration, err: errors.New("no server")})
	if view := requireViewFits(t, next.(model)); strings.Contains(view, "create workspace") {
		t.Fatalf("load failure looks like an empty list:\n%s", view)
	}
}

func TestWheelOverPreviewScrollsPreviewNotList(t *testing.T) {
	m := newLayoutTestModel(t, 102, 12)
	lines := make([]string, 40)
	for i := range lines {
		lines[i] = "row"
	}
	m.previewEntry, m.previewContent = "api", strings.Join(lines, "\n")
	wheel := func(m model, x int, button tea.MouseButton) model {
		next, _ := m.handleMouse(tea.MouseMsg{X: x, Y: m.listStartRow() + 2, Button: button, Action: tea.MouseActionPress})
		return next.(model)
	}
	over := m.listWidth() + 5
	down := wheel(m, over, tea.MouseButtonWheelDown)
	if down.cursor != m.cursor || down.previewOffset != previewWheelLines {
		t.Fatalf("wheel over preview: cursor %d→%d, offset %d", m.cursor, down.cursor, down.previewOffset)
	}
	if up := wheel(down, over, tea.MouseButtonWheelUp); up.cursor != m.cursor || up.previewOffset != 0 {
		t.Fatalf("wheel up over preview: cursor %d, offset %d", up.cursor, up.previewOffset)
	}
	// Over the list the wheel still moves the cursor and leaves the preview alone.
	if list := wheel(m, 4, tea.MouseButtonWheelDown); list.cursor != m.cursor+1 || list.previewOffset != 0 {
		t.Fatalf("wheel over list: cursor %d, offset %d", list.cursor, list.previewOffset)
	}
}

// A controller sends only Enter, Space, Esc and Tab. Those hints come first, so
// a narrow status line keeps them and drops the keyboard-only keys instead.
func TestControllerHintsComeFirst(t *testing.T) {
	m := newLayoutTestModel(t, 200, 12)
	hints := slices.DeleteFunc(m.keyHints(), func(hint string) bool { return hint == "" })
	want := []string{"Enter connect", "Space current snippets", "Tab panes"}
	if len(hints) < len(want) || !slices.Equal(hints[:len(want)], want) {
		t.Fatalf("hints = %q, want them to start with %q", hints, want)
	}
	for _, later := range []string{"? help", "^s snippets", "Alt-/ search", "^d kill"} {
		if at := slices.Index(hints, later); at < len(want) {
			t.Fatalf("%q at %d in %q, want it after the controller keys", later, at, hints)
		}
	}

	// A side source adds Esc, still ahead of the keyboard-only keys.
	m.src, m.items = srcPanes, []string{"api:0.0 [zsh] /srv\tapi\t%1\t/srv"}
	m.refilter()
	hints = slices.DeleteFunc(m.keyHints(), func(hint string) bool { return hint == "" })
	if want := []string{"Enter open pane", "Space snippets", "Esc back", "Tab sessions"}; len(hints) < len(want) || !slices.Equal(hints[:len(want)], want) {
		t.Fatalf("tmux hints = %q, want them to start with %q", hints, want)
	}

	// The snippet picker names Tab next to the keys that send.
	m.mode = modeSnippetSelect
	if hints := m.keyHints(); !slices.Equal(hints[:4], []string{"Enter send/close", "Space send", "Esc back", "Tab category"}) {
		t.Fatalf("snippet hints = %q", hints)
	}
}

func TestLayoutTableRowAlignsColumns(t *testing.T) {
	cols := tableColumns{cells: [4]int{12, 8}}
	rows := []string{
		layoutTableRow("  foo", "main", "*", []string{"work/foo"}, nil, "1m", 50, cols),
		layoutTableRow("  bar-baz", "", "", []string{"[tag]"}, nil, "22h", 50, cols),
		layoutTableRow("  plain", "", "", nil, nil, "", 50, cols),
	}
	want := []string{
		"  foo         main*     work/foo                1m",
		"  bar-baz               [tag]                  22h",
		"  plain",
	}
	for i, row := range rows {
		if row != want[i] {
			t.Errorf("row %d = %q, want %q", i, row, want[i])
		}
	}
}

func TestLayoutTableRowLongNamePushesItsOwnRow(t *testing.T) {
	cols := tableColumns{cells: [4]int{8, 6}}
	got := layoutTableRow("  ~/a/very/long/path", "main", "", []string{"x/y"}, nil, "3m", 40, cols)
	if want := "  ~/a/very/long/path  main  x/y       3m"; got != want {
		t.Errorf("row = %q, want %q", got, want)
	}
	// A row without room drops the cells that do not fit; the tail stays.
	got = layoutTableRow("  ~/a/very/long/path", "feature", "", []string{"parent/dir"}, nil, "3m", 26, cols)
	if want := "  ~/a/very/long/path    3m"; got != want {
		t.Errorf("tight row = %q, want %q", got, want)
	}
}

func TestTableColumnsOnlyForWideLists(t *testing.T) {
	m := newModel()
	m.items = []string{"foo", "a-much-longer-name"}
	m.filtered = []int{0, 1}
	m.annots = map[string]string{"foo": "main"}
	m.dirty = map[string]bool{"foo": true}
	m.width = 70 // single column, 70 wide
	if got, want := m.tableLayout().other, (tableColumns{cells: [4]int{20, 5}}); got != want {
		t.Errorf("wide list columns = %+v, want %+v", got, want)
	}
	if row := m.renderEntry(0, false); !strings.HasPrefix(row, "  foo                 main*") {
		t.Errorf("wide list row = %q, want aligned branch", row)
	}
	for _, width := range []int{50, 100} { // narrow terminal; list beside the preview
		m.width = width
		if got := m.tableLayout(); got != (tableLayout{}) {
			t.Errorf("width %d: columns = %+v, want compact layout", width, got)
		}
		if row := m.renderEntry(0, false); !strings.HasPrefix(row, "  foo main*") {
			t.Errorf("width %d: row = %q, want compact layout", width, row)
		}
	}
}

func TestRowCellSpans(t *testing.T) {
	cells := func(src sourceKind, text string) []string {
		spans, _ := rowCellSpans(src, text)
		var out []string
		for _, span := range spans {
			out = append(out, text[span[0]:span[1]])
		}
		return out
	}
	for _, tc := range []struct {
		src  sourceKind
		text string
		want []string
	}{
		{srcPanes, "api:1.0 [claude] 「fix [bug] 「now」」", []string{"api:1.0", "claude", "fix [bug] 「now」"}},
		{srcPanes, "my app:2.1 [nu]", []string{"my app:2.1", "nu"}},
		{srcPanes, "unexpected text", nil},
		{srcWaiting, "turn complete <10m · api · claude · @1.0 · done · really", []string{"turn complete <10m", "api", "claude", "@1.0", "done · really"}},
		{srcWaiting, "[srv] possibly stalled 1h · web · codex · @5.1", []string{"[srv] possibly stalled 1h", "web", "codex", "@5.1"}},
		{srcWaiting, "no separators", nil},
		{srcDefault, "api:1.0 [claude]", nil},
	} {
		if got := cells(tc.src, tc.text); !slices.Equal(got, tc.want) {
			t.Errorf("rowCellSpans(%v, %q) = %q, want %q", tc.src, tc.text, got, tc.want)
		}
	}
}

func TestPaneRowsBecomeColumnsInWideList(t *testing.T) {
	m := newModel()
	m.src = srcPanes
	m.items = []string{
		"api:1.0 [claude] 「review」\tapi\t%1\t/srv/api",
		"frontend:2.1 [nu]\tfrontend\t%2\t/srv/frontend",
	}
	m.filtered = []int{0, 1}
	m.width = 70
	want := []string{"> api:1.0       claude  review", "  frontend:2.1  nu"}
	for i := range m.items {
		if row := stripANSIForPTY(m.renderEntry(i, i == 0)); row != want[i] {
			t.Errorf("wide row %d = %q, want %q", i, row, want[i])
		}
	}
	m.width = 50
	if row := stripANSIForPTY(m.renderEntry(0, false)); row != "  api:1.0 [claude] 「review」" {
		t.Errorf("narrow row = %q, want the compact text", row)
	}
}

func TestRunningSessionsAndDirectoriesAlignApart(t *testing.T) {
	m := newModel()
	m.items = []string{"api", "~/src/a-rather-long-directory"}
	m.filtered = []int{0, 1}
	m.sessionInfo = map[string]sessionInfo{"api": {path: "/srv/api"}}
	m.annots = map[string]string{"api": "main", "~/src/a-rather-long-directory": "dev"}
	m.width = 70
	if row := stripANSIForPTY(m.renderEntry(0, false)); !strings.HasPrefix(row, "  api  main") {
		t.Errorf("session row = %q, want its own narrow name column", row)
	}
	if row := stripANSIForPTY(m.renderEntry(1, false)); !strings.HasPrefix(row, "  ~/src/a-rather-long-directory  dev") {
		t.Errorf("directory row = %q", row)
	}
	// A search ranks both kinds together, so they share the columns.
	m.input.SetValue("a")
	if row := stripANSIForPTY(m.renderEntry(0, false)); !strings.HasPrefix(row, "  api                         main") {
		t.Errorf("session row while searching = %q, want the shared name column", row)
	}
}

func TestPathParentLen(t *testing.T) {
	for name, want := range map[string]int{
		"~/nfs/github/pilot": len("~/nfs/github/"),
		"/srv/api/":          len("/srv/"),
		"/srv":               1,
		"/":                  0,
		"api":                0,
		"work/api":           0,
	} {
		if got := pathParentLen(name); got != want {
			t.Errorf("pathParentLen(%q) = %d, want %d", name, got, want)
		}
	}
}
