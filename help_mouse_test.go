package main

import (
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// TestHelpToggleEnterAndExit verifies `?` enters help mode and Esc
// returns to list mode.
func TestHelpToggleEnterAndExit(t *testing.T) {
	withCleanCacheEnv(t)
	m := newModel()
	if m.mode == modeHelp {
		t.Fatal("initial mode should not be help")
	}
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	m2 := updated.(model)
	if m2.mode != modeHelp {
		t.Errorf("after '?', mode should be help, got %d", m2.mode)
	}
	// Esc returns to list.
	updated, _ = m2.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m3 := updated.(model)
	if m3.mode != modeList {
		t.Errorf("after Esc, mode should be list, got %d", m3.mode)
	}
	// Toggle off: '?' from list also exits help if we're already in it.
	updated, _ = m3.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	m4 := updated.(model)
	if m4.mode != modeHelp {
		t.Errorf("'?' should re-enter help, got %d", m4.mode)
	}
	updated, _ = m4.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	m5 := updated.(model)
	if m5.mode != modeList {
		t.Errorf("'?' should toggle help off, got %d", m5.mode)
	}
}

// TestViewHelpRendersBindings verifies the help overlay lists key
// bindings across categories and scrollable pages when m.mode is modeHelp.
func TestViewHelpRendersBindings(t *testing.T) {
	m := newModel()
	m.height = 30
	m.width = 80
	m.openHelp()
	var combined strings.Builder
	for i := range helpCategories {
		m.setHelpCategory(i)
		for {
			combined.WriteString(m.View())
			combined.WriteByte('\n')
			if m.helpOffset >= m.helpMaxOffset() {
				break
			}
			m.scrollHelp(m.helpViewportHeight())
		}
	}
	view := combined.String()
	for _, expect := range []string{
		"[/ Search]",
		"Alt-Enter",
		"Alt-n",
		"Ctrl-r",
		"Ctrl-y",
		"Ctrl-Space",
		"branch mode",
	} {
		if !strings.Contains(view, expect) {
			t.Errorf("help overlay should contain %q across pages, got:\n%s", expect, view)
		}
	}
}

// TestMouseWheelUpDownMovesCursor verifies scroll-wheel events move
// the cursor in the picker.
func TestMouseWheelUpDownMovesCursor(t *testing.T) {
	withCleanCacheEnv(t)
	m := newModel()
	m.items = []string{"a", "b", "c", "d"}
	m.filtered = []int{0, 1, 2, 3}
	m.cursor = 0
	updated, _ := m.Update(tea.MouseMsg{
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonWheelDown,
	})
	m2 := updated.(model)
	if m2.cursor != 1 {
		t.Errorf("wheel down should move cursor to 1, got %d", m2.cursor)
	}
	updated, _ = m2.Update(tea.MouseMsg{
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonWheelUp,
	})
	m3 := updated.(model)
	if m3.cursor != 0 {
		t.Errorf("wheel up should move cursor back to 0, got %d", m3.cursor)
	}
}

// TestMouseLeftClickJumpsCursor verifies left-click in the list area
// jumps the cursor to the clicked row.
func TestMouseLeftClickJumpsCursor(t *testing.T) {
	withCleanCacheEnv(t)
	m := newModel()
	m.height = 30
	m.width = 80
	m.items = []string{"a", "b", "c", "d"}
	m.filtered = []int{0, 1, 2, 3}
	m.cursor = 0
	m.inputPad = 0
	// Y=0 is prompt, Y=1 is source tabs, Y=2 is header, Y=3 is "a", Y=4 is "b",
	// Y=5 is "c". Clicking Y=5 should move cursor to idx 2.
	// With inputPad=0, layout is:
	//   Y=0   prompt line
	//   Y=1   source tabs
	//   Y=2   header line
	//   Y=3   first list row (cursor idx 0)
	//   Y=4   second list row (cursor idx 1)
	// Clicking Y=4 should move cursor to idx 1.
	updated, _ := m.Update(tea.MouseMsg{
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
		Y:      4,
	})
	m2 := updated.(model)
	if m2.cursor != 1 {
		t.Errorf("click on row 2 should set cursor=1, got %d", m2.cursor)
	}
}

func TestMouseClickAccountsForNarrowSnippetPreview(t *testing.T) {
	withCleanCacheEnv(t)
	m := newModel()
	m.mode = modeSnippetSelect
	m.width, m.height = 70, 30
	m.snippetPreview = "one\ntwo\nthree"
	m.items = []string{"a", "b", "c"}
	m.filtered = []int{0, 1, 2}
	updated, _ := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Y: m.listStartRow() + 1})
	if got := updated.(model).cursor; got != 1 {
		t.Fatalf("narrow snippet second-row click cursor = %d, want 1", got)
	}
}

