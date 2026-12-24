package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestMatchingSnippetsFiltersByForegroundCommand(t *testing.T) {
	snippets := []SnippetConfig{
		{Name: "Claude", Commands: []string{"claude", "codex"}, Text: "/continue", Favorite: true},
		{Name: "Shell", Commands: []string{"zsh"}, Text: "git status"},
		{Name: "Universal", Text: "help"},
		{Name: "Interrupt", Commands: []string{"claude"}, Keys: []string{"C-c"}},
		{Name: "Missing text", Commands: []string{"claude"}},
	}
	got := matchingSnippets(snippets, "Claude", nil)
	if len(got) != 3 || got[0].Name != "Claude" || got[1].Name != "Universal" || got[2].Name != "Interrupt" {
		t.Fatalf("matchingSnippets() = %#v, want Claude + Universal + Interrupt", got)
	}
}

func TestMatchingSnippetsFiltersByTargetPath(t *testing.T) {
	snippets := []SnippetConfig{
		{Name: "Project", Text: "project", Paths: []string{"/work/app"}},
		{Name: "Nested", Text: "nested", Paths: []string{"/work/app/internal"}},
		{Name: "Global", Text: "global"},
	}
	if got := matchingSnippetsForTarget(snippets, "bash", "/work/app/pkg", nil); len(got) != 2 || got[0].Name != "Project" || got[1].Name != "Global" {
		t.Fatalf("snippets for child path = %#v, want Project and Global", got)
	}
	if got := matchingSnippetsForTarget(snippets, "bash", "/work/application", nil); len(got) != 1 || got[0].Name != "Global" {
		t.Fatalf("snippets for similarly-prefixed path = %#v, want only Global", got)
	}
	if got := matchingSnippetsForTarget(snippets, "bash", "/work/app/internal/lib", nil); len(got) != 3 {
		t.Fatalf("snippets for nested path = %#v, want all three", got)
	}
}

func TestSnippetPathsParseFromTOML(t *testing.T) {
	cfg, err := parseConfigBytes([]byte(`
[[snippet]]
name = "Project check"
paths = ["~/src/project", "/work/other"]
text = "go test ./..."
submit = true
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Snippets) != 1 || !slices.Equal(cfg.Snippets[0].Paths, []string{"~/src/project", "/work/other"}) {
		t.Fatalf("parsed snippet paths = %#v", cfg.Snippets)
	}
}

func TestMatchingSnippetsPutsFavoritesFirst(t *testing.T) {
	snippets := []SnippetConfig{
		{Name: "Normal", Text: "normal"},
		{Name: "Favorite", Text: "favorite", Favorite: true},
		{Name: "Favorite 2", Text: "favorite 2", Favorite: true},
	}
	got := matchingSnippets(snippets, "claude", nil)
	if got[0].Name != "Favorite" || got[1].Name != "Favorite 2" || got[2].Name != "Normal" {
		t.Fatalf("favorites should be stable and first, got %#v", got)
	}
}

func TestMatchingSnippetsDeduplicatesActions(t *testing.T) {
	snippets := []SnippetConfig{
		{Name: "Normal", Text: "same"},
		{Name: "Favorite", Text: "same", Favorite: true},
		{Name: "Key 1", Keys: []string{"C-c"}},
		{Name: "Key 2", Keys: []string{"C-c"}},
	}

	got := matchingSnippets(snippets, "claude", nil)
	if len(got) != 2 {
		t.Fatalf("matchingSnippets() returned %d entries, want 2: %#v", len(got), got)
	}
	if got[0].Name != "Favorite" || got[1].Name != "Key 1" {
		t.Fatalf("matchingSnippets() = %#v, want Favorite and Key 1", got)
	}
}

func TestSnippetConfigParsesFromTOML(t *testing.T) {
	cfg, err := parseConfigBytes([]byte(`
[[snippet]]
name = "Continue"
commands = ["claude"]
text = "/continue"
submit = true
favorite = true
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Snippets) != 1 || cfg.Snippets[0].Name != "Continue" || !cfg.Snippets[0].Submit || !cfg.Snippets[0].Favorite {
		t.Fatalf("parsed snippets = %#v", cfg.Snippets)
	}
}

func TestSnippetConfigNameDefaultsToText(t *testing.T) {
	cfg, err := parseConfigBytes([]byte(`
[[snippet]]
commands = ["claude"]
text = "  review changes\nand keep going  "
submit = true
`))
	if err != nil {
		t.Fatal(err)
	}

	got := matchingSnippets(cfg.Snippets, "claude", cfg.SnippetCommandSets)
	if len(got) != 1 {
		t.Fatalf("matchingSnippets() = %#v, want one snippet", got)
	}
	if got[0].Name != "review changes and keep going" {
		t.Errorf("derived name = %q, want single-line text label", got[0].Name)
	}
	if got[0].Text != "  review changes\nand keep going  " {
		t.Errorf("text payload changed to %q", got[0].Text)
	}
}

func TestSnippetConfigNameDefaultsToKeys(t *testing.T) {
	got := matchingSnippets([]SnippetConfig{{Keys: []string{" C-x ", "C-s"}}}, "nvim", nil)
	if len(got) != 1 || got[0].Name != "C-x C-s" {
		t.Fatalf("matchingSnippets() = %#v, want derived key label", got)
	}
	if !slices.Equal(got[0].Keys, []string{" C-x ", "C-s"}) {
		t.Errorf("keys payload changed to %#v", got[0].Keys)
	}
}

func TestSnippetConfigExplicitNameTakesPrecedence(t *testing.T) {
	got := matchingSnippets([]SnippetConfig{{Name: "Short label", Text: "a much longer prompt"}}, "claude", nil)
	if len(got) != 1 || got[0].Name != "Short label" {
		t.Fatalf("matchingSnippets() = %#v, want explicit name", got)
	}
}

func TestSnippetCommandSetsParseAndMatch(t *testing.T) {
	cfg, err := parseConfigBytes([]byte(`
[snippet_command_sets]
nvim = ["nvim"]
agent = ["opencode", "ollama", "codex", "claude", "crush", "agy"]

[[snippet]]
command_sets = ["agent"]
text = "continue"
`))
	if err != nil {
		t.Fatal(err)
	}

	if got := cfg.SnippetCommandSets["agent"]; !slices.Equal(got, []string{"opencode", "ollama", "codex", "claude", "crush", "agy"}) {
		t.Fatalf("agent command set = %#v", got)
	}
	if got := matchingSnippets(cfg.Snippets, "claude", cfg.SnippetCommandSets); len(got) != 1 {
		t.Fatalf("agent set should match claude: %#v", got)
	}
	if got := matchingSnippets(cfg.Snippets, "nvim", cfg.SnippetCommandSets); len(got) != 0 {
		t.Fatalf("agent set must not match nvim: %#v", got)
	}
}

func TestSnippetCommandsUnionWithCommandSets(t *testing.T) {
	snippets := []SnippetConfig{{
		Text:        "continue",
		Commands:    []string{"cloud"},
		CommandSets: []string{"agent"},
	}}
	sets := map[string][]string{"agent": {"codex", "claude"}}

	for _, command := range []string{"cloud", "codex", "claude"} {
		if got := matchingSnippets(snippets, command, sets); len(got) != 1 {
			t.Errorf("union should match %q: %#v", command, got)
		}
	}
}

func TestSnippetUnknownCommandSetDisablesSnippet(t *testing.T) {
	snippets := []SnippetConfig{{
		Text:        "continue",
		Commands:    []string{"claude"},
		CommandSets: []string{"missing"},
	}}
	if got := matchingSnippets(snippets, "claude", nil); len(got) != 0 {
		t.Fatalf("unknown set must disable snippet, got %#v", got)
	}
}

func TestDefaultSnippetsIncludeGamepadAgentActions(t *testing.T) {
	got := matchingSnippets(defaultSnippets(), "claude", nil)
	want := map[string]bool{"Continue": false, "Review changes": false, "Run tests": false}
	for _, snippet := range got {
		if _, ok := want[snippet.Name]; ok {
			want[snippet.Name] = snippet.Submit && snippet.Favorite
		}
	}
	for name, ok := range want {
		if !ok {
			t.Errorf("default snippets missing gamepad action %q or it is not favorite+submit", name)
		}
	}
}

func TestDefaultSnippetsIncludeBlocks(t *testing.T) {
	snippets := defaultSnippets()
	hasBlock := false
	for _, s := range snippets {
		if strings.HasPrefix(s.Name, "Block: ") {
			hasBlock = true
			break
		}
	}
	if !hasBlock {
		t.Fatalf("expected defaultSnippets to contain Block: items")
	}
}

func TestRecentSnippetChoicesUseNewestUniquePrompts(t *testing.T) {
	got := recentSnippetChoices([]string{"old", "repeat", "new", "repeat"}, 2)
	if len(got) != 2 || got[0].Name != "Recent: repeat" || got[1].Name != "Recent: new" {
		t.Fatalf("recent snippets = %#v, want newest unique prompts", got)
	}
	if got[0].Text != "repeat" || !got[0].Submit || got[0].Favorite {
		t.Fatalf("recent snippet metadata = %#v", got[0])
	}
}

func TestRankSnippetsByFavoriteThenUsage(t *testing.T) {
	snippets := []SnippetConfig{
		{Name: "Rare", Text: "rare"},
		{Name: "Often", Text: "often"},
		{Name: "Fav", Text: "fav", Favorite: true},
	}
	got := rankSnippets(snippets, []string{"often", "fav", "often", "often", "rare"})
	if got[0].Name != "Fav" || got[1].Name != "Often" || got[2].Name != "Rare" {
		t.Fatalf("ranked snippets = %#v, want favorite then usage", got)
	}
}

func TestAssembleSnippetChoicesRanksFavoritesAheadOfContext(t *testing.T) {
	configured := []SnippetConfig{{Name: "Continue", Text: "continue", Favorite: true}}
	context := []SnippetConfig{
		{Name: "Clipboard duplicate", Text: "continue"},
		{Name: "Clipboard", Text: "diagnose this"},
	}
	got := assembleSnippetChoices(configured, nil, context, nil)
	if len(got) != 2 || got[0].Name != "Continue" {
		t.Fatalf("assembled snippets = %#v, want global favorite first", got)
	}
}

func TestDefaultSnippetsCoverFzfSendKeysPrograms(t *testing.T) {
	for _, command := range []string{"nvim", "opencode", "ollama", "codex", "claude", "crush"} {
		if got := matchingSnippets(defaultSnippets(), command, nil); len(got) == 0 {
			t.Errorf("no defaults for %s", command)
		}
	}
}

func TestHasPaneEnvelope(t *testing.T) {
	if !hasPaneEnvelope("work:1.0 [claude]\twork\t%42") {
		t.Fatal("pane row should be recognized as an exact pane target")
	}
	if hasPaneEnvelope("work") {
		t.Fatal("session row must not be treated as an exact pane target")
	}
}

func TestPaneLookupTargetPrefersEmbeddedPaneID(t *testing.T) {
	row := "work:1.0 [claude] ~/repo\twork\t%42"
	if got := paneLookupTarget(row); got != "%42" {
		t.Fatalf("paneLookupTarget(%q) = %q, want %%42", row, got)
	}
	if got := paneLookupTarget("work"); got != "work" {
		t.Fatalf("paneLookupTarget(session) = %q, want work", got)
	}
}

// tmux reports no pane_current_path until a new pane's child takes its
// terminal, which a loaded machine makes visible right after new-session.
// A tab inside the path must not shift pane_id either.
func TestResolvePaneTargetAcceptsEmptyCurrentPath(t *testing.T) {
	for _, path := range []string{"", "/tmp/a\tb"} {
		installFakeTmuxFormat(t, map[string]string{
			"session_name": "work", "window_index": "1", "pane_index": "0",
			"pane_id": "%7", "pane_current_command": "sleep", "pane_current_path": path,
		})
		got, err := resolvePaneTargetOn("work", tmuxServerSpec{})
		if err != nil {
			t.Fatalf("path %q: %v", path, err)
		}
		want := paneTarget{session: "work", window: "1", index: "0", paneID: "%7", command: "sleep", path: path}
		if got != want {
			t.Fatalf("resolvePaneTargetOn = %+v, want %+v", got, want)
		}
	}
}

func TestSnippetSendRejectsChangedForegroundProgram(t *testing.T) {
	withTestTmuxServer(t)
	target, err := resolvePaneTarget("qs-test-root")
	if err != nil {
		t.Fatal(err)
	}
	target.command = "codex" // picker opened before Codex exited to the shell
	if err := sendSnippetToTarget(target, SnippetConfig{Text: "do dangerous work", Submit: true}); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("changed target should be rejected, got %v", err)
	}
	buf, err := tmuxRunOut("capture-pane", "-p", "-t", target.paneID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf, "do dangerous work") {
		t.Fatal("snippet was typed into changed target")
	}
}

