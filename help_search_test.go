package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func runeKey(s string) tea.KeyPressMsg { return tea.KeyPressMsg{Code: []rune(s)[0], Text: s} }

func sendKeys(t *testing.T, m model, msgs ...tea.Msg) model {
	t.Helper()
	for _, msg := range msgs {
		next, _ := m.Update(msg)
		m = next.(model)
	}
	return m
}

func newHelpModel(t *testing.T, width, height int, bindings map[string][]string) model {
	t.Helper()
	withCleanCacheEnv(t)
	m := newModel()
	m.width, m.height = width, height
	m.resolvedCfg.Keybindings = bindings
	m.keymap = buildKeymap(m.resolvedCfg)
	return m
}

func allHelpText(m model) string {
	m.width = 0 // no wrapping
	m.helpInput.SetValue("")
	var lines []string
	for i := range helpCategories {
		m.helpCategory = i
		lines = append(lines, m.helpLines()...)
	}
	return strings.Join(lines, "\n")
}

func TestHelpFirstScreenCoversBasics(t *testing.T) {
	for _, size := range [][2]int{{80, 16}, {40, 16}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m := sendKeys(t, newHelpModel(t, size[0], size[1], nil), runeKey("?"))
			view := stripANSIForPTY(m.View().Content)
			lines := strings.Split(view, "\n")
			if len(lines) != size[1] {
				t.Fatalf("got %d lines, want %d", len(lines), size[1])
			}
			for _, line := range lines {
				if lipgloss.Width(line) > size[0] {
					t.Errorf("line too wide: %q", line)
				}
			}
			joined := strings.Join(strings.Fields(view), " ")
			for _, want := range []string{
				"[/ Search]", "[Basics] Agent Sessions Git Vim Advanced", "Esc close",
				"Search this list", "Switch to the selected row", "Back; exits only from first list",
				"Your workspace now; Space opens its snippets", "The > row; Enter and [Actions] use it",
				"Page 1/",
			} {
				if !strings.Contains(joined, want) {
					t.Errorf("first screen lacks %q:\n%s", want, view)
				}
			}
		})
	}
}

func TestHelpOpensCategoryForScreen(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode uiMode
		src  sourceKind
		want int
	}{
		{"sessions", modeList, srcDefault, helpBasics},
		{"waiting", modeList, srcWaiting, helpAgent},
		{"cleanup", modeList, srcCleanup, helpSessions},
		{"snippets", modeSnippetSelect, srcDefault, helpAgent},
		{"branches", modeBranch, srcDefault, helpGit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newHelpModel(t, 80, 16, nil)
			m.mode, m.src = tc.mode, tc.src
			m.openHelp()
			if m.helpCategory != tc.want {
				t.Fatalf("category = %d, want %d", m.helpCategory, tc.want)
			}
		})
	}
}

func TestHelpCategorySwitching(t *testing.T) {
	m := sendKeys(t, newHelpModel(t, 80, 16, nil), runeKey("?"))
	last := len(helpCategories) - 1
	for _, step := range []struct {
		key  tea.KeyPressMsg
		want int
	}{
		{tea.KeyPressMsg{Code: tea.KeyTab}, 1},
		{tea.KeyPressMsg{Code: tea.KeyRight}, 2},
		{runeKey("]"), 3},
		{runeKey("["), 2},
		{tea.KeyPressMsg{Code: tea.KeyLeft}, 1},
		{tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}, 0},
		{tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}, last},
		{tea.KeyPressMsg{Code: tea.KeyTab}, 0},
	} {
		m = sendKeys(t, m, tea.KeyPressMsg{Code: tea.KeyDown}, step.key)
		if m.helpCategory != step.want || m.helpOffset != 0 {
			t.Fatalf("after %q: category=%d offset=%d, want %d/0", step.key, m.helpCategory, m.helpOffset, step.want)
		}
	}
}