func TestMouseClickAccountsForInlineDetailRows(t *testing.T) {
	withCleanCacheEnv(t)
	m := newModel()
	m.width, m.height = 70, 30
	m.showDetail = true
	m.items = []string{"a", "b", "c"}
	m.filtered = []int{0, 1, 2}
	m.waiting = waitingInfo{
		bySession: map[string][]procCount{"a": {{name: "codex", count: 2}}},
		panes: []waitingPane{
			{session: "a", paneID: "%1", cmd: "codex"},
			{session: "a", paneID: "%2", cmd: "codex"},
		},
	}
	updated, _ := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Y: m.listStartRow() + 3})
	if got := updated.(model).cursor; got != 1 {
		t.Fatalf("row below two detail lines cursor = %d, want 1", got)
	}
}

func TestHelpShortViewportShowsStartEndAndPosition(t *testing.T) {
	withCleanCacheEnv(t)
	m := newModel()
	m.width = 80
	m.height = 16
	m.inputPad = 4

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	m = updated.(model)
	if m.mode != modeHelp {
		t.Fatalf("mode = %v, want modeHelp", m.mode)
	}

	topView := m.View()
	topLines := strings.Split(topView, "\n")
	if len(topLines) != 16 {
		t.Fatalf("top view line count = %d, want 16\n%s", len(topLines), topView)
	}
	for i, line := range topLines {
		if w := lipgloss.Width(line); w > 80 {
			t.Errorf("top line %d width = %d > 80: %q", i, w, line)
		}
	}
	if !strings.Contains(topView, "[/ Search]") || !strings.Contains(topView, "[Basics]") {
		t.Errorf("top view should contain search and category rows, got:\n%s", topView)
	}
	if !strings.Contains(topView, "1–13 / ") || !strings.Contains(topView, "Page 1/") || !strings.Contains(topView, "· Top") {
		t.Errorf("top view should contain top position indicator, got:\n%s", topView)
	}

	// Scroll down via Down and PgDn to reach the end.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(model)
	if m.helpOffset != 1 {
		t.Fatalf("after Down helpOffset = %d, want 1", m.helpOffset)
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	m = updated.(model)
	if m.helpOffset != 1+m.helpViewportHeight() {
		t.Fatalf("after PgDn helpOffset = %d, want %d", m.helpOffset, 1+m.helpViewportHeight())
	}

	// Jump to End.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	m = updated.(model)
	endView := m.View()
	if !strings.Contains(endView, "quit immediately") {
		t.Errorf("end view should contain tail text, got:\n%s", endView)
	}
	if !strings.Contains(endView, "· End") {
		t.Errorf("end view should contain End indicator, got:\n%s", endView)
	}

	// Scroll back with PgUp, Up, and Home.
	maxOff := m.helpMaxOffset()
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	m = updated.(model)
	if m.helpOffset != max(0, maxOff-m.helpViewportHeight()) {
		t.Fatalf("after PgUp helpOffset = %d, want %d", m.helpOffset, max(0, maxOff-m.helpViewportHeight()))
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyHome})
	m = updated.(model)
	if m.helpOffset != 0 {
		t.Fatalf("after Home helpOffset = %d, want 0", m.helpOffset)
	}
}