func TestSnippetTargetUsesCurrentSessionUnlessPaneIsExplicit(t *testing.T) {
	m := model{currentSession: "current"}
	if got := m.snippetTargetEntry("previous"); got != "current" {
		t.Fatalf("session-list snippet target = %q, want current", got)
	}
	pane := "previous:1.0 [claude]\tprevious\t%42"
	if got := m.snippetTargetEntry(pane); got != pane {
		t.Fatalf("pane-list snippet target = %q, want explicit pane row", got)
	}
}

func TestSnippetEnterSendsAndClosesAfterSuccess(t *testing.T) {
	m := newModel()
	m.mode = modeSnippetSelect
	m.items = []string{"Continue"}
	m.snippetChoices = []SnippetConfig{{Name: "Continue", Text: "/continue", Submit: true}}
	m.refilter()

	next, sendCmd := m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	got := next.(model)
	if !got.loading || got.mode != modeSnippetSelect || sendCmd == nil {
		t.Fatalf("Enter should start a closing send, got loading=%v mode=%v cmd=%v", got.loading, got.mode, sendCmd)
	}
	if got.selectedSnippet.Name != "Continue" {
		t.Fatalf("selected snippet = %#v", got.selectedSnippet)
	}
	updated, quitCmd := got.Update(snippetSendMsg{closeAfter: true})
	got = updated.(model)
	if quitCmd == nil || got.mode != modeSnippetSelect {
		t.Fatalf("successful Enter send should quit from snippet list, mode=%v cmd=%v", got.mode, quitCmd)
	}
}

func TestSnippetSpaceSendsAndKeepsListOpen(t *testing.T) {
	m := newModel()
	m.mode = modeSnippetSelect
	m.items = []string{"Continue"}
	m.snippetChoices = []SnippetConfig{{Name: "Continue", Text: "/continue"}}
	m.refilter()

	next, sendCmd := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	got := next.(model)
	if !got.loading || sendCmd == nil {
		t.Fatal("Space should start a non-closing send")
	}
	updated, quitCmd := got.Update(snippetSendMsg{})
	got = updated.(model)
	if quitCmd == nil || got.mode != modeSnippetSelect || got.sendConfirm == "" {
		t.Fatalf("successful Space send should retain list and show confirmation, mode=%v status=%q cmd=%v", got.mode, got.sendConfirm, quitCmd)
	}
}

func TestSessionPickerSnippetTargets(t *testing.T) {
	withTestTmuxServer(t)
	const other = "qs-space-snippet"
	if err := tmuxRun("new-session", "-d", "-s", other); err != nil {
		t.Fatal(err)
	}
	for _, src := range []sourceKind{srcDefault, srcAll} {
		m := newModel()
		m.src = src
		m.currentSession = "qs-test-root"
		m.items = []string{m.currentSession, other}
		m.refilter()
		for _, tc := range []struct {
			key  tea.KeyMsg
			want string
		}{
			{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}}, m.currentSession},
			{tea.KeyMsg{Type: tea.KeyCtrlS}, other},
		} {
			if got, _ := m.selected(); got != other {
				t.Fatalf("selected %q", got)
			}
			updated, _ := m.handleKey(tc.key)
			got := updated.(model)
			if got.mode != modeSnippetSelect || got.snippetTarget.session != tc.want {
				t.Fatalf("%v %q target = %q, want %q, error %q", src, tc.key.String(), got.snippetTarget.session, tc.want, got.errText)
			}
			back, _ := got.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
			m = back.(model)
		}
	}
}

func TestStartCurrentSnippetPickerPrefersPopupCallerPane(t *testing.T) {
	withTestTmuxServer(t)
	paneID, err := tmuxRunOut("display-message", "-p", "-t", "qs-test-root", "#{pane_id}")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(popupPaneEnv, paneID)

	m := model{
		currentSession: "a-different-session",
		resolvedCfg: Config{Snippets: []SnippetConfig{
			{Name: "generic", Text: "hello"},
		}},
	}
	if _, err := m.startCurrentSnippetPicker(); err != nil {
		t.Fatal(err)
	}
	if m.snippetTarget.paneID != paneID {
		t.Fatalf("snippet pane = %q, want popup caller %q", m.snippetTarget.paneID, paneID)
	}
}

func TestExtractContextSnippets(t *testing.T) {
	preview := `
Building package...
Do you want to proceed? [y/N]
FAIL: TestRun
`
	clipboard := "git checkout main"
	snippets := extractContextSnippets(preview, clipboard, "claude", nil, nil)

	var names []string
	for _, s := range snippets {
		names = append(names, s.Name)
	}

	foundY := false
	foundFix := false
	foundClip := false
	for _, n := range names {
		if n == "Quick Response: y" {
			foundY = true
		}
		if n == "Fix: TestRun" {
			foundFix = true
		}
		if len(n) >= 15 && n[:15] == "Paste Clipboard" {
			foundClip = true
		}
	}

	if !foundY || !foundFix || !foundClip {
		t.Fatalf("expected y, fix, and clipboard snippets, got: %v", names)
	}
}

func TestExtractContextSnippetsWithCustomRules(t *testing.T) {
	preview := `
Line 1: 發生系統錯誤
Line 2: FAIL: TestAuth
`
	rules := []DynamicSnippetConfig{
		{
			Name:    "檢視: $1",
			Matches: []string{"錯誤", "error"},
			Text:    "inspect error $1",
			Submit:  true,
		},
		{
			Name:    "Fix Test: $1",
			Matches: []string{`FAIL:\s+(\w+)`},
			Text:    "fix $1",
			Submit:  true,
		},
	}

	snippets := extractContextSnippets(preview, "", "zsh", rules, nil)
	foundError := false
	foundFix := false
	for _, s := range snippets {
		if strings.HasPrefix(s.Name, "檢視:") {
			foundError = true
		}
		if s.Name == "Fix Test: TestAuth" && s.Text == "fix TestAuth" {
			foundFix = true
		}
	}
	if !foundError || !foundFix {
		t.Fatalf("expected custom error and fix snippets, got: %#v", snippets)
	}
}

func TestDynamicSnippetNameDefaultsToExpandedText(t *testing.T) {
	rules := []DynamicSnippetConfig{{
		Matches: []string{`ISSUE:\s+(\w+)`},
		Text:    "inspect $1 now",
		Submit:  true,
	}}

	got := extractContextSnippets("ISSUE: Network", "", "zsh", rules, nil)
	for _, snippet := range got {
		if snippet.Text == "inspect Network now" {
			if snippet.Name != snippet.Text {
				t.Fatalf("derived dynamic name = %q, want %q", snippet.Name, snippet.Text)
			}
			return
		}
	}
	t.Fatalf("derived dynamic snippet missing from %#v", got)
}

func TestDynamicSnippetUsesCommandSet(t *testing.T) {
	rules := []DynamicSnippetConfig{{
		Matches:     []string{"READY"},
		Text:        "continue",
		CommandSets: []string{"agent"},
	}}
	sets := map[string][]string{"agent": {"codex", "claude"}}

	if got := extractContextSnippets("READY", "", "codex", rules, sets); len(got) != 1 {
		t.Fatalf("agent command set should match dynamic snippet: %#v", got)
	}
	if got := extractContextSnippets("READY", "", "nvim", rules, sets); len(got) != 0 {
		t.Fatalf("agent command set must not match nvim: %#v", got)
	}
}

