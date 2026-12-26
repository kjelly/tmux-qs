package main

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func newSearchEditTestModel() model {
	m := newModel()
	m.mode = modeList
	m.src = srcAll
	m.width = 120
	m.height = 24
	m.currentSession = "curr"
	m.items = []string{
		"Agent-Main",
		"agent-main",
		"agent-dev",
		"other-main",
		"docs/readme",
	}
	m.sessionPaths = map[string]string{
		"Agent-Main": "/work/Agent-Main",
		"agent-main": "/work/agent-main",
		"agent-dev":  "/work/agent-dev",
		"other-main": "/work/other-main",
	}
	m.refilterFromTop()
	return m
}

func sendKey(m model, msg tea.Msg) (model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(model), cmd
}

func typeRune(m model, r rune) model {
	next, _ := sendKey(m, tea.KeyPressMsg{Code: r, Text: string(r)})
	return next
}

func typeText(m model, s string) model {
	for _, r := range s {
		if r == ' ' {
			m, _ = sendKey(m, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
			continue
		}
		m = typeRune(m, r)
	}
	return m
}

func enterSearchEdit(m model) model {
	next, _ := sendKey(m, tea.KeyPressMsg{Code: '/', Mod: tea.ModAlt})
	return next
}

func filteredItems(m model) []string {
	out := make([]string, 0, len(m.filtered))
	for _, idx := range m.filtered {
		out = append(out, m.items[idx])
	}
	return out
}

func TestSearchEditDiscoverabilityAndDefaultSpacePreserved(t *testing.T) {
	m := newSearchEditTestModel()

	view := m.View().Content
	if !strings.Contains(view, "Alt-/ search") {
		t.Fatalf("expected default header to advertise 'Alt-/ search', got:\n%s", view)
	}
	if strings.Contains(view, "-- SEARCH --") {
		t.Fatalf("default mode should not show -- SEARCH -- indicator:\n%s", view)
	}

	// Default Space still attempts to open the snippet picker (not inserting space).
	afterSpace, _ := sendKey(m, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if afterSpace.input.Value() != "" {
		t.Fatalf("default Space leaked into input: %q", afterSpace.input.Value())
	}

	// Ctrl-Space toggles detail panel outside search-edit mode.
	afterDetail, _ := sendKey(m, tea.KeyPressMsg{Code: tea.KeySpace, Mod: tea.ModCtrl})
	if !afterDetail.showDetail {
		t.Fatal("expected Ctrl-Space to toggle showDetail on in default mode")
	}

	// Default Space in cleanup and loop views still toggles marks.
	cm := newSearchEditTestModel()
	cm.src = srcCleanup
	cm.cleanups = map[string]cleanupSession{"Agent-Main": {id: "$1", name: "Agent-Main"}}
	cm.items = []string{"Agent-Main"}
	cm.refilterFromTop()
	cm, _ = sendKey(cm, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if !cm.cleanup.marked["Agent-Main"] {
		t.Fatal("expected Space in srcCleanup to mark the selected row")
	}

	lm := newSearchEditTestModel()
	lm.src = srcLoopSessions
	lm.loops = map[string]loopSession{"Agent-Main": {id: "$1", name: "Agent-Main"}}
	lm.items = []string{"Agent-Main"}
	lm.refilterFromTop()
	lm, _ = sendKey(lm, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if !lm.loopCleanup.marked["Agent-Main"] {
		t.Fatal("expected Space in srcLoopSessions to mark the selected row")
	}

	// Typing a leading '/' (e.g. "/continue") in default mode must stay literal.
	lit := newSearchEditTestModel()
	lit = typeText(lit, "/continue")
	if lit.searchEdit || lit.input.Value() != "/continue" {
		t.Fatalf("leading '/' in default mode: searchEdit=%v input=%q, want false and %q", lit.searchEdit, lit.input.Value(), "/continue")
	}

	// Enter search-edit mode via Alt-/ and verify indicator & hints.
	m = enterSearchEdit(m)
	if !m.searchEdit {
		t.Fatal("expected Alt-/ to enter searchEdit mode")
	}
	if m.input.Value() != "" {
		t.Fatalf("entering searchEdit via Alt-/ should not insert '/', got %q", m.input.Value())
	}
	searchView := m.View().Content
	if !strings.Contains(searchView, "-- SEARCH --") {
		t.Fatalf("expected '-- SEARCH --' in searchEdit view, got:\n%s", searchView)
	}
	if !strings.Contains(searchView, "Space inserts space") || !strings.Contains(searchView, "Esc exit search") {
		t.Fatalf("expected searchEdit header hints, got:\n%s", searchView)
	}

	// Ctrl-Space still toggles detail panel inside search-edit mode without inserting text.
	m, _ = sendKey(m, tea.KeyPressMsg{Code: tea.KeySpace, Mod: tea.ModCtrl})
	if !m.showDetail {
		t.Fatal("expected Ctrl-Space to toggle showDetail inside searchEdit mode")
	}
	if m.input.Value() != "" {
		t.Fatalf("Ctrl-Space should not alter search input, got %q", m.input.Value())
	}
}

func TestSearchEditMultiWordAndSmartCase(t *testing.T) {
	m := newSearchEditTestModel()
	m = enterSearchEdit(m)
	m = typeText(m, "agent main")
	if m.input.Value() != "agent main" {
		t.Fatalf("input = %q, want %q", m.input.Value(), "agent main")
	}
	got := filteredItems(m)
	slices.Sort(got)
	want := []string{"Agent-Main", "agent-main"}
	if !slices.Equal(got, want) {
		t.Fatalf("multi-word AND filtered = %v, want %v", got, want)
	}

	// Also verify KeySpace carrying an explicit ' ' rune inserts cleanly.
	m2 := newSearchEditTestModel()
	m2 = enterSearchEdit(m2)
	m2 = typeRune(m2, 'a')
	m2, _ = sendKey(m2, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	m2 = typeRune(m2, 'm')
	if m2.input.Value() != "a m" {
		t.Fatalf("KeySpace with rune input = %q, want %q", m2.input.Value(), "a m")
	}

	// Smart case: uppercase term makes only that term case-sensitive.
	m3 := newSearchEditTestModel()
	m3 = enterSearchEdit(m3)
	m3 = typeText(m3, "Agent main")
	got3 := filteredItems(m3)
	want3 := []string{"Agent-Main"}
	if !slices.Equal(got3, want3) {
		t.Fatalf("smart-case filtered = %v, want %v", got3, want3)
	}
}

func TestSearchEditAltSlashAndCtrlSlashKeepExistingInput(t *testing.T) {
	for _, enterKey := range []tea.KeyPressMsg{
		{Code: '/', Mod: tea.ModAlt},
		{Code: '_', Mod: tea.ModCtrl},
	} {
		m := newSearchEditTestModel()
		m = typeText(m, "agent")
		m, _ = sendKey(m, enterKey)
		if !m.searchEdit {
			t.Fatalf("key %v did not enter searchEdit", enterKey)
		}
		if m.input.Value() != "agent" {
			t.Fatalf("key %v cleared input: %q", enterKey, m.input.Value())
		}
		m = typeText(m, " main")
		if m.input.Value() != "agent main" {
			t.Fatalf("after typing space+main: got %q, want %q", m.input.Value(), "agent main")
		}
		got := filteredItems(m)
		slices.Sort(got)
		if !slices.Equal(got, []string{"Agent-Main", "agent-main"}) {
			t.Fatalf("filtered = %v, want [Agent-Main agent-main]", got)
		}
	}
}

func TestSearchEditVimNormalEntries(t *testing.T) {
	// '/' in vimNormal clears input, switches to vimInsert + searchEdit, and accepts spaces.
	m := newSearchEditTestModel()
	m.vimEnabled = true
	m.vimMode = vimNormal
	m.input.SetValue("old")
	m, _ = sendKey(m, tea.KeyPressMsg{Code: '/', Text: "/"})
	if m.vimMode != vimInsert || !m.searchEdit || m.input.Value() != "" {
		t.Fatalf("after vimNormal '/': vimMode=%v searchEdit=%v input=%q", m.vimMode, m.searchEdit, m.input.Value())
	}
	m = typeText(m, "agent main")
	if m.input.Value() != "agent main" {
		t.Fatalf("after vimNormal '/' + typing: input=%q, want %q", m.input.Value(), "agent main")
	}

	// Alt-/ in vimNormal keeps existing input and enters vimInsert + searchEdit.
	m2 := newSearchEditTestModel()
	m2.vimEnabled = true
	m2.vimMode = vimNormal
	m2.input.SetValue("agent")
	m2, _ = sendKey(m2, tea.KeyPressMsg{Code: '/', Mod: tea.ModAlt})
	if m2.vimMode != vimInsert || !m2.searchEdit || m2.input.Value() != "agent" {
		t.Fatalf("after vimNormal Alt-/: vimMode=%v searchEdit=%v input=%q", m2.vimMode, m2.searchEdit, m2.input.Value())
	}
	m2 = typeText(m2, " main")
	if m2.input.Value() != "agent main" {
		t.Fatalf("after vimNormal Alt-/ + typing: input=%q, want %q", m2.input.Value(), "agent main")
	}
}

func TestSearchEditDeleteAndLiteralPunctuation(t *testing.T) {
	m := newSearchEditTestModel()
	m = enterSearchEdit(m)
	// Typing '/', '?', '[', ']' in search-edit mode inserts literals instead of triggering actions.
	for _, r := range []rune{'d', 'o', 'c', 's', '/', '?', '[', ']'} {
		m = typeRune(m, r)
	}
	if m.mode != modeList || m.src != srcAll {
		t.Fatalf("punctuation triggered overlay/tab switch: mode=%v src=%v", m.mode, m.src)
	}
	if m.input.Value() != "docs/?[]" {
		t.Fatalf("input = %q, want %q", m.input.Value(), "docs/?[]")
	}

	// Backspace deletes the last rune and refilters.
	for range 3 {
		m, _ = sendKey(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	if m.input.Value() != "docs/" {
		t.Fatalf("after backspace input = %q, want %q", m.input.Value(), "docs/")
	}
	if got := filteredItems(m); !slices.Equal(got, []string{"docs/readme"}) {
		t.Fatalf("filtered after backspace = %v, want [docs/readme]", got)
	}

	// Ctrl-u clears the query and restores all items.
	m, _ = sendKey(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	if m.input.Value() != "" {
		t.Fatalf("after Ctrl-u input = %q, want empty", m.input.Value())
	}
	if len(m.filtered) != len(m.items) {
		t.Fatalf("after Ctrl-u filtered len = %d, want %d", len(m.filtered), len(m.items))
	}
}

func TestSearchEditPasteMultiWord(t *testing.T) {
	// Pasting multi-word text works directly in default modeList without opening snippets.
	m := newSearchEditTestModel()
	m, _ = sendKey(m, tea.PasteMsg{Content: "agent main"})
	if m.mode != modeList {
		t.Fatalf("paste changed mode to %v", m.mode)
	}
	if m.input.Value() != "agent main" {
		t.Fatalf("default paste input = %q, want %q", m.input.Value(), "agent main")
	}
	got := filteredItems(m)
	slices.Sort(got)
	if !slices.Equal(got, []string{"Agent-Main", "agent-main"}) {
		t.Fatalf("default paste filtered = %v, want [Agent-Main agent-main]", got)
	}

	// Newlines in pasted queries are sanitized to spaces by bubbles/textinput.
	m2 := newSearchEditTestModel()
	m2, _ = sendKey(m2, tea.PasteMsg{Content: "agent\nmain"})
	if m2.input.Value() != "agent main" {
		t.Fatalf("newline paste input = %q, want %q", m2.input.Value(), "agent main")
	}

	// Pasting inside searchEdit mode also appends cleanly.
	m3 := newSearchEditTestModel()
	m3 = enterSearchEdit(m3)
	m3, _ = sendKey(m3, tea.PasteMsg{Content: "Agent main"})
	if !slices.Equal(filteredItems(m3), []string{"Agent-Main"}) {
		t.Fatalf("searchEdit paste filtered = %v, want [Agent-Main]", filteredItems(m3))
	}

	// Pasting punctuation in default modeList inserts literally instead of opening help or switching tabs.
	m4 := newSearchEditTestModel()
	m4, _ = sendKey(m4, tea.PasteMsg{Content: "? [ ]"})
	if m4.mode != modeList || m4.src != srcAll || m4.input.Value() != "? [ ]" {
		t.Fatalf("punctuation paste triggered action: mode=%v src=%v input=%q", m4.mode, m4.src, m4.input.Value())
	}
}

func TestSearchEditEscExitsAndPreservesStateAndEnterSelects(t *testing.T) {
	m := newSearchEditTestModel()
	m.pushReturnFrame()
	m = enterSearchEdit(m)
	m = typeText(m, "agent main")
	m.cursor = 1
	wantFiltered := slices.Clone(m.filtered)

	// Esc exits search-edit mode without quitting or popping returnStack.
	var cmd tea.Cmd
	m, cmd = sendKey(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if cmd != nil {
		t.Fatalf("Esc in searchEdit returned unexpected cmd: %v", cmd)
	}
	if m.searchEdit {
		t.Fatal("Esc should exit searchEdit mode")
	}
	if len(m.returnStack) != 1 {
		t.Fatalf("Esc in searchEdit popped returnStack: len=%d, want 1", len(m.returnStack))
	}
	if m.input.Value() != "agent main" || !slices.Equal(m.filtered, wantFiltered) || m.cursor != 1 {
		t.Fatalf("Esc in searchEdit lost state: input=%q filtered=%v cursor=%d", m.input.Value(), m.filtered, m.cursor)
	}

	// Space now returns to default behavior instead of inserting a space.
	afterSpace, _ := sendKey(m, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if afterSpace.input.Value() != "agent main" {
		t.Fatalf("Space after exiting searchEdit modified query: %q", afterSpace.input.Value())
	}

	// Enter in searchEdit clears searchEdit and selects the highlighted item.
	m2 := newSearchEditTestModel()
	m2 = enterSearchEdit(m2)
	m2 = typeText(m2, "Agent main")
	m2, cmd = sendKey(m2, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m2.searchEdit {
		t.Fatal("Enter should exit searchEdit mode")
	}
	if m2.result != "Agent-Main" || cmd == nil {
		t.Fatalf("Enter in searchEdit selected result=%q cmd=%v, want Agent-Main and quit cmd", m2.result, cmd)
	}
}

func TestNoMatchesVsLoadFailure(t *testing.T) {
	// 1. Loaded items with non-matching query -> "No matches", not "Load failed".
	m := newSearchEditTestModel()
	m = enterSearchEdit(m)
	m = typeText(m, "zzz nonexistent")
	view := m.View().Content
	if !strings.Contains(view, "No matches") {
		t.Fatalf("expected 'No matches' for unmatched query, got:\n%s", view)
	}
	if strings.Contains(view, "Load failed") || strings.Contains(view, "✗") {
		t.Fatalf("unmatched query should not display load error, got:\n%s", view)
	}

	// 2. loadErrMsg clears stale items, shows "Load failed: ..." and status error, never "No matches".
	m.loadGeneration = 7
	next, _ := m.Update(loadErrMsg{generation: 7, err: errors.New("tmux unreachable")})
	m = next.(model)
	if !m.loadFailed || len(m.items) != 0 || len(m.filtered) != 0 {
		t.Fatalf("loadErrMsg did not reset list state: loadFailed=%v items=%v filtered=%v", m.loadFailed, m.items, m.filtered)
	}
	errView := m.View().Content
	if !strings.Contains(errView, "Load failed: tmux unreachable") {
		t.Fatalf("expected 'Load failed: tmux unreachable' in list area, got:\n%s", errView)
	}
	if !strings.Contains(errView, "✗ tmux unreachable") {
		t.Fatalf("expected status error '✗ tmux unreachable', got:\n%s", errView)
	}
	if strings.Contains(errView, "No matches") {
		t.Fatalf("load failure must not display 'No matches', got:\n%s", errView)
	}

	// 3. Subsequent itemsMsg clears loadFailed.
	next, _ = m.Update(itemsMsg{generation: 7, src: srcAll, items: []string{"Agent-Main"}, info: map[string]sessionInfo{}})
	m = next.(model)
	if m.loadFailed {
		t.Fatal("itemsMsg should clear loadFailed")
	}
	if m.errText != "" {
		t.Fatalf("itemsMsg should clear errText, got %q", m.errText)
	}

	// 4. A failed Files load shows "Load failed" instead of "No matches".
	fm := newSearchEditTestModel()
	fm.src = srcFiles
	fm.loadGeneration = 2
	fm.input.SetValue("missing")
	next, _ = fm.Update(loadFilesCmd(filepath.Join(t.TempDir(), "gone"), 2)())
	fm = next.(model)
	filesView := fm.View().Content
	if !fm.loadFailed || !strings.Contains(filesView, "Load failed: ") || strings.Contains(filesView, "No matches") {
		t.Fatalf("failed Files load wrong state/view: loadFailed=%v\n%s", fm.loadFailed, filesView)
	}

	// An unrelated view error raised from Files keeps the loaded list.
	om := newSearchEditTestModel()
	om.src = srcFiles
	om.loadGeneration = 4
	next, _ = om.Update(viewErrMsg{generation: 4, err: errors.New("no windows for this session")})
	om = next.(model)
	if om.loadFailed || len(om.items) == 0 || len(om.filtered) == 0 {
		t.Fatalf("unrelated viewErrMsg must keep Files list: loadFailed=%v items=%d", om.loadFailed, len(om.items))
	}

	// 5. viewErrMsg on srcDefault keeps items and does not set loadFailed.
	dm := newSearchEditTestModel()
	dm.src = srcDefault
	dm.loadGeneration = 3
	next, _ = dm.Update(viewErrMsg{generation: 3, err: errors.New("not a git repository")})
	dm = next.(model)
	if dm.loadFailed || len(dm.items) == 0 || !strings.Contains(dm.errText, "not a git repository") {
		t.Fatalf("srcDefault viewErrMsg should keep items: loadFailed=%v items=%d err=%q", dm.loadFailed, len(dm.items), dm.errText)
	}
}

func TestSearchEditKeepsCleanupHeaderButtonsVisible(t *testing.T) {
	for src, header := range map[sourceKind]string{srcCleanup: cleanupSessionsHeader, srcLoopSessions: loopSessionsHeader} {
		m := newSearchEditTestModel()
		m.src = src
		m.width = 200
		m = enterSearchEdit(m)
		view := m.View().Content
		if !strings.Contains(view, header) || !strings.Contains(view, "-- SEARCH --") {
			t.Fatalf("source %v search-edit must keep its clickable header and show the indicator:\n%s", src, view)
		}
	}
}

func TestSearchEditVimEscReturnsToNormal(t *testing.T) {
	m := newSearchEditTestModel()
	m.vimEnabled = true
	m.vimMode = vimNormal
	m.items = []string{"agent-one", "agent-two", "other"}
	m.refilterFromTop()

	m = typeText(m, "/agent")
	m, _ = sendKey(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	m = typeRune(m, 'j')
	if m.searchEdit || m.vimMode != vimNormal || m.input.Value() != "agent" || len(m.filtered) != 2 || m.cursor != 1 {
		t.Fatalf("after '/agent' Esc j: searchEdit=%v vimMode=%v input=%q matches=%d cursor=%d",
			m.searchEdit, m.vimMode, m.input.Value(), len(m.filtered), m.cursor)
	}
}

// Terminals that honor Bubble Tea v2's enhanced key reports name these keys
// differently from the control bytes other terminals send.
func TestEnhancedKeyReportsKeepTheirBindings(t *testing.T) {
	for want, keys := range map[string][]tea.KeyPressMsg{
		"ctrl+_": {{Code: '_', Mod: tea.ModCtrl}, {Code: '/', Mod: tea.ModCtrl}},
		" ":      {{Code: tea.KeySpace, Text: " "}, {Code: tea.KeySpace, Text: " ", Mod: tea.ModShift}},
		"ctrl+@": {{Code: tea.KeySpace, Mod: tea.ModCtrl}},
		"esc":    {{Code: tea.KeyEsc}, {Code: '[', Mod: tea.ModCtrl}, {Code: tea.KeyEsc, Mod: tea.ModShift}},
		"tab":    {{Code: tea.KeyTab}, {Code: 'i', Mod: tea.ModCtrl}},
		"enter":  {{Code: tea.KeyEnter}, {Code: 'm', Mod: tea.ModCtrl}, {Code: tea.KeyEnter, Mod: tea.ModCtrl}, {Code: tea.KeyEnter, Mod: tea.ModShift}},
	} {
		for _, key := range keys {
			if got := keyName(key); got != want {
				t.Errorf("keyName(%s) = %q, want %q", key, got, want)
			}
		}
	}

	m := newLayoutTestModel(t, 102, 12)
	m, _ = sendKey(m, tea.KeyPressMsg{Code: '/', Mod: tea.ModCtrl})
	if !m.searchEdit {
		t.Fatal("Ctrl-/ did not open search editing")
	}
	m, _ = sendKey(m, tea.KeyPressMsg{Code: '[', Mod: tea.ModCtrl})
	if m.searchEdit {
		t.Fatal("Ctrl-[ did not leave search editing")
	}
}