func TestWrapHelpLinesWidthAndBlankPreservation(t *testing.T) {
	raw := []string{
		"  short",
		"",
		"  Alt-x             a very long description that definitely needs wrapping across multiple lines cleanly",
		"  " + strings.Repeat("superlongword", 8),
	}
	for _, width := range []int{80, 40} {
		wrapped := wrapHelpLines(raw, width)
		if len(wrapped) <= len(raw) {
			t.Fatalf("width %d: expected wrapping to increase line count, got %d from %d", width, len(wrapped), len(raw))
		}
		if wrapped[1] != "" {
			t.Errorf("width %d: blank line not preserved, got %q", width, wrapped[1])
		}
		for i, line := range wrapped {
			if w := lipgloss.Width(line); w > width {
				t.Errorf("width %d: line %d width %d exceeds limit: %q", width, i, w, line)
			}
		}
		joined := strings.Join(wrapped, " ")
		if !strings.Contains(joined, "Alt-x") || !strings.Contains(joined, "cleanly") {
			t.Errorf("width %d: wrapped text lost content: %q", width, joined)
		}
	}

	// The real help must never overflow, in any category.
	for _, width := range []int{80, 40, 24} {
		for category := range helpCategories {
			m := model{width: width, helpCategory: category}
			for i, line := range m.helpLines() {
				if w := lipgloss.Width(line); w > width {
					t.Errorf("help category %d width %d: line %d width %d exceeds limit: %q", category, width, i, w, line)
				}
			}
		}
	}
}

func TestHelpIsolatesKeysAndMouseEvents(t *testing.T) {
	withCleanCacheEnv(t)
	m := newModel()
	m.width = 80
	m.height = 16
	m.src = srcDefault
	m.items = []string{"alpha", "beta", "current"}
	m.filtered = []int{0, 1, 2}
	m.input.SetValue("query")
	m.cursor = 0
	m.offset = 0
	m.previewOffset = 3

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	m = updated.(model)
	if m.mode != modeHelp {
		t.Fatalf("mode = %v, want modeHelp", m.mode)
	}

	// Down twice, Up, PgDn, PgUp, Enter, Space, rune 'x', wheel down/up, click tabs & rows.
	events := []tea.Msg{
		tea.KeyMsg{Type: tea.KeyDown},
		tea.KeyMsg{Type: tea.KeyDown},
		tea.KeyMsg{Type: tea.KeyUp},
		tea.KeyMsg{Type: tea.KeyPgDown},
		tea.KeyMsg{Type: tea.KeyPgUp},
		tea.KeyMsg{Type: tea.KeyEnter},
		tea.KeyMsg{Type: tea.KeySpace},
		tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}},
		tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown},
		tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown},
		tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp},
		tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 15, Y: 1},
		tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 4, Y: 5},
	}
	for _, ev := range events {
		updated, cmd := m.Update(ev)
		m = updated.(model)
		if cmd != nil {
			t.Errorf("event %#v while in Help returned unexpected cmd %v", ev, cmd)
		}
		if m.mode != modeHelp {
			t.Fatalf("event %#v unexpectedly exited modeHelp to %v", ev, m.mode)
		}
	}

	if m.cursor != 0 || m.offset != 0 {
		t.Errorf("underlying cursor/offset changed: got cursor=%d offset=%d, want 0/0", m.cursor, m.offset)
	}
	if m.src != srcDefault {
		t.Errorf("underlying src changed: got %v, want srcDefault", m.src)
	}
	if m.input.Value() != "query" {
		t.Errorf("underlying input changed: got %q, want %q", m.input.Value(), "query")
	}
	if m.previewOffset != 3 {
		t.Errorf("underlying previewOffset changed: got %d, want 3", m.previewOffset)
	}
	if m.result != "" {
		t.Errorf("Enter in Help triggered result=%q", m.result)
	}

	// Close with Esc and verify underlying selection stays on "alpha".
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(model)
	if cmd != nil {
		t.Errorf("Esc closing Help returned unexpected cmd %v", cmd)
	}
	if m.mode != modeList || m.cursor != 0 || m.items[m.filtered[m.cursor]] != "alpha" {
		t.Fatalf("after Esc: mode=%v cursor=%d selected=%q, want modeList/0/alpha", m.mode, m.cursor, m.items[m.filtered[m.cursor]])
	}
}