func TestExtractContextSnippetsDeduplicatesActions(t *testing.T) {
	rules := []DynamicSnippetConfig{
		{Name: "Inspect first", Matches: []string{"first"}, Text: "inspect error", Submit: true},
		{Name: "Inspect second", Matches: []string{"second"}, Text: "inspect error", Submit: true},
	}

	got := extractContextSnippets("first\nsecond", "", "zsh", rules, nil)
	if len(got) != 1 || got[0].Name != "Inspect first" {
		t.Fatalf("extractContextSnippets() = %#v, want only the first action", got)
	}
}

func TestFilterSnippetsByCategory(t *testing.T) {
	snippets := []SnippetConfig{
		{Name: "Quick Response: y", Text: "y"},
		{Name: "Block: Prefix Fix", Text: "Fix "},
		{Name: "Continue", Commands: []string{"claude"}},
		{Name: "Review", CommandSets: []string{"agent"}},
	}
	quick := filterSnippetsByCategory(snippets, "Quick")
	if len(quick) != 1 || quick[0].Name != "Quick Response: y" {
		t.Fatalf("expected 1 Quick snippet, got: %v", quick)
	}

	blocks := filterSnippetsByCategory(snippets, "Blocks")
	if len(blocks) != 1 || blocks[0].Name != "Block: Prefix Fix" {
		t.Fatalf("expected 1 Block snippet, got: %v", blocks)
	}

	agent := filterSnippetsByCategory(snippets, "Agent")
	if len(agent) != 2 || agent[0].Name != "Continue" || agent[1].Name != "Review" {
		t.Fatalf("expected literal and command-set Agent snippets, got: %v", agent)
	}
}

func newSnippetCategoryTestModel() model {
	m := newModel()
	m.mode = modeSnippetSelect
	m.width = 100
	m.height = 24
	m.snippetTarget = paneTarget{session: "dev", window: "1", index: "0", paneID: "%1", command: "claude"}
	m.allSnippetChoices = []SnippetConfig{
		{Name: "Quick Response: y", Text: "y", Submit: true},
		{Name: "Fix: TestRun", Text: "fix failing test TestRun", Submit: true},
		{Name: "Block: Prefix: Fix", Text: "Fix "},
		{Name: "Continue", Commands: []string{"claude"}, Text: "continue", Submit: true},
	}
	m.snippetCategory = "All"
	m.applySnippetCategory()
	return m
}

func TestSnippetCategoryBracketKeysCycleWithoutMutatingQuery(t *testing.T) {
	m := newSnippetCategoryTestModel()
	wantTarget := m.snippetTarget

	// ] and Tab (the controller's extra button) both go forward; [ and
	// Shift-Tab both go back. Two rounds cover one key each.
	forward := []string{"Quick", "Blocks", "Agent", "All", "Quick", "Blocks", "Agent", "All"}
	for i, want := range forward {
		key := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}}
		if i >= 4 {
			key = tea.KeyMsg{Type: tea.KeyTab}
		}
		cursor := m.cursor
		next, cmd := m.handleKey(key)
		m = next.(model)
		if cmd != nil {
			t.Fatalf("pressing ] returned unexpected cmd: %v", cmd)
		}
		if m.snippetCategory != want {
			t.Fatalf("after %s, category = %q, want %q", key, m.snippetCategory, want)
		}
		if key.Type == tea.KeyTab && m.cursor > cursor {
			t.Fatalf("Tab moved the cursor down (%d → %d) instead of only changing category", cursor, m.cursor)
		}
		if m.input.Value() != "" {
			t.Fatalf("after ], input = %q, want empty", m.input.Value())
		}
		if m.snippetTarget != wantTarget {
			t.Fatalf("after ], target = %+v, want %+v", m.snippetTarget, wantTarget)
		}
	}

	backward := []string{"Agent", "Blocks", "Quick", "All", "Agent", "Blocks", "Quick", "All"}
	for i, want := range backward {
		key := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'['}}
		if i >= 4 {
			key = tea.KeyMsg{Type: tea.KeyShiftTab}
		}
		next, cmd := m.handleKey(key)
		m = next.(model)
		if cmd != nil {
			t.Fatalf("pressing [ returned unexpected cmd: %v", cmd)
		}
		if m.snippetCategory != want {
			t.Fatalf("after [, category = %q, want %q", m.snippetCategory, want)
		}
		if m.input.Value() != "" {
			t.Fatalf("after [, input = %q, want empty", m.input.Value())
		}
		if m.snippetTarget != wantTarget {
			t.Fatalf("after [, target = %+v, want %+v", m.snippetTarget, wantTarget)
		}
	}
}

func TestSnippetCategorySwitchPreservesExistingSearchAndTarget(t *testing.T) {
	m := newSnippetCategoryTestModel()
	wantTarget := m.snippetTarget
	m.input.SetValue("Fix")
	m.refilterFromTop()
	if len(m.filtered) != 2 {
		t.Fatalf("All filtered for 'Fix' = %d, want 2", len(m.filtered))
	}

	next, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}})
	m = next.(model)
	if m.snippetCategory != "Quick" || m.input.Value() != "Fix" || m.snippetTarget != wantTarget {
		t.Fatalf("after ] with query: category=%q input=%q target=%+v", m.snippetCategory, m.input.Value(), m.snippetTarget)
	}
	if len(m.filtered) != 1 || m.items[m.filtered[0]] != "Fix: TestRun" {
		t.Fatalf("Quick filtered for 'Fix' = %v (items=%v), want [Fix: TestRun]", m.filtered, m.items)
	}

	next, _ = m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}})
	m = next.(model)
	if m.snippetCategory != "Blocks" || m.input.Value() != "Fix" || m.snippetTarget != wantTarget {
		t.Fatalf("after second ] with query: category=%q input=%q target=%+v", m.snippetCategory, m.input.Value(), m.snippetTarget)
	}
	if len(m.filtered) != 1 || m.items[m.filtered[0]] != "Block: Prefix: Fix" {
		t.Fatalf("Blocks filtered for 'Fix' = %v (items=%v), want [Block: Prefix: Fix]", m.filtered, m.items)
	}

	next, _ = m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'['}})
	m = next.(model)
	if m.snippetCategory != "Quick" || m.input.Value() != "Fix" || m.snippetTarget != wantTarget {
		t.Fatalf("after [ with query: category=%q input=%q target=%+v", m.snippetCategory, m.input.Value(), m.snippetTarget)
	}
}

func TestSnippetEmptyCategoryHandling(t *testing.T) {
	m := newSnippetCategoryTestModel()
	m.allSnippetChoices = []SnippetConfig{
		{Name: "Block: Prefix: Fix", Text: "Fix "},
		{Name: "Continue", Commands: []string{"claude"}, Text: "continue", Submit: true},
	}
	m.snippetCategory = "All"
	m.applySnippetCategory()

	next, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}})
	m = next.(model)
	if m.snippetCategory != "Quick" || len(m.filtered) != 0 {
		t.Fatalf("empty Quick category: category=%q len(filtered)=%d", m.snippetCategory, len(m.filtered))
	}
	view := m.View()
	if !strings.Contains(view, "[Quick]") || !strings.Contains(view, "No snippets in Quick") {
		t.Fatalf("empty Quick view missing active marker or hint:\n%s", view)
	}

	for _, key := range []tea.KeyMsg{
		{Type: tea.KeyEnter},
		{Type: tea.KeyRunes, Runes: []rune{' '}},
	} {
		next, cmd := m.handleKey(key)
		m = next.(model)
		if m.loading || cmd != nil {
			t.Fatalf("key %q on empty category should be a no-op, got loading=%v cmd=%v", key.String(), m.loading, cmd)
		}
	}

	next, _ = m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}})
	m = next.(model)
	if m.snippetCategory != "Blocks" || len(m.filtered) != 1 {
		t.Fatalf("cycling past empty category failed: category=%q len(filtered)=%d", m.snippetCategory, len(m.filtered))
	}
}

func TestSnippetCategoryHighlightAndMouseClick(t *testing.T) {
	m := newSnippetCategoryTestModel()
	m.inputPad = 2
	wantTarget := m.snippetTarget

	if !strings.Contains(m.View(), "[All]") {
		t.Fatalf("initial view missing active [All] marker:\n%s", m.View())
	}

	// Clicking prefix and separator must not change category or cursor.
	for _, x := range []int{2, 20} {
		next, _ := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: x, Y: m.inputPad + 1})
		m = next.(model)
		if m.snippetCategory != "All" || m.cursor != 0 {
			t.Fatalf("click at x=%d changed category=%q cursor=%d", x, m.snippetCategory, m.cursor)
		}
	}

	// Click each category tab by computing its position from the shared layout helper.
	for _, targetCat := range []string{"Blocks", "Agent", "Quick", "All"} {
		active := m.activeSnippetCategory()
		clicked := false
		for _, item := range snippetCategoryLayout(active, m.width) {
			if item.name == targetCat {
				next, _ := m.Update(tea.MouseMsg{
					Action: tea.MouseActionPress,
					Button: tea.MouseButtonLeft,
					X:      item.x,
					Y:      m.inputPad + 1 + item.row,
				})
				m = next.(model)
				clicked = true
				break
			}
		}
		if !clicked {
			t.Fatalf("category %q not found in layout", targetCat)
		}
		if m.snippetCategory != targetCat {
			t.Fatalf("click on %q resulted in category %q", targetCat, m.snippetCategory)
		}
		if !strings.Contains(m.View(), "["+targetCat+"]") {
			t.Fatalf("view missing active [%s] marker:\n%s", targetCat, m.View())
		}
		if m.snippetTarget != wantTarget {
			t.Fatalf("click changed snippet target to %+v, want %+v", m.snippetTarget, wantTarget)
		}
	}

	// Clicking a list row below the category bar still selects that row.
	next, _ := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 2, Y: m.listStartRow() + 1})
	m = next.(model)
	if m.cursor != 1 {
		t.Fatalf("click on second list row set cursor=%d, want 1", m.cursor)
	}

	// Verify narrow wrapped category layout remains clickable and updates listStartRow.
	m.width = 30
	if rows := snippetCategoryRowCount(m.activeSnippetCategory(), m.width); rows < 2 {
		t.Fatalf("expected narrow category bar to wrap, got %d row(s)", rows)
	}
	for _, item := range snippetCategoryLayout(m.activeSnippetCategory(), m.width) {
		if item.name == "Agent" {
			next, _ := m.Update(tea.MouseMsg{
				Action: tea.MouseActionPress,
				Button: tea.MouseButtonLeft,
				X:      item.x,
				Y:      m.inputPad + 1 + item.row,
			})
			m = next.(model)
			break
		}
	}
	if m.snippetCategory != "Agent" {
		t.Fatalf("wrapped click on Agent resulted in %q", m.snippetCategory)
	}
}