func TestHelpMouseMatchesText(t *testing.T) {
	for _, width := range []int{80, 40, 30} {
		m := sendKeys(t, newHelpModel(t, width, 16, nil), runeKey("?"))
		for i, category := range helpCategories {
			lines := strings.Split(stripANSIForPTY(m.View().Content), "\n")
			found := false
			for row := 1; row <= m.helpTabRows(); row++ {
				x := strings.Index(lines[row], category.name)
				if x < 0 {
					continue
				}
				found = true
				m, _ = clickAt(m, x+len(category.name)-1, row)
				if m.helpCategory != i {
					t.Fatalf("width %d: click on %s chose %d", width, category.name, m.helpCategory)
				}
			}
			if !found {
				t.Fatalf("width %d: tab %s not shown", width, category.name)
			}
		}

		// The body and the space beside the button are not targets.
		body, _ := clickAt(m, 4, m.helpTabRows()+1)
		beside, _ := clickAt(m, 2+len("[/ Search]"), 0)
		if body.helpSearching || body.helpCategory != m.helpCategory || beside.helpSearching {
			t.Fatalf("width %d: click outside the targets changed Help", width)
		}
		m, _ = clickAt(m, 2, 0)
		if !m.helpSearching || m.mode != modeHelp {
			t.Fatalf("width %d: click on the button did not start the search", width)
		}
	}
}