func TestHelpRestoresPreviousModeAndState(t *testing.T) {
	t.Run("sessions", func(t *testing.T) {
		withCleanCacheEnv(t)
		m := newModel()
		m.width, m.height = 80, 16
		m.src = srcDefault
		m.items = []string{"alpha", "beta", "gamma", "current"}
		m.filtered = []int{0, 1, 3}
		m.cursor = 1
		m.offset = 1
		m.previewOffset = 2
		m.input.SetValue("a")

		for _, closeKey := range []tea.KeyMsg{{Type: tea.KeyEsc}, {Type: tea.KeyRunes, Runes: []rune{'?'}}} {
			u, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
			m = u.(model)
			u, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
			m = u.(model)
			u, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
			m = u.(model)
			u, _ = m.Update(closeKey)
			m = u.(model)

			if m.mode != modeList || m.src != srcDefault {
				t.Fatalf("close %v: got mode=%v src=%v, want modeList/srcDefault", closeKey, m.mode, m.src)
			}
			if m.input.Value() != "a" || m.cursor != 1 || m.offset != 1 || m.previewOffset != 2 || len(m.filtered) != 3 {
				t.Fatalf("close %v: state lost: input=%q cursor=%d offset=%d preview=%d filtered=%v",
					closeKey, m.input.Value(), m.cursor, m.offset, m.previewOffset, m.filtered)
			}
		}
	})

	t.Run("snippet", func(t *testing.T) {
		withCleanCacheEnv(t)
		m := newModel()
		m.width, m.height = 80, 16
		m.mode = modeSnippetSelect
		m.snippetTarget = paneTarget{session: "dev", paneID: "%1", command: "codex"}
		m.snippetCategory = "Agent"
		m.items = []string{"Continue", "Review changes"}
		m.filtered = []int{0, 1}
		m.cursor = 1
		m.offset = 0
		m.input.SetValue("rev")

		for _, closeKey := range []tea.KeyMsg{{Type: tea.KeyEsc}, {Type: tea.KeyRunes, Runes: []rune{'?'}}} {
			u, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
			m = u.(model)
			u, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
			m = u.(model)
			u, _ = m.Update(closeKey)
			m = u.(model)

			if m.mode != modeSnippetSelect {
				t.Fatalf("close %v: mode=%v, want modeSnippetSelect", closeKey, m.mode)
			}
			if m.snippetTarget.session != "dev" || m.snippetTarget.paneID != "%1" || m.snippetCategory != "Agent" {
				t.Fatalf("close %v: snippet target/category changed: %+v %q", closeKey, m.snippetTarget, m.snippetCategory)
			}
			if m.cursor != 1 || m.input.Value() != "rev" || len(m.items) != 2 {
				t.Fatalf("close %v: snippet state lost: cursor=%d input=%q items=%v", closeKey, m.cursor, m.input.Value(), m.items)
			}
			view := m.View()
			if !strings.Contains(view, "Snippets →") {
				t.Fatalf("close %v: view should render snippet header, got:\n%s", closeKey, view)
			}
			if strings.Contains(view, "[Sessions]") {
				t.Fatalf("close %v: view should not render Sessions tabs, got:\n%s", closeKey, view)
			}
		}
	})

	t.Run("branch", func(t *testing.T) {
		withCleanCacheEnv(t)
		m := newModel()
		m.width, m.height = 80, 16
		m.mode = modeBranch
		m.repo = "/tmp/repo"
		m.branches = []branchEntry{{name: "main", current: true}, {name: "feat/x"}}
		m.filtered = []int{0, 1}
		m.cursor = 1
		m.offset = 0
		m.input.SetValue("feat")

		for _, closeKey := range []tea.KeyMsg{{Type: tea.KeyEsc}, {Type: tea.KeyRunes, Runes: []rune{'?'}}} {
			u, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
			m = u.(model)
			u, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
			m = u.(model)
			u, _ = m.Update(closeKey)
			m = u.(model)

			if m.mode != modeBranch || m.repo != "/tmp/repo" || m.cursor != 1 || m.input.Value() != "feat" || len(m.branches) != 2 {
				t.Fatalf("close %v: branch state lost: mode=%v repo=%q cursor=%d input=%q branches=%v",
					closeKey, m.mode, m.repo, m.cursor, m.input.Value(), m.branches)
			}
		}
	})

	t.Run("vim_normal_and_insert", func(t *testing.T) {
		withCleanCacheEnv(t)
		m := newModel(false, false, true)
		m.width, m.height = 80, 16
		m.items = []string{"alpha", "beta", "gamma"}
		m.filtered = []int{0, 1, 2}
		m.cursor = 1
		m.input.SetValue("a")
		m.vimMode = vimNormal

		for _, closeKey := range []tea.KeyMsg{{Type: tea.KeyEsc}, {Type: tea.KeyRunes, Runes: []rune{'?'}}} {
			u, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
			m = u.(model)
			u, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
			m = u.(model)
			u, cmd := m.Update(closeKey)
			m = u.(model)
			if cmd != nil {
				t.Fatalf("vimNormal close %v returned unexpected cmd %v", closeKey, cmd)
			}
			if m.mode != modeList || m.vimMode != vimNormal || m.cursor != 1 || m.input.Value() != "a" {
				t.Fatalf("vimNormal close %v lost state: mode=%v vimMode=%v cursor=%d input=%q",
					closeKey, m.mode, m.vimMode, m.cursor, m.input.Value())
			}
		}

		// Also verify vimInsert does not flip to vimNormal when closing Help with Esc.
		m.vimMode = vimInsert
		u, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		m = u.(model)
		u, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
		m = u.(model)
		if cmd != nil {
			t.Fatalf("vimInsert Esc closing Help returned unexpected cmd %v", cmd)
		}
		if m.mode != modeList || m.vimMode != vimInsert || m.cursor != 1 || m.input.Value() != "a" {
			t.Fatalf("vimInsert close lost state: mode=%v vimMode=%v cursor=%d input=%q",
				m.mode, m.vimMode, m.cursor, m.input.Value())
		}
	})
}