func TestListModeBracketKeysStillCycleSourceTabs(t *testing.T) {
	m := newModel()
	m.src = srcDefault

	next, cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}})
	m = next.(model)
	if m.src != sourceTabs[1].src || cmd == nil || m.input.Value() != "" {
		t.Fatalf("modeList ] with empty input: src=%v cmd=%v input=%q", m.src, cmd, m.input.Value())
	}

	next, cmd = m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'['}})
	m = next.(model)
	if m.src != srcDefault || cmd == nil || m.input.Value() != "" {
		t.Fatalf("modeList [ with empty input: src=%v cmd=%v input=%q", m.src, cmd, m.input.Value())
	}

	m.input.SetValue("abc")
	next, _ = m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}})
	m = next.(model)
	if m.src != srcDefault || m.input.Value() != "abc]" {
		t.Fatalf("modeList ] with non-empty input: src=%v input=%q, want srcDefault and 'abc]'", m.src, m.input.Value())
	}
	next, _ = m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'['}})
	m = next.(model)
	if m.src != srcDefault || m.input.Value() != "abc][" {
		t.Fatalf("modeList [ with non-empty input: src=%v input=%q, want srcDefault and 'abc]['", m.src, m.input.Value())
	}
}

func startSecondTestTmuxServer(t *testing.T, suffix string) (string, tmuxServerSpec) {
	t.Helper()
	socket := fmt.Sprintf("tmux-qs-test-%s-%d", suffix, os.Getpid())
	_ = run("tmux", "-L", socket, "kill-server")
	if err := run("tmux", "-L", socket, "-f", os.DevNull, "new-session", "-d", "-s", "qs-test-root-2"); err != nil {
		t.Fatalf("cannot start second private tmux server: %v", err)
	}
	t.Cleanup(func() {
		_ = run("tmux", "-L", socket, "kill-server")
		for _, dir := range tmuxSocketCandidateDirs() {
			_ = os.Remove(filepath.Join(dir, socket))
		}
	})
	return socket, tmuxServerSpec{flag: "-L", value: socket}
}

func waitPaneContains(t *testing.T, server tmuxServerSpec, target, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	var last string
	for time.Now().Before(deadline) {
		out, err := tmuxRunOutOn(server, "capture-pane", "-p", "-t", target, "-S", "-50")
		if err == nil {
			last = out
			if strings.Contains(out, want) {
				return
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("pane %s did not contain %q; last output:\n%s", target, want, last)
}

func findSnippetIndex(m model, name string) int {
	for i, idx := range m.filtered {
		if idx >= 0 && idx < len(m.snippetChoices) && m.snippetChoices[idx].Name == name {
			return i
		}
	}
	return -1
}

func selectItemByName(t *testing.T, m *model, name string) {
	t.Helper()
	for i, idx := range m.filtered {
		if idx >= 0 && idx < len(m.items) && m.items[idx] == name {
			m.cursor = i
			return
		}
	}
	t.Fatalf("item %q not found in filtered list (items=%v, filtered=%v)", name, m.items, m.filtered)
}

func clickSnippetTarget(t *testing.T, m model, kind snippetTargetKind) (model, tea.Cmd) {
	t.Helper()
	catRows := snippetCategoryRowCount(m.activeSnippetCategory(), m.width)
	targetStartY := m.inputPad + 1 + catRows
	for _, item := range snippetTargetLayout(m.snippetCurrentOpt, m.snippetSelectedOpt, m.snippetTargetKind, m.width) {
		if item.kind == kind {
			next, cmd := m.Update(tea.MouseMsg{
				Action: tea.MouseActionPress,
				Button: tea.MouseButtonLeft,
				X:      item.x,
				Y:      targetStartY + item.row,
			})
			return next.(model), cmd
		}
	}
	t.Fatalf("target kind %v not found in layout", kind)
	return m, nil
}

func TestSnippetTargetSwitchDifferentSessionsAndNarrowScreen(t *testing.T) {
	withTestTmuxServer(t)
	dirCur := t.TempDir()
	dirSel := t.TempDir()

	if err := tmuxRun("new-session", "-d", "-s", "cur", "-c", dirCur, "sh", "-c", "printf 'CUR-PREVIEW\\n'; sleep 30"); err != nil {
		t.Fatalf("new cur session: %v", err)
	}
	if err := tmuxRun("new-session", "-d", "-s", "sel", "-c", dirSel, "sh", "-c", "printf 'SEL-PREVIEW\\n'; exec cat"); err != nil {
		t.Fatalf("new sel session: %v", err)
	}
	waitPaneContains(t, getTmuxServer(), "cur", "CUR-PREVIEW")
	waitPaneContains(t, getTmuxServer(), "sel", "SEL-PREVIEW")

	m := newModel(false, false, false, true)
	m.width = 100
	m.height = 24
	m.src = srcDefault
	m.currentSession = "cur"
	m.items = []string{"cur", "sel"}
	m.refilter()
	selectItemByName(t, &m, "sel")
	cfg := m.cfg()
	cfg.Clipboard.Source = "off"
	cfg.Snippets = []SnippetConfig{
		{Name: "CurOnly", Commands: []string{"sh"}, Paths: []string{dirCur}, Text: "cur-cmd"},
		{Name: "SelOnly", Commands: []string{"cat"}, Paths: []string{dirSel}, Text: "sel-cmd"},
	}
	m.resolvedCfg = cfg

	// Space opens Current ("cur") with switcher pointing to Selected ("sel").
	next, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = next.(model)
	if m.mode != modeSnippetSelect {
		t.Fatalf("Space did not open snippet picker; err=%q", m.errText)
	}
	if m.snippetTargetKind != snippetTargetCurrent || m.snippetTarget.session != "cur" || m.snippetTarget.command != "sh" {
		t.Fatalf("Space target = kind:%v %+v, want current/cur/sh", m.snippetTargetKind, m.snippetTarget)
	}
	if !strings.Contains(m.snippetPreview, "CUR-PREVIEW") {
		t.Fatalf("expected CUR-PREVIEW, got %q", m.snippetPreview)
	}
	if findSnippetIndex(m, "CurOnly") < 0 || findSnippetIndex(m, "SelOnly") >= 0 {
		t.Fatalf("initial cur choices = %v, want CurOnly only", m.items)
	}
	if !strings.Contains(m.View(), "[Current: cur]") || !strings.Contains(m.View(), "Selected: sel") {
		t.Fatalf("view missing target switcher buttons:\n%s", m.View())
	}

	// Click Selected -> async load updates target, command, preview, and applicable snippets.
	var cmd tea.Cmd
	m, cmd = clickSnippetTarget(t, m, snippetTargetSelected)
	if cmd == nil {
		t.Fatalf("clicking Selected returned nil cmd")
	}
	if !m.snippetTargetLoading {
		t.Fatalf("expected snippetTargetLoading=true while switching")
	}
	next, _ = m.Update(cmd())
	m = next.(model)
	if m.snippetTargetLoading {
		t.Fatalf("expected snippetTargetLoading=false after load")
	}
	if m.snippetTargetKind != snippetTargetSelected || m.snippetTarget.session != "sel" || m.snippetTarget.command != "cat" {
		t.Fatalf("switched target = kind:%v %+v, want selected/sel/cat", m.snippetTargetKind, m.snippetTarget)
	}
	if !strings.Contains(m.snippetPreview, "SEL-PREVIEW") {
		t.Fatalf("expected SEL-PREVIEW after switch, got %q", m.snippetPreview)
	}
	if findSnippetIndex(m, "SelOnly") < 0 || findSnippetIndex(m, "CurOnly") >= 0 {
		t.Fatalf("switched sel choices = %v, want SelOnly only", m.items)
	}

	// Narrow screen: target bar wraps cleanly, stays clickable, and shows real target & command.
	m.width = 36
	m.height = 24
	if rows := m.snippetTargetRowCount(); rows < 2 {
		t.Fatalf("expected target bar to wrap on width=36, got %d row(s)", rows)
	}
	narrowView := m.View()
	if !strings.Contains(narrowView, "sel:") || !strings.Contains(narrowView, "cat") {
		t.Fatalf("narrow view missing real target label or command:\n%s", narrowView)
	}
	if gotStart := m.listStartRow(); gotStart < m.inputPad+2+snippetCategoryRowCount(m.activeSnippetCategory(), m.width)+m.snippetTargetRowCount() {
		t.Fatalf("listStartRow=%d does not account for target bar and inline preview", gotStart)
	}
	m, cmd = clickSnippetTarget(t, m, snippetTargetCurrent)
	if cmd == nil {
		t.Fatalf("clicking wrapped Current returned nil cmd")
	}
	next, _ = m.Update(cmd())
	m = next.(model)
	if m.snippetTargetKind != snippetTargetCurrent || m.snippetTarget.session != "cur" || m.snippetTarget.command != "sh" {
		t.Fatalf("switch back to Current failed: kind:%v %+v", m.snippetTargetKind, m.snippetTarget)
	}

	// Leave and open via Ctrl-s: opens directly on Selected ("sel").
	m.leaveSnippetPicker()
	next, _ = m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlS})
	m = next.(model)
	if m.mode != modeSnippetSelect || m.snippetTargetKind != snippetTargetSelected || m.snippetTarget.session != "sel" {
		t.Fatalf("Ctrl-s did not open Selected: mode=%v kind=%v target=%+v err=%q", m.mode, m.snippetTargetKind, m.snippetTarget, m.errText)
	}
	if !strings.Contains(m.View(), "Current: cur") || !strings.Contains(m.View(), "[Selected: sel]") {
		t.Fatalf("Ctrl-s view missing active Selected button:\n%s", m.View())
	}

	// Ctrl-s inside snippet picker toggles back to Current.
	next, cmd = m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlS})
	m = next.(model)
	if cmd == nil {
		t.Fatalf("Ctrl-s toggle inside snippet picker returned nil cmd")
	}
	next, _ = m.Update(cmd())
	m = next.(model)
	if m.snippetTargetKind != snippetTargetCurrent || m.snippetTarget.session != "cur" {
		t.Fatalf("Ctrl-s toggle failed: kind=%v target=%+v", m.snippetTargetKind, m.snippetTarget)
	}
}