func TestHelpSearch(t *testing.T) {
	m := newHelpModel(t, 80, 16, nil)
	m.input.SetValue("query")
	m = sendKeys(t, m, runeKey("?"), runeKey("/"), runeKey("REMOTE"),
		tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}, runeKey("browser"))
	view := stripANSIForPTY(m.View().Content)
	if !strings.Contains(view, "Search: REMOTE browser") || !strings.Contains(view, "Git:") ||
		!strings.Contains(view, "Alt-o") || strings.Contains(view, "Agent:") {
		t.Fatalf("search should show only the Git match:\n%s", view)
	}

	// "?" and j are text; Backspace deletes.
	m = sendKeys(t, m, runeKey("?"), runeKey("j"))
	if m.mode != modeHelp || m.helpQuery() != "REMOTE browser?j" {
		t.Fatalf("mode=%v query=%q", m.mode, m.helpQuery())
	}
	if view := m.View().Content; !strings.Contains(view, "No help matches") {
		t.Fatalf("missing empty result:\n%s", view)
	}
	m = sendKeys(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace}, tea.KeyPressMsg{Code: tea.KeyBackspace})

	// Enter keeps the results, Esc clears them, the next Esc closes Help.
	m = sendKeys(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.helpSearching || m.helpQuery() != "REMOTE browser" {
		t.Fatalf("Enter: searching=%v query=%q", m.helpSearching, m.helpQuery())
	}
	m = sendKeys(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.mode != modeHelp || m.helpQuery() != "" || m.helpCategory != helpBasics {
		t.Fatalf("Esc 1: mode=%v query=%q category=%d", m.mode, m.helpQuery(), m.helpCategory)
	}
	m = sendKeys(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.mode != modeList || m.input.Value() != "query" {
		t.Fatalf("Esc 2: mode=%v input=%q", m.mode, m.input.Value())
	}

	// A new visit starts without the old search; Tab leaves a search.
	m = sendKeys(t, m, runeKey("?"), runeKey("/"), runeKey("pane"))
	m.scrollHelp(3)
	m = sendKeys(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	if m.helpSearching || m.helpQuery() != "" || m.helpOffset != 0 || m.helpCategory != helpAgent {
		t.Fatalf("Tab: searching=%v query=%q offset=%d category=%d", m.helpSearching, m.helpQuery(), m.helpOffset, m.helpCategory)
	}
}

// The textinput's own clipboard paste answers with a private message, which
// Update would hand to the screen behind Help. Help search must not start it.
func TestHelpSearchPasteStaysInHelp(t *testing.T) {
	m := newHelpModel(t, 80, 16, nil)
	m = sendKeys(t, m, runeKey("?"), runeKey("/"))
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	if cmd != nil {
		t.Fatal("Ctrl-v in Help search started a clipboard read")
	}

	// A terminal paste arrives as keys and still fills the search.
	m = sendKeys(t, m, tea.PasteMsg{Content: "remote"})
	if m.helpQuery() != "remote" || m.input.Value() != "" {
		t.Fatalf("query=%q input=%q", m.helpQuery(), m.input.Value())
	}
}

func TestHelpSmallTerminalsFit(t *testing.T) {
	for _, width := range []int{12, 20, 40} {
		for height := 1; height <= 8; height++ {
			m := sendKeys(t, newHelpModel(t, width, height, nil), runeKey("?"))
			for _, searching := range []bool{false, true} {
				if searching {
					m = sendKeys(t, m, runeKey("/"), runeKey("a long search query"))
				}
				lines := strings.Split(stripANSIForPTY(m.View().Content), "\n")
				if len(lines) != height {
					t.Fatalf("%dx%d searching=%v: %d lines", width, height, searching, len(lines))
				}
				for _, line := range lines {
					if lipgloss.Width(line) > width {
						t.Errorf("%dx%d searching=%v: too wide %q", width, height, searching, line)
					}
				}
			}
		}
	}
}

func TestHelpTokensAndActionsAreKnown(t *testing.T) {
	used := map[string]bool{}
	for _, category := range helpCategories {
		for _, entry := range category.entries {
			names := strings.Fields(entry.keys)
			for _, match := range helpKeyToken.FindAllStringSubmatch(entry.label+entry.text, -1) {
				names = append(names, match[1])
			}
			for _, name := range names {
				used[name] = true
				if (model{}).helpKey(name) == "" {
					t.Errorf("unknown key or action %q in %s", name, category.name)
				}
			}
		}
	}
	for action := range defaultActionKeys {
		if !used[action] {
			t.Errorf("action %q is missing from Help", action)
		}
	}
}

// Rebinding every action must remove every default key from Help, so no text
// can quote a default key as if it were fixed.
func TestHelpShowsOnlyBoundKeys(t *testing.T) {
	bindings := map[string][]string{}
	for action := range defaultActionKeys {
		bindings[action] = []string{fmt.Sprintf("x%dx", len(bindings)+1)}
	}
	text := allHelpText(newHelpModel(t, 80, 16, bindings))
	// These screens read the key directly, whatever [keybindings] says.
	for _, fixed := range []string{"(or Ctrl-s) to switch target", "Alt-Enter send text only", "Alt-Enter newline"} {
		if !strings.Contains(text, fixed) {
			t.Fatalf("Help lacks %q", fixed)
		}
		text = strings.ReplaceAll(text, fixed, "")
	}
	words := strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(" \n:.;()", r) })
	for action, def := range defaultActionKeys {
		if !strings.Contains(text, bindings[action][0]) {
			t.Errorf("Help lacks %s for %s", bindings[action][0], action)
		}
		if label := formatShortcutKey(def); slices.Contains(words, label) || slices.Contains(words, label+",") {
			t.Errorf("Help still shows default %s for %s", label, action)
		}
	}
}

func TestHelpAndHintsFollowKeybindings(t *testing.T) {
	line := func(m model, text string) string {
		for _, line := range strings.Split(allHelpText(m), "\n") {
			if strings.HasSuffix(line, "  "+text) {
				return strings.TrimSpace(strings.TrimSuffix(line, text))
			}
		}
		t.Fatalf("no Help line for %q", text)
		return ""
	}
	const waitingText = "waiting agent panes; Enter opens the exact pane"
	const pinText = "toggle pin/unpin workspace"

	t.Run("default", func(t *testing.T) {
		m := newHelpModel(t, 120, 30, nil)
		if got := line(m, waitingText); got != "Ctrl-w" {
			t.Errorf("waiting = %q", got)
		}
		if got := line(m, "toggle per-pane detail panel"); got != "Ctrl-Space" {
			t.Errorf("detail = %q", got)
		}
		if got := line(m, "move up"); got != "↑ / Ctrl-p / Ctrl-k / Alt-p / Shift-Tab" {
			// The label is wider than its column, so it has its own line.
			if !strings.Contains(allHelpText(m), "↑ / Ctrl-p / Ctrl-k / Alt-p / Shift-Tab\n") {
				t.Errorf("move up = %q", got)
			}
		}
		if tabs := stripANSIForPTY(m.sourceTabsLine()); !strings.Contains(tabs, "[Waiting ^w]") {
			t.Errorf("tabs = %q", tabs)
		}
	})

	t.Run("custom", func(t *testing.T) {
		m := newHelpModel(t, 120, 30, map[string][]string{
			"waiting": {"ctrl+1", "alt+w"},
			"kill":    {"ctrl+k"}, // also a default "move up" key
			"undo":    {"alt+z"},
			"files":   {"ctrl+f", "alt+9"}, // keeps its default
		})
		if got := line(m, waitingText); got != "Ctrl-1/Alt-w" {
			t.Errorf("waiting = %q", got)
		}
		if text := allHelpText(m); !strings.Contains(text, "↑ / Ctrl-p / Alt-p / Shift-Tab\n") {
			t.Error("move up should not list Ctrl-k once it kills")
		}
		tabs := stripANSIForPTY(m.sourceTabsLine())
		if !strings.Contains(tabs, "[Waiting ^1]") || !strings.Contains(tabs, "[Files ^f]") || strings.Contains(tabs, "^w") {
			t.Errorf("tabs = %q", tabs)
		}

		m.src = srcDefault
		m.items = []string{"api", "web"}
		m.sessionPaths = map[string]string{"api": "/tmp", "web": "/tmp"}
		m.refilter()
		m = sendKeys(t, m, tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
		if m.errText != "press Ctrl-k again to kill api" {
			t.Fatalf("kill prompt = %q", m.errText)
		}
		m.clearPendingKill()
		if m.errText != "" {
			t.Errorf("prompt not cleared: %q", m.errText)
		}
		m.killedUndo = make([]serverResurrectSnapshot, 1)
		if text, _ := m.statusState(); text != "✓ Killed 1 · Alt-z undo" {
			t.Errorf("undo hint = %q", text)
		}
		if got := m.confirmKeysLine(); !strings.HasPrefix(got, "Enter / Ctrl-k confirm") {
			t.Errorf("confirm line = %q", got)
		}
	})

	// The action loses its only key to another action.
	t.Run("disabled", func(t *testing.T) {
		m := newHelpModel(t, 120, 30, map[string][]string{
			"pin": {"ctrl+w"}, "send": {"alt+u"}, "copy": {"alt+/"}, "note": {"space"},
		})
		if got := line(m, waitingText); got != helpNoKey {
			t.Errorf("waiting = %q", got)
		}
		if got := line(m, pinText); got != "Ctrl-w" {
			t.Errorf("pin = %q", got)
		}
		if tabs := stripANSIForPTY(m.sourceTabsLine()); !strings.Contains(tabs, "[Waiting]") {
			t.Errorf("tabs = %q", tabs)
		}
		m.killedUndo = make([]serverResurrectSnapshot, 1)
		if text, _ := m.statusState(); text != "✓ Killed 1" {
			t.Errorf("undo hint = %q", text)
		}
		m.src, m.currentSession = srcDefault, "api"
		m.items = []string{"api"}
		m.refilter()
		if hints := strings.Join(m.keyHints(), "|"); strings.Contains(hints, "search") || strings.Contains(hints, "Space") {
			t.Errorf("hints name keys taken by other actions: %q", hints)
		}
		if got := line(m, "snippets for current session or explicit pane row"); got != helpNoKey {
			t.Errorf("space snippets = %q", got)
		}
	})
}

func TestHelpReadsConfigFileAndReload(t *testing.T) {
	withCleanCacheEnv(t)
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("TMUX_QS_CONFIG", path)
	resetConfigCache()
	t.Cleanup(resetConfigCache)
	if err := os.WriteFile(path, []byte("[keybindings]\nwaiting = \"c-1\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newModel()
	m.width, m.height = 80, 16
	m = sendKeys(t, m, runeKey("?"), tea.KeyPressMsg{Code: tea.KeyTab})
	if view := m.View().Content; !strings.Contains(view, "Ctrl-1") || strings.Contains(view, "Ctrl-w") {
		t.Fatalf("Help ignores the config file:\n%s", view)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg := m.resolvedCfg
	cfg.Keybindings = map[string][]string{"waiting": {"alt+w"}}
	m = sendKeys(t, m, configReloadMsg{cfg: cfg, mtime: info.ModTime()})
	if view := m.View().Content; m.mode != modeHelp || !strings.Contains(view, "Alt-w") || strings.Contains(view, "Ctrl-1") {
		t.Fatalf("open Help ignores the reload:\n%s", view)
	}
}