func TestHelpResizeClampsOffset(t *testing.T) {
	withCleanCacheEnv(t)
	m := newModel()
	m.width = 40
	m.height = 12
	m.openHelp()
	m.helpOffset = m.helpMaxOffset()
	if m.helpOffset == 0 {
		t.Fatal("precondition: helpOffset should be > 0 in small viewport")
	}

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 400})
	m = updated.(model)
	if m.helpOffset != 0 {
		t.Fatalf("after resizing larger, helpOffset = %d, want 0", m.helpOffset)
	}
}

// 非同步結果在 Help 開啟時必須套用到底層畫面，且不得關閉 Help。
func TestHelpAppliesAsyncMessagesToUnderlyingMode(t *testing.T) {
	help := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}}
	update := func(m model, msg tea.Msg) model {
		u, _ := m.Update(msg)
		return u.(model)
	}

	t.Run("snippet clipboard", func(t *testing.T) {
		withCleanCacheEnv(t)
		m := newModel()
		m.width, m.height = 80, 16
		m.mode = modeSnippetSelect
		m.snippetTarget = paneTarget{paneID: "%1", command: "codex"}
		m.snippetClipboardPending = true
		m = update(m, help)
		m = update(m, clipboardResultMsg{Generation: m.snippetGeneration, Target: m.snippetTarget, Text: "pasted"})
		if m.mode != modeHelp || m.snippetClipboardPending {
			t.Fatalf("mode=%v pending=%v, want modeHelp/false", m.mode, m.snippetClipboardPending)
		}
		m = update(m, help)
		if m.mode != modeSnippetSelect || len(m.snippetChoices) == 0 {
			t.Fatalf("mode=%v choices=%d, want snippet list with clipboard", m.mode, len(m.snippetChoices))
		}
	})

	t.Run("source enrichment", func(t *testing.T) {
		withCleanCacheEnv(t)
		m := newModel()
		m.width, m.height = 80, 16
		m.src = srcDefault
		m.items = []string{"alpha"}
		m.refilter()
		m = update(m, help)
		m = update(m, sourceEnrichmentMsg{generation: m.loadGeneration, items: []string{"/tmp/project"}})
		m = update(m, help)
		if m.mode != modeList || !slices.Contains(m.items, "/tmp/project") {
			t.Fatalf("mode=%v items=%v, want enriched list", m.mode, m.items)
		}
	})

	t.Run("branches", func(t *testing.T) {
		withCleanCacheEnv(t)
		m := newModel()
		m.width, m.height = 80, 16
		m = update(m, help)
		m = update(m, branchesMsg{generation: m.loadGeneration, repo: "/tmp/repo", branches: []branchEntry{{}}})
		if m.mode != modeHelp {
			t.Fatalf("mode=%v, want Help to stay open", m.mode)
		}
		m = update(m, help)
		if m.mode != modeBranch {
			t.Fatalf("mode=%v, want modeBranch", m.mode)
		}
	})
}