func TestSnippetExplicitPaneRowDisablesTargetSwitch(t *testing.T) {
	withTestTmuxServer(t)
	if err := tmuxRun("new-session", "-d", "-s", "cur", "sleep", "30"); err != nil {
		t.Fatalf("new cur: %v", err)
	}
	if err := tmuxRun("new-session", "-d", "-s", "other", "sleep", "30"); err != nil {
		t.Fatalf("new other: %v", err)
	}
	paneID, err := tmuxRunOut("display-message", "-p", "-t", "other", "#{pane_id}")
	if err != nil {
		t.Fatalf("get pane id: %v", err)
	}

	m := newModel(false, false, false, true)
	m.width = 100
	m.height = 24
	m.src = srcPanes
	m.currentSession = "cur"
	m.items = []string{fmt.Sprintf("other:0.0\tother\t%s\tsleep", paneID)}
	m.refilter()
	cfg := m.cfg()
	cfg.Clipboard.Source = "off"
	cfg.Snippets = []SnippetConfig{{Name: "Ping", Text: "ping"}}
	m.resolvedCfg = cfg

	for _, key := range []tea.KeyMsg{
		{Type: tea.KeyRunes, Runes: []rune{' '}},
		{Type: tea.KeyCtrlS},
	} {
		next, _ := m.handleKey(key)
		m = next.(model)
		if m.mode != modeSnippetSelect {
			t.Fatalf("key %q failed to open snippet picker: %q", key.String(), m.errText)
		}
		if m.snippetTarget.paneID != paneID {
			t.Fatalf("key %q target paneID=%q, want %q", key.String(), m.snippetTarget.paneID, paneID)
		}
		if m.hasSnippetTargetSwitch() {
			t.Fatalf("explicit pane row must not show Current/Selected switcher")
		}
		m.leaveSnippetPicker()
	}
}

func TestSnippetTargetSwitchSameSessionAcrossServers(t *testing.T) {
	withTestTmuxServer(t)
	srv1 := getTmuxServer()
	_, srv2 := startSecondTestTmuxServer(t, "srv2")

	oldAll := allServersMode
	allServersMode = true
	t.Cleanup(func() {
		allServersMode = oldAll
		setAllServerEndpoints(nil)
	})
	setAllServerEndpoints([]tmuxServerEndpoint{
		{label: "srv1", spec: srv1},
		{label: "srv2", spec: srv2},
	})

	if err := tmuxRunOn(srv1, "new-session", "-d", "-s", "shared", "sh", "-c", "printf 'ON-SRV1\\n'; exec cat"); err != nil {
		t.Fatalf("srv1 shared session: %v", err)
	}
	if err := tmuxRunOn(srv2, "new-session", "-d", "-s", "shared", "sh", "-c", "printf 'ON-SRV2\\n'; exec cat"); err != nil {
		t.Fatalf("srv2 shared session: %v", err)
	}
	waitPaneContains(t, srv1, "shared", "ON-SRV1")
	waitPaneContains(t, srv2, "shared", "ON-SRV2")

	m := newModel(false, false, false, true)
	m.width = 100
	m.height = 24
	m.src = srcAll
	m.currentSession = "shared"
	m.items = []string{"[srv1] shared", "[srv2] shared"}
	m.refilter()
	selectItemByName(t, &m, "[srv2] shared")
	cfg := m.cfg()
	cfg.Clipboard.Source = "off"
	cfg.Snippets = []SnippetConfig{{Name: "Hello", Text: "HELLO_SRV2", Submit: true}}
	m.resolvedCfg = cfg

	next, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = next.(model)
	if !m.hasSnippetTargetSwitch() {
		t.Fatalf("same session name on different servers must enable target switcher")
	}
	if m.snippetTarget.server.cacheKey() != srv1.cacheKey() || !strings.Contains(m.snippetTarget.label(), "[srv1]") {
		t.Fatalf("initial target = %+v, want srv1", m.snippetTarget)
	}
	if !strings.Contains(m.snippetPreview, "ON-SRV1") {
		t.Fatalf("initial preview = %q, want ON-SRV1", m.snippetPreview)
	}

	var cmd tea.Cmd
	m, cmd = clickSnippetTarget(t, m, snippetTargetSelected)
	if cmd == nil {
		t.Fatalf("click Selected returned nil cmd")
	}
	next, _ = m.Update(cmd())
	m = next.(model)
	if m.snippetTarget.server.cacheKey() != srv2.cacheKey() || !strings.Contains(m.snippetTarget.label(), "[srv2]") {
		t.Fatalf("switched target = %+v, want srv2", m.snippetTarget)
	}
	if !strings.Contains(m.snippetPreview, "ON-SRV2") {
		t.Fatalf("switched preview = %q, want ON-SRV2", m.snippetPreview)
	}

	// Send Hello and confirm it lands only on srv2's "shared" pane.
	idx := findSnippetIndex(m, "Hello")
	if idx < 0 {
		t.Fatalf("Hello snippet not found in %v", m.items)
	}
	m.cursor = idx
	next, cmd = m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = next.(model)
	if cmd == nil {
		t.Fatalf("send returned nil cmd")
	}
	next, _ = m.Update(cmd())
	m = next.(model)
	waitPaneContains(t, srv2, "shared", "HELLO_SRV2")
	out1, _ := tmuxRunOutOn(srv1, "capture-pane", "-p", "-t", "shared", "-S", "-50")
	if strings.Contains(out1, "HELLO_SRV2") {
		t.Fatalf("snippet leaked to srv1:\n%s", out1)
	}
}

func TestSnippetTargetSwitchDiscardsStaleResults(t *testing.T) {
	withTestTmuxServer(t)
	if err := tmuxRun("new-session", "-d", "-s", "cur", "sh", "-c", "printf 'CUR-STALE\\n'; sleep 30"); err != nil {
		t.Fatalf("new cur: %v", err)
	}
	if err := tmuxRun("new-session", "-d", "-s", "sel", "sh", "-c", "printf 'SEL-STALE\\n'; sleep 30"); err != nil {
		t.Fatalf("new sel: %v", err)
	}
	waitPaneContains(t, getTmuxServer(), "cur", "CUR-STALE")
	waitPaneContains(t, getTmuxServer(), "sel", "SEL-STALE")

	m := newModel(false, false, false, true)
	m.width = 100
	m.height = 24
	m.src = srcDefault
	m.currentSession = "cur"
	m.items = []string{"cur", "sel"}
	m.refilter()
	selectItemByName(t, &m, "sel")
	cfg := m.cfg()
	cfg.Clipboard.Source = "off"
	cfg.Snippets = []SnippetConfig{{Name: "Ping", Text: "ping"}}
	m.resolvedCfg = cfg

	next, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = next.(model)

	// Trigger switch to Selected (gen N), then immediately switch back to Current (gen N+1).
	var staleCmd, freshCmd tea.Cmd
	m, staleCmd = clickSnippetTarget(t, m, snippetTargetSelected)
	staleGen := m.snippetGeneration
	m, freshCmd = clickSnippetTarget(t, m, snippetTargetCurrent)
	freshGen := m.snippetGeneration
	if freshGen <= staleGen {
		t.Fatalf("expected generation increment: stale=%d fresh=%d", staleGen, freshGen)
	}

	// Apply fresh result first, then delayed stale load + delayed stale clipboard result.
	next, _ = m.Update(freshCmd())
	m = next.(model)
	next, _ = m.Update(staleCmd())
	m = next.(model)
	if m.snippetTarget.session != "cur" || !strings.Contains(m.snippetPreview, "CUR-STALE") {
		t.Fatalf("stale target load overwrote current state: target=%+v preview=%q", m.snippetTarget, m.snippetPreview)
	}

	next, _ = m.Update(clipboardResultMsg{
		Generation: staleGen,
		Target:     paneTarget{session: "sel", paneID: "%999", server: getTmuxServer()},
		Text:       "STALE_CLIP",
	})
	m = next.(model)
	if findSnippetIndex(m, "Paste Clipboard: STALE_CLIP") >= 0 {
		t.Fatalf("stale clipboard result leaked into choices: %v", m.items)
	}
}

func TestSnippetTargetSwitchDisappearedTarget(t *testing.T) {
	withTestTmuxServer(t)
	if err := tmuxRun("new-session", "-d", "-s", "cur", "sleep", "30"); err != nil {
		t.Fatalf("new cur: %v", err)
	}
	if err := tmuxRun("new-session", "-d", "-s", "gone", "sleep", "30"); err != nil {
		t.Fatalf("new gone: %v", err)
	}

	m := newModel(false, false, false, true)
	m.width = 100
	m.height = 24
	m.src = srcDefault
	m.currentSession = "cur"
	m.items = []string{"cur", "gone"}
	m.refilter()
	selectItemByName(t, &m, "gone")
	cfg := m.cfg()
	cfg.Clipboard.Source = "off"
	cfg.Snippets = []SnippetConfig{{Name: "Ping", Text: "ping"}}
	m.resolvedCfg = cfg

	next, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = next.(model)

	// Kill "gone" before switching to it.
	if err := tmuxRun("kill-session", "-t", "gone"); err != nil {
		t.Fatalf("kill gone: %v", err)
	}
	var cmd tea.Cmd
	m, cmd = clickSnippetTarget(t, m, snippetTargetSelected)
	next, _ = m.Update(cmd())
	m = next.(model)
	if m.errText == "" {
		t.Fatalf("expected error when switching to disappeared target")
	}
	if m.snippetTarget.session != "cur" || m.snippetTargetKind != snippetTargetCurrent {
		t.Fatalf("failed switch must keep previous target: kind=%v target=%+v", m.snippetTargetKind, m.snippetTarget)
	}

	// Kill active target "cur" before sending.
	if err := tmuxRun("kill-session", "-t", "cur"); err != nil {
		t.Fatalf("kill cur: %v", err)
	}
	m.cursor = findSnippetIndex(m, "Ping")
	next, cmd = m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = next.(model)
	next, _ = m.Update(cmd())
	m = next.(model)
	if m.mode != modeSnippetSelect || !strings.Contains(m.errText, "send failed") {
		t.Fatalf("send to disappeared target should stay in picker with error, mode=%v err=%q", m.mode, m.errText)
	}
}

