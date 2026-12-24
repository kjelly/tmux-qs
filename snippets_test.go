package main

import (
	"slices"
	"strings"
	"testing"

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

	forward := []string{"Quick", "Blocks", "Agent", "All"}
	for _, want := range forward {
		next, cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}})
		m = next.(model)
		if cmd != nil {
			t.Fatalf("pressing ] returned unexpected cmd: %v", cmd)
		}
		if m.snippetCategory != want {
			t.Fatalf("after ], category = %q, want %q", m.snippetCategory, want)
		}
		if m.input.Value() != "" {
			t.Fatalf("after ], input = %q, want empty", m.input.Value())
		}
		if m.snippetTarget != wantTarget {
			t.Fatalf("after ], target = %+v, want %+v", m.snippetTarget, wantTarget)
		}
	}

	backward := []string{"Agent", "Blocks", "Quick", "All"}
	for _, want := range backward {
		next, cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'['}})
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