func TestSnippetTargetSwitchConsecutiveSendsSpaceKeepsEnterCloses(t *testing.T) {
	withTestTmuxServer(t)
	if err := tmuxRun("new-session", "-d", "-s", "cur", "sleep", "30"); err != nil {
		t.Fatalf("new cur: %v", err)
	}
	if err := tmuxRun("new-session", "-d", "-s", "sel", "cat"); err != nil {
		t.Fatalf("new sel: %v", err)
	}

	m := newModel(false, false, false, true)
	m.width = 100
	m.height = 24
	m.src = srcDefault
	m.currentSession = "cur"
	m.items = []string{"cur", "sel"}
	m.refilter()
	selectItemByName(t, &m, "sel")
	cfg := m.cfg()
	cfg.Clipboard.Source = "off"
	cfg.Snippets = []SnippetConfig{
		{Name: "One", Text: "FIRST_MSG", Submit: true},
		{Name: "Two", Text: "SECOND_MSG", Submit: true},
		{Name: "Three", Text: "THIRD_MSG", Submit: true},
	}
	m.resolvedCfg = cfg

	next, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = next.(model)
	var cmd tea.Cmd
	m, cmd = clickSnippetTarget(t, m, snippetTargetSelected)
	next, _ = m.Update(cmd())
	m = next.(model)

	// Space sends FIRST_MSG and keeps picker open.
	m.cursor = findSnippetIndex(m, "One")
	next, cmd = m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = next.(model)
	msg1 := cmd().(snippetSendMsg)
	if msg1.closeAfter {
		t.Fatalf("Space must keep snippet picker open")
	}
	next, _ = m.Update(msg1)
	m = next.(model)
	if m.mode != modeSnippetSelect {
		t.Fatalf("mode after Space send = %v, want modeSnippetSelect", m.mode)
	}
	waitPaneContains(t, getTmuxServer(), "sel", "FIRST_MSG")

	// Consecutive Space sends SECOND_MSG and still keeps picker open.
	m.cursor = findSnippetIndex(m, "Two")
	next, cmd = m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = next.(model)
	msg2 := cmd().(snippetSendMsg)
	next, _ = m.Update(msg2)
	m = next.(model)
	if m.mode != modeSnippetSelect {
		t.Fatalf("mode after second Space send = %v, want modeSnippetSelect", m.mode)
	}
	waitPaneContains(t, getTmuxServer(), "sel", "SECOND_MSG")

	// Enter sends THIRD_MSG and returns tea.Quit.
	m.cursor = findSnippetIndex(m, "Three")
	next, cmd = m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(model)
	msg3 := cmd().(snippetSendMsg)
	if !msg3.closeAfter {
		t.Fatalf("Enter must close snippet picker after send")
	}
	_, quitCmd := m.Update(msg3)
	if quitCmd == nil {
		t.Fatalf("expected tea.Quit cmd after Enter send")
	}
	if _, ok := quitCmd().(tea.QuitMsg); !ok {
		t.Fatalf("expected tea.QuitMsg after Enter send")
	}
	waitPaneContains(t, getTmuxServer(), "sel", "THIRD_MSG")
}

func TestSnippetTargetSwitchPreservedAcrossNoteReturnFrame(t *testing.T) {
	withTestTmuxServer(t)
	if err := tmuxRun("new-session", "-d", "-s", "cur", "sleep", "30"); err != nil {
		t.Fatalf("new cur: %v", err)
	}
	if err := tmuxRun("new-session", "-d", "-s", "sel", "sleep", "30"); err != nil {
		t.Fatalf("new sel: %v", err)
	}

	m := newModel(false, false, false, true)
	m.width = 100
	m.height = 24
	m.src = srcDefault
	m.currentSession = "cur"
	m.items = []string{"cur", "sel"}
	m.refilter()
	selectItemByName(t, &m, "sel")
	cfg := m.cfg()
	cfg.Clipboard.Source = "off"
	cfg.Snippets = []SnippetConfig{{Name: "Ping", Text: "ping"}}
	m.resolvedCfg = cfg

	next, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = next.(model)
	var cmd tea.Cmd
	m, cmd = clickSnippetTarget(t, m, snippetTargetSelected)
	next, _ = m.Update(cmd())
	m = next.(model)

	next, _ = m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlL})
	m = next.(model)
	if m.mode != modeSessionNote {
		t.Fatalf("expected modeSessionNote, got %v", m.mode)
	}
	next, _ = m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(model)
	if m.mode != modeSnippetSelect {
		t.Fatalf("expected return to modeSnippetSelect, got %v", m.mode)
	}
	if m.snippetTargetKind != snippetTargetSelected || m.snippetTarget.session != "sel" || !m.hasSnippetTargetSwitch() {
		t.Fatalf("return frame lost target switch state: kind=%v target=%+v cur=%+v sel=%+v", m.snippetTargetKind, m.snippetTarget, m.snippetCurrentOpt, m.snippetSelectedOpt)
	}
}

func TestSnippetSendAfterLeavingPickerIsStillReported(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	m := newModel(false, false, false, true)
	m.mode = modeList
	m.snippetGeneration = 2
	m.loading = true

	next, cmd := m.Update(snippetSendMsg{
		generation: 1,
		target:     paneTarget{session: "old", paneID: "%1"},
		snippet:    SnippetConfig{Name: "Ping", Text: "ping-after-leave"},
		closeAfter: true,
	})
	got := next.(model)
	if got.loading || got.sendConfirm != "sent Ping to old" || !slices.Contains(got.inputHistory, "ping-after-leave") {
		t.Fatalf("late send lost: loading=%v confirm=%q history=%v", got.loading, got.sendConfirm, got.inputHistory)
	}
	if cmd == nil {
		t.Fatal("expected confirmation clear tick")
	}
	if _, ok := cmd().(tea.QuitMsg); ok {
		t.Fatal("late send must not quit after the picker was left")
	}

	next, _ = got.Update(snippetSendMsg{generation: 1, err: errors.New("pane gone")})
	if errText := next.(model).errText; !strings.Contains(errText, "pane gone") {
		t.Fatalf("late send failure hidden: %q", errText)
	}
}

func TestSnippetTargetSwitchFailureResumesClipboardRead(t *testing.T) {
	m := newModel(false, false, false, true)
	m.mode = modeSnippetSelect
	m.snippetGeneration = 3
	m.snippetTargetLoading = true
	m.snippetClipboardPending = true
	m.snippetTarget = paneTarget{session: "cur", paneID: "%1"}

	next, cmd := m.Update(snippetTargetLoadedMsg{generation: 3, err: errors.New("gone")})
	if got := next.(model); got.snippetTargetLoading || got.errText != "gone" || cmd == nil {
		t.Fatalf("failed switch must re-read the clipboard: loading=%v err=%q cmd=%v", got.snippetTargetLoading, got.errText, cmd != nil)
	}
}

func snippetNames(snippets []SnippetConfig) []string {
	out := make([]string, len(snippets))
	for i, s := range snippets {
		out[i] = s.Name
	}
	return out
}

func snippetIndexByName(snippets []SnippetConfig, name string) int {
	for i, s := range snippets {
		if s.Name == name {
			return i
		}
	}
	return -1
}

func TestBuildSnippetChoicesShellOrderingAndPreservesFavorites(t *testing.T) {
	withCleanCacheEnv(t)
	target := paneTarget{session: "work", paneID: "%1", command: "zsh", path: "/repos/shell-a"}
	cfg := Config{
		Snippets: append([]SnippetConfig{
			{Name: "User Fav First", Text: "fav-one", Favorite: true},
			{Name: "User Fav Second", Text: "fav-two", Favorite: true},
			{Name: "Build", Text: "go build"},
			{Name: "Lint", Text: "go vet"},
			{Name: "Check", Text: "go test"},
		}, defaultSnippets()...),
	}
	watchOpt := defaultConfig.toWatchingConfig().compilePatterns()

	// Usage counts break ties inside each tier without violating user favorites.
	appendScopedPromptHistory(target.path, target.command, "fav-two")
	appendScopedPromptHistory(target.path, target.command, "fav-one")
	appendScopedPromptHistory(target.path, target.command, "fav-two")
	appendScopedPromptHistory(target.path, target.command, "go test")
	appendScopedPromptHistory(target.path, target.command, "go build")
	appendScopedPromptHistory(target.path, target.command, "go test")

	choices, state := buildSnippetChoices(target, "FAIL: TestParser\n", agentEvent{Agent: "codex", Conversation: "conv-123", Cwd: target.path}, srcDefault, cfg, watchOpt, nil)
	if state != snippetStateShell {
		t.Fatalf("state = %v, want snippetStateShell", state)
	}

	favTwo := snippetIndexByName(choices, "User Fav Second")
	favOne := snippetIndexByName(choices, "User Fav First")
	resumeThis := snippetIndexByName(choices, "Resume this Codex conversation")
	resumeCodex := snippetIndexByName(choices, "Resume latest Codex in this directory")
	resumeClaude := snippetIndexByName(choices, "Resume latest Claude in this directory")
	fixIdx := snippetIndexByName(choices, "Fix: TestParser")
	noteIdx := snippetIndexByName(choices, sessionNoteSnippet)
	ctrlC := snippetIndexByName(choices, "Ctrl-C")
	checkIdx := snippetIndexByName(choices, "Check")
	buildIdx := snippetIndexByName(choices, "Build")
	lintIdx := snippetIndexByName(choices, "Lint")

	if favTwo != 0 || favOne != 1 {
		t.Fatalf("user favorites should be first ordered by usage, got: %v", snippetNames(choices[:min(8, len(choices))]))
	}
	if !(favOne < resumeThis && resumeThis < resumeCodex && resumeCodex < resumeClaude && resumeClaude < fixIdx && fixIdx < noteIdx && noteIdx < ctrlC) {
		t.Fatalf("unexpected shell order: fav1=%d resumeThis=%d resumeCodex=%d resumeClaude=%d fix=%d note=%d ctrlC=%d\nall=%v",
			favOne, resumeThis, resumeCodex, resumeClaude, fixIdx, noteIdx, ctrlC, snippetNames(choices))
	}
	if !(checkIdx < buildIdx && buildIdx < lintIdx) {
		t.Fatalf("expected non-favorite usage + original tie order (Check < Build < Lint), got check=%d build=%d lint=%d", checkIdx, buildIdx, lintIdx)
	}
}

func TestSnippetHistoryIsolatedAcrossTargetsAndNoGlobalLeak(t *testing.T) {
	withCleanCacheEnv(t)
	watchOpt := defaultConfig.toWatchingConfig().compilePatterns()
	cfg := Config{Snippets: defaultSnippets()}

	shellA := paneTarget{session: "a", paneID: "%1", command: "zsh", path: "/repos/one"}
	shellB := paneTarget{session: "b", paneID: "%2", command: "zsh", path: "/repos/two"}
	agentA := paneTarget{session: "a", paneID: "%3", command: "claude", path: "/repos/one"}

	appendScopedPromptHistory(shellA.path, shellA.command, "only-shell-a")
	appendScopedPromptHistory(shellB.path, shellB.command, "only-shell-b")
	appendScopedPromptHistory(agentA.path, agentA.command, "only-agent-a")

	// Global history must not leak into target choices.
	globalHist := []string{"global-secret-prompt"}

	choicesA, _ := buildSnippetChoices(shellA, "", agentEvent{}, srcDefault, cfg, watchOpt, nil)
	namesA := snippetNames(choicesA)
	if !slices.Contains(namesA, "Recent: only-shell-a") {
		t.Fatalf("shellA missing its own recent prompt: %v", namesA)
	}
	for _, forbidden := range []string{"Recent: only-shell-b", "Recent: only-agent-a", "Recent: global-secret-prompt"} {
		if slices.Contains(namesA, forbidden) {
			t.Fatalf("shellA leaked %q: %v", forbidden, namesA)
		}
	}

	choicesAgent, _ := buildSnippetChoices(agentA, "", agentEvent{}, srcDefault, cfg, watchOpt, nil)
	namesAgent := snippetNames(choicesAgent)
	if !slices.Contains(namesAgent, "Recent: only-agent-a") {
		t.Fatalf("agentA missing its own recent prompt: %v", namesAgent)
	}
	if slices.Contains(namesAgent, "Recent: only-shell-a") || slices.Contains(namesAgent, "Recent: only-shell-b") {
		t.Fatalf("agentA leaked shell history: %v", namesAgent)
	}

	// Missing path must never fall back to global inputHistory.
	noPath := paneTarget{session: "c", paneID: "%4", command: "zsh", path: ""}
	if got := snippetHistoryForTarget(noPath); got != nil {
		t.Fatalf("expected nil history for empty path, got %v", got)
	}
	_ = globalHist
}

func TestBuildSnippetChoicesAgentStatesOrdering(t *testing.T) {
	withCleanCacheEnv(t)
	watchOpt := defaultConfig.toWatchingConfig().compilePatterns()
	cfg := Config{Snippets: defaultSnippets()}
	target := paneTarget{session: "dev", paneID: "%5", command: "claude", path: "/repos/agent"}

	// Running agent: Explain status / Inspect error ahead of Continue.
	running, state := buildSnippetChoices(target, "working on files...", agentEvent{}, srcDefault, cfg, watchOpt, nil)
	if state != snippetStateAgentRunning {
		t.Fatalf("running state = %v, want snippetStateAgentRunning", state)
	}
	if running[0].Name != "Explain status" || running[1].Name != "Inspect error" {
		t.Fatalf("running agent top choices = %v, want Explain status, Inspect error first", snippetNames(running[:min(5, len(running))]))
	}

	// Waiting for answer: Continue / Review changes / Run tests / Explain status / Inspect error.
	answer, state := buildSnippetChoices(target, "done", agentEvent{Agent: "claude", State: "answer needed"}, srcWaiting, cfg, watchOpt, nil)
	if state != snippetStateAgentAnswer {
		t.Fatalf("answer state = %v, want snippetStateAgentAnswer", state)
	}
	wantAnswerTop := []string{"Continue", "Review changes", "Run tests", "Explain status", "Inspect error"}
	for i, want := range wantAnswerTop {
		if answer[i].Name != want {
			t.Fatalf("answer[%d] = %q, want %q (all top: %v)", i, answer[i].Name, want, snippetNames(answer[:min(8, len(answer))]))
		}
	}
	if snippetIndexByName(answer, "Mark agent reviewed") < 0 || snippetIndexByName(answer, "Snooze agent 10m") < 0 {
		t.Fatalf("waiting answer missing review/snooze actions: %v", snippetNames(answer))
	}

	// Error agent: Inspect error before Continue.
	errChoices, state := buildSnippetChoices(target, "panic: boom", agentEvent{Agent: "claude", State: "error"}, srcWaiting, cfg, watchOpt, nil)
	if state != snippetStateAgentAnswer {
		t.Fatalf("error state = %v, want snippetStateAgentAnswer", state)
	}
	if errChoices[0].Name != "Inspect error" {
		t.Fatalf("error agent first choice = %q, want Inspect error (top: %v)", errChoices[0].Name, snippetNames(errChoices[:min(5, len(errChoices))]))
	}

	// User Favorite still precedes built-in state actions when not high risk.
	cfgWithFav := Config{Snippets: append([]SnippetConfig{{Name: "My Status", Text: "custom status", Favorite: true}}, defaultSnippets()...)}
	withFav, _ := buildSnippetChoices(target, "working...", agentEvent{}, srcDefault, cfgWithFav, watchOpt, nil)
	if withFav[0].Name != "My Status" || withFav[1].Name != "Explain status" {
		t.Fatalf("user favorite should beat built-in running order, got %v", snippetNames(withFav[:min(4, len(withFav))]))
	}
}

func TestApprovalGuardDefaultInspectionAndDemotesHighRisk(t *testing.T) {
	withCleanCacheEnv(t)
	watchOpt := defaultConfig.toWatchingConfig().compilePatterns()
	cfg := Config{
		Snippets: append([]SnippetConfig{
			{Name: "Fav Approve", Text: "y", Submit: true, Favorite: true},
			{Name: "Fav Interrupt", Keys: []string{"C-c"}, Favorite: true},
			{Name: "Safe Custom", Text: "git diff", Favorite: true},
		}, defaultSnippets()...),
	}
	target := paneTarget{session: "dev", paneID: "%9", command: "claude", path: "/repos/approval"}
	preview := "Allow tool bash to run rm -rf build/? [y/N]"
	event := agentEvent{Agent: "claude", State: "approval needed"}

	choices, state := buildSnippetChoices(target, preview, event, srcWaiting, cfg, watchOpt, nil)
	if state != snippetStateAgentApproval {
		t.Fatalf("state = %v, want snippetStateAgentApproval", state)
	}
	if !choices[0].Inspect || choices[0].Name != inspectApprovalSnippet {
		t.Fatalf("choices[0] = %#v, want Inspect approval action first", choices[0])
	}
	if choices[1].Name != "Safe Custom" {
		t.Fatalf("choices[1] = %q, want safe user favorite after Inspect", choices[1].Name)
	}

	reviewIdx := snippetIndexByName(choices, "Mark agent reviewed")
	explainIdx := snippetIndexByName(choices, "Explain status")
	quickNIdx := snippetIndexByName(choices, "Quick Response: n")
	noteIdx := snippetIndexByName(choices, sessionNoteSnippet)
	favApproveIdx := snippetIndexByName(choices, "Fav Approve")
	favInterruptIdx := snippetIndexByName(choices, "Fav Interrupt")
	ctrlDIdx := snippetIndexByName(choices, "Ctrl-D")
	ctrlZIdx := snippetIndexByName(choices, "Ctrl-Z")

	if !(reviewIdx > 0 && explainIdx > 0 && quickNIdx > 0 && noteIdx > quickNIdx) {
		t.Fatalf("safe approval order unexpected: review=%d explain=%d quickN=%d note=%d", reviewIdx, explainIdx, quickNIdx, noteIdx)
	}
	for _, risk := range []struct {
		name string
		idx  int
	}{
		{"Fav Approve", favApproveIdx},
		{"Fav Interrupt", favInterruptIdx},
		{"Ctrl-D", ctrlDIdx},
		{"Ctrl-Z", ctrlZIdx},
	} {
		if risk.idx <= noteIdx {
			t.Fatalf("high-risk snippet %q (idx=%d) must be demoted below session note (idx=%d)", risk.name, risk.idx, noteIdx)
		}
	}

	// Category switching keeps Inspect at index 0 in Quick and Agent.
	quick := filterSnippetsByCategory(choices, "Quick")
	if len(quick) == 0 || !quick[0].Inspect {
		t.Fatalf("Quick category must keep Inspect first, got %v", snippetNames(quick))
	}
	agentCat := filterSnippetsByCategory(choices, "Agent")
	if len(agentCat) == 0 || !agentCat[0].Inspect {
		t.Fatalf("Agent category must keep Inspect first, got %v", snippetNames(agentCat))
	}
}

func TestApprovalGuardHandlesNonAgentYesNoPrompt(t *testing.T) {
	withCleanCacheEnv(t)
	watchOpt := defaultConfig.toWatchingConfig().compilePatterns()
	cfg := Config{Snippets: defaultSnippets()}
	target := paneTarget{session: "ops", paneID: "%10", command: "bash", path: "/repos/ops"}

	choices, state := buildSnippetChoices(target, "Delete temporary files? [y/N]", agentEvent{}, srcDefault, cfg, watchOpt, nil)
	if state != snippetStateShell {
		t.Fatalf("non-agent state = %v, want snippetStateShell", state)
	}
	if !choices[0].Inspect {
		t.Fatalf("non-agent [y/N] prompt must still default to Inspect, got %v", snippetNames(choices[:min(5, len(choices))]))
	}
	yIdx := snippetIndexByName(choices, "Quick Response: y")
	ctrlCIdx := snippetIndexByName(choices, "Ctrl-C")
	noteIdx := snippetIndexByName(choices, sessionNoteSnippet)
	if yIdx <= noteIdx || ctrlCIdx <= noteIdx {
		t.Fatalf("expected y (%d) and Ctrl-C (%d) demoted below note (%d)", yIdx, ctrlCIdx, noteIdx)
	}
}

func TestApprovalGuardGamepadYAWithRealTmux(t *testing.T) {
	withCleanCacheEnv(t)
	withTestTmuxServer(t)
	if err := tmuxRun("new-session", "-d", "-s", "appr", "sh", "-c", "printf 'Allow dangerous command? [y/N]\\n'; cat"); err != nil {
		t.Fatalf("new-session: %v", err)
	}
	waitPaneContains(t, getTmuxServer(), "appr", "[y/N]")

	paneID, err := tmuxRunOut("display-message", "-p", "-t", "appr", "#{pane_id}")
	if err != nil {
		t.Fatalf("pane_id: %v", err)
	}
	paneID = strings.TrimSpace(paneID)
	event := agentEvent{Agent: "claude", State: "approval needed", At: time.Now()}
	if err := writePaneAgentEvent(getTmuxServer(), paneID, event); err != nil {
		t.Fatalf("writePaneAgentEvent: %v", err)
	}

	m := newModel(false, false, false, true)
	m.width = 100
	m.height = 24
	m.src = srcWaiting
	m.items = []string{"appr · claude · approval needed\tappr\t" + paneID}
	m.refilter()
	cfg := m.cfg()
	cfg.Clipboard.Source = "off"
	cfg.Snippets = append([]SnippetConfig{{Name: "Approve Yes", Text: "y", Submit: true}}, defaultSnippets()...)
	m.resolvedCfg = cfg

	// Open picker (gamepad Y / Space).
	next, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = next.(model)
	if m.mode != modeSnippetSelect || len(m.snippetChoices) == 0 || !m.snippetChoices[0].Inspect {
		t.Fatalf("picker did not default to Inspect: mode=%v top=%v", m.mode, snippetNames(m.snippetChoices[:min(3, len(m.snippetChoices))]))
	}
	if !strings.Contains(m.View(), "approval") {
		t.Fatalf("snippet view should indicate approval state:\n%s", m.View())
	}

	// Pressing Y (Space) repeatedly keeps picker open and sends nothing.
	next, cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = next.(model)
	if m.mode != modeSnippetSelect || cmd == nil || m.loading {
		t.Fatalf("Space on Inspect should stay in picker without sending: mode=%v loading=%v cmd=%v", m.mode, m.loading, cmd != nil)
	}
	if !strings.Contains(m.sendConfirm, "inspecting approval request") {
		t.Fatalf("expected inspect confirmation, got %q", m.sendConfirm)
	}

	// Pressing A (Enter) focuses the pane and quits without sending keys.
	next, cmd = m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(model)
	if cmd == nil {
		t.Fatal("Enter on Inspect should return tea.Quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("Enter on Inspect returned non-Quit msg")
	}
	if m.result != "appr" || m.resultPaneID != paneID {
		t.Fatalf("Enter on Inspect result=(%q,%q), want (appr,%s)", m.result, m.resultPaneID, paneID)
	}
	paneText, err := tmuxRunOut("capture-pane", "-p", "-t", paneID)
	if err != nil {
		t.Fatalf("capture-pane: %v", err)
	}
	if strings.Contains(paneText, "\ny\n") || strings.HasSuffix(strings.TrimSpace(paneText), "y") {
		t.Fatalf("unexpected 'y' sent to pane during Inspect:\n%s", paneText)
	}

	beforeYCount := strings.Count(paneText, "y")

	// Explicit selection of demoted "Approve Yes" does send 'y' to the pane.
	yesIdx := snippetIndexByName(m.snippetChoices, "Approve Yes")
	if yesIdx <= 0 {
		t.Fatalf("Approve Yes missing or not demoted: idx=%d", yesIdx)
	}
	m.cursor = yesIdx
	next, cmd = m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = next.(model)
	if cmd == nil {
		t.Fatal("expected send cmd for explicit selection")
	}
	msg := cmd().(snippetSendMsg)
	if msg.err != nil {
		t.Fatalf("explicit send failed: %v", msg.err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		afterText, err := tmuxRunOut("capture-pane", "-p", "-t", paneID)
		if err == nil && strings.Count(afterText, "y") > beforeYCount {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("explicit 'Approve Yes' did not deliver 'y' to pane; before=%q after=%q", paneText, afterText)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestSnippetSendAndActionSendRecordScopedHistoryForShell(t *testing.T) {
	withCleanCacheEnv(t)
	m := newModel(false, false, false, true)
	target := paneTarget{session: "dev", paneID: "%1", command: "zsh", path: "/repos/shell-hist"}

	next, _ := m.Update(actionSendDoneMsg{target: target, text: "echo from-action", submit: true})
	m = next.(model)
	next, _ = m.Update(snippetSendMsg{target: target, snippet: SnippetConfig{Name: "S", Text: "echo from-snippet"}})
	m = next.(model)

	got := scopedPromptHistory(target.path, target.command)
	if !slices.Equal(got, []string{"echo from-action", "echo from-snippet"}) {
		t.Fatalf("scoped shell history = %v, want both shell sends", got)
	}
}

func TestApprovalPromptMatchesWholeWords(t *testing.T) {
	if previewHasApprovalPrompt("done\n⏵⏵ bypass permissions on (shift+tab to cycle)\n3 hosts allowed") {
		t.Fatal("status footer treated as an approval request")
	}
	if !previewHasApprovalPrompt("Claude needs your permission\n") {
		t.Fatal("permission request not detected")
	}
}

func TestSnippetSendBlockedWhenApprovalAppearsAfterOpen(t *testing.T) {
	withCleanCacheEnv(t)
	withTestTmuxServer(t)
	if err := tmuxRun("new-session", "-d", "-s", "late", "sh", "-c", "printf 'Continue? [y/N]\\n'; cat"); err != nil {
		t.Fatalf("new-session: %v", err)
	}
	waitPaneContains(t, getTmuxServer(), "late", "[y/N]")
	target, err := resolvePaneTargetOn("=late:", getTmuxServer())
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	snippet := SnippetConfig{Name: "S", Text: "late-send", Submit: true}

	msg := snippetSendCmd(1, target, snippet, false, false, WatchingConfig{})().(snippetSendMsg)
	if msg.err == nil || !strings.Contains(msg.err.Error(), "approval request appeared") {
		t.Fatalf("unguarded picker sent into an approval prompt: %v", msg.err)
	}
	if text, err := tmuxRunOut("capture-pane", "-p", "-t", target.paneID); err != nil || strings.Contains(text, "late-send") {
		t.Fatalf("blocked send reached the pane: %q, %v", text, err)
	}
	msg = snippetSendCmd(1, target, snippet, false, true, WatchingConfig{})().(snippetSendMsg)
	if msg.err != nil {
		t.Fatalf("explicit send from a guarded picker failed: %v", msg.err)
	}
}

// Approval screens as the agents draw them: none has a [y/N] marker, and the
// Codex one has no permission/approve/allow word either.
var agentApprovalMenus = map[string]string{
	"codex command": `  Would you like to run the following command?

  $ rm -rf build

› 1. Yes, proceed (y)
  2. Yes, and don't ask again for commands that start with rm (p)
  3. No, and tell Codex what to do differently (esc)

  Press enter to confirm or esc to cancel`,
	"claude bash": `│ Bash command                                  │
│   rm -rf build                                │
│ Do you want to proceed?                       │
│ ❯ 1. Yes                                      │
│   2. Yes, and don't ask again for rm commands │
│   3. No, and tell Claude what to do (esc)     │
╰───────────────────────────────────────────────╯`,
}

func TestAgentApprovalMenusAreGuarded(t *testing.T) {
	target := paneTarget{session: "dev", paneID: "%1", command: "codex", path: "/repos/menu"}
	for name, menu := range agentApprovalMenus {
		state := classifySnippetTargetState(target, menu, agentEvent{}, WatchingConfig{Commands: []string{"codex"}}, srcWaiting)
		if state != snippetStateAgentApproval {
			t.Errorf("%s: state=%v, want approval needed", name, state.label())
		}
	}
	if previewHasApprovalPrompt("Plan:\n1. Update the docs\n2. Yes, that is all") {
		t.Error("ordinary numbered list treated as an approval menu")
	}
}

func TestAgentApprovalMenuGamepadYASendsNothing(t *testing.T) {
	for name, menu := range agentApprovalMenus {
		t.Run(name, func(t *testing.T) {
			withCleanCacheEnv(t)
			withTestTmuxServer(t)
			file := filepath.Join(t.TempDir(), "menu")
			if err := os.WriteFile(file, []byte(menu+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := tmuxRun("new-session", "-d", "-s", "menu", "sh", "-c", "cat "+shellQuote(file)+"; exec cat"); err != nil {
				t.Fatalf("new-session: %v", err)
			}
			waitPaneContains(t, getTmuxServer(), "menu", "1. Yes")
			target, err := resolvePaneTargetOn("=menu:", getTmuxServer())
			if err != nil {
				t.Fatalf("resolve: %v", err)
			}

			m := newModel(false, false, false, true)
			m.width, m.height = 100, 24
			m.src = srcWaiting
			m.items = []string{"menu\tmenu\t" + target.paneID}
			m.refilter()
			cfg := m.cfg()
			cfg.Clipboard.Source = "off"
			cfg.Snippets = defaultSnippets()
			m.resolvedCfg = cfg
			m.watchOpt.Commands = append(m.watchOpt.Commands, target.command)

			next, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
			m = next.(model)
			if len(m.snippetChoices) == 0 || !m.snippetChoices[0].Inspect {
				t.Fatalf("picker did not default to Inspect: %v", snippetNames(m.snippetChoices))
			}
			next, _ = m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
			m = next.(model)
			next, cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
			m = next.(model)
			if m.loading || cmd == nil {
				t.Fatalf("Y/A on the default entry started a send")
			}
			if _, ok := cmd().(tea.QuitMsg); !ok {
				t.Fatal("Enter on Inspect should only quit to the pane")
			}
			if text, err := tmuxRunOut("capture-pane", "-p", "-t", target.paneID); err != nil || strings.Contains(text, "continue") {
				t.Fatalf("keys reached the approval menu: %q, %v", text, err)
			}
		})
	}
}
