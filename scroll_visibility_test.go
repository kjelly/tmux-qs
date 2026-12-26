package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func visibleCursorRows(m model) []string {
	plain := stripANSIForPTY(m.View().Content)
	lines := strings.Split(plain, "\n")
	start := m.listStartRow()
	end := min(len(lines), start+m.listHeight())
	var found []string
	for i := start; i < end; i++ {
		line := lines[i]
		if m.width >= previewColumnMinWidth {
			if left, _, ok := strings.Cut(line, "│"); ok {
				line = left
			}
		}
		if strings.HasPrefix(line, "> ") {
			found = append(found, strings.TrimSpace(strings.TrimPrefix(line, "> ")))
		}
	}
	return found
}

func assertSingleVisibleCursorRow(t *testing.T, m model, wantEntry string) {
	t.Helper()
	if m.cursor < m.offset || m.cursor >= m.offset+m.listItemCapacity() {
		t.Fatalf("cursor %d outside visible range [%d, %d)", m.cursor, m.offset, m.offset+m.listItemCapacity())
	}
	rows := visibleCursorRows(m)
	if len(rows) != 1 {
		t.Fatalf("expected exactly 1 visible cursor row, got %d (%v)\nview:\n%s", len(rows), rows, stripANSIForPTY(m.View().Content))
	}
	if !strings.HasPrefix(rows[0], wantEntry) {
		t.Fatalf("visible cursor row = %q, want prefix %q", rows[0], wantEntry)
	}
}

func newLongSessionModel(width, height int) model {
	items := make([]string, 0, 14)
	info := make(map[string]sessionInfo, 14)
	paths := make(map[string]string, 14)
	meta := make(map[string]sessionMeta, 14)
	for i := 1; i <= 13; i++ {
		name := fmt.Sprintf("project-%02d", i)
		items = append(items, name)
		si := sessionInfo{
			path: fmt.Sprintf("/tmp/%s", name),
			meta: sessionMeta{lastActive: time.Unix(int64(2000-i), 0), hasLastAct: true},
		}
		info[name] = si
		paths[name] = si.path
		meta[name] = si.meta
	}
	items = append(items, "beta")
	si := sessionInfo{
		path: "/tmp/beta",
		meta: sessionMeta{lastActive: time.Unix(1000, 0), hasLastAct: true},
	}
	info["beta"] = si
	paths["beta"] = si.path
	meta["beta"] = si.meta

	m := newModel()
	m.width = width
	m.height = height
	m.src = srcDefault
	m.mode = modeList
	m.items = items
	m.sessionInfo = info
	m.sessionPaths = paths
	m.sessionMeta = meta
	m.input.Focus()
	m.refilter()
	return m
}

func TestSearchAfterWrapToBottomSelectsBestMatchAndKeepsCursorVisible(t *testing.T) {
	m := newLongSessionModel(100, 11)
	if got := m.listItemCapacity(); got != 7 {
		t.Fatalf("listItemCapacity() = %d, want 7", got)
	}
	if len(m.filtered) != 14 {
		t.Fatalf("filtered len = %d, want 14", len(m.filtered))
	}

	// Press Up from row 0 to wrap to the last row (index 13).
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m = updated.(model)
	if m.cursor != 13 || m.offset != 7 {
		t.Fatalf("after wrap up: cursor=%d offset=%d, want cursor=13 offset=7", m.cursor, m.offset)
	}
	lastSel, ok := m.selected()
	if !ok {
		t.Fatal("expected selected entry after wrap up")
	}
	assertSingleVisibleCursorRow(t, m, lastSel)

	// Type "p" to filter to the 13 project-* entries.
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
	m = updated.(model)
	if len(m.filtered) != 13 {
		t.Fatalf("filtered len for 'p' = %d, want 13", len(m.filtered))
	}
	if m.cursor != 0 || m.offset != 0 {
		t.Fatalf("after typing 'p': cursor=%d offset=%d, want cursor=0 offset=0", m.cursor, m.offset)
	}
	bestMatch, ok := m.selected()
	if !ok {
		t.Fatal("expected selected entry after typing 'p'")
	}
	assertSingleVisibleCursorRow(t, m, bestMatch)
	if m.previewEntry != bestMatch {
		t.Fatalf("previewEntry = %q, want visible best match %q", m.previewEntry, bestMatch)
	}
}

func TestCursorVisibleAcrossScrollResizeZeroFilterAndClear(t *testing.T) {
	m := newLongSessionModel(100, 11)
	if got := m.listItemCapacity(); got != 7 {
		t.Fatalf("listItemCapacity() = %d, want 7", got)
	}

	// Wrap to bottom.
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m = updated.(model)
	sel, _ := m.selected()
	assertSingleVisibleCursorRow(t, m, sel)

	// Resize shorter (Height 8 -> 4 rows).
	updated, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 8})
	m = updated.(model)
	sel, _ = m.selected()
	assertSingleVisibleCursorRow(t, m, sel)

	// Resize taller (Height 16 -> 12 rows): offset must clamp to len-h = 2.
	updated, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 16})
	m = updated.(model)
	maxOff := max(0, len(m.filtered)-m.listItemCapacity())
	if m.offset > maxOff {
		t.Fatalf("after growing to 16: offset=%d > maxOffset=%d", m.offset, maxOff)
	}
	sel, _ = m.selected()
	assertSingleVisibleCursorRow(t, m, sel)

	// Resize tall enough to fit all items (Height 24 -> 20 rows): offset must be 0.
	updated, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	m = updated.(model)
	if m.offset != 0 {
		t.Fatalf("after growing to 24: offset=%d, want 0", m.offset)
	}
	sel, _ = m.selected()
	assertSingleVisibleCursorRow(t, m, sel)

	// Return to 7-row viewport and wrap to bottom again.
	updated, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 11})
	m = updated.(model)
	sel, _ = m.selected()
	assertSingleVisibleCursorRow(t, m, sel)

	// Filter to zero matches ("zzz").
	for _, r := range "zzz" {
		updated, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		m = updated.(model)
	}
	if len(m.filtered) != 0 || m.cursor != 0 || m.offset != 0 {
		t.Fatalf("zero match state: len=%d cursor=%d offset=%d, want all 0", len(m.filtered), m.cursor, m.offset)
	}

	// Clear query: cursor must remain visible at row 0.
	for range 3 {
		updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
		m = updated.(model)
	}
	if len(m.filtered) != 14 {
		t.Fatalf("after clearing query: len=%d, want 14", len(m.filtered))
	}
	if m.cursor != 0 || m.offset != 0 {
		t.Fatalf("after clearing query: cursor=%d offset=%d, want 0, 0", m.cursor, m.offset)
	}
	sel, _ = m.selected()
	assertSingleVisibleCursorRow(t, m, sel)

	// Ctrl-Up / Ctrl-Down history recall from bottom resets to top best match.
	m.inputHistory = []string{"project-1"}
	m.historyPos = len(m.inputHistory)
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m = updated.(model)
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModCtrl})
	m = updated.(model)
	if m.cursor != 0 || m.offset != 0 {
		t.Fatalf("after Ctrl-Up history recall: cursor=%d offset=%d, want 0, 0", m.cursor, m.offset)
	}
	sel, _ = m.selected()
	assertSingleVisibleCursorRow(t, m, sel)

	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m = updated.(model)
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModCtrl})
	m = updated.(model)
	if m.cursor != 0 || m.offset != 0 {
		t.Fatalf("after Ctrl-Down history recall: cursor=%d offset=%d, want 0, 0", m.cursor, m.offset)
	}
	sel, _ = m.selected()
	assertSingleVisibleCursorRow(t, m, sel)

	// Vim normal '/' clears input and jumps to top.
	m.vimEnabled = true
	m.vimMode = vimNormal
	m.input.SetValue("project")
	m.refilter()
	m.cursor = len(m.filtered) - 1
	m.clampScroll()
	updated, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m = updated.(model)
	if m.cursor != 0 || m.offset != 0 || m.input.Value() != "" {
		t.Fatalf("after vim '/': cursor=%d offset=%d input=%q, want 0, 0, \"\"", m.cursor, m.offset, m.input.Value())
	}
	sel, _ = m.selected()
	assertSingleVisibleCursorRow(t, m, sel)

	// Passive refilter() preserves cursor (e.g., last-view/background refresh) and keeps it visible.
	m.cursor = 12
	m.offset = 0
	m.refilter()
	if m.cursor != 12 {
		t.Fatalf("passive refilter changed cursor to %d, want 12", m.cursor)
	}
	sel, _ = m.selected()
	assertSingleVisibleCursorRow(t, m, sel)
}

func TestLongListPreviewEnterAndCtrlSMatchVisibleSelection(t *testing.T) {
	withTestTmuxServer(t)

	items := make([]string, 0, 14)
	info := make(map[string]sessionInfo, 14)
	paths := make(map[string]string, 14)
	meta := make(map[string]sessionMeta, 14)
	for i := 1; i <= 13; i++ {
		name := fmt.Sprintf("project-%02d", i)
		if err := tmuxRun("new-session", "-d", "-s", name, "-x", "80", "-y", "24", "cat"); err != nil {
			t.Fatalf("new-session %s: %v", name, err)
		}
		items = append(items, name)
		si := sessionInfo{
			path: fmt.Sprintf("/tmp/%s", name),
			meta: sessionMeta{lastActive: time.Unix(int64(2000-i), 0), hasLastAct: true},
		}
		info[name] = si
		paths[name] = si.path
		meta[name] = si.meta
	}
	if err := tmuxRun("new-session", "-d", "-s", "beta", "-x", "80", "-y", "24", "cat"); err != nil {
		t.Fatalf("new-session beta: %v", err)
	}
	items = append(items, "beta")
	info["beta"] = sessionInfo{path: "/tmp/beta", meta: sessionMeta{lastActive: time.Unix(1000, 0), hasLastAct: true}}
	paths["beta"] = "/tmp/beta"
	meta["beta"] = sessionMeta{lastActive: time.Unix(1000, 0), hasLastAct: true}

	base := newModel()
	base.width = 100
	base.height = 11
	base.src = srcDefault
	base.mode = modeList
	base.items = items
	base.sessionInfo = info
	base.sessionPaths = paths
	base.sessionMeta = meta
	base.input.Focus()
	base.refilter()

	// Wrap to last row, then search "p".
	updated, _ := base.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m := updated.(model)
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
	m = updated.(model)

	verifyConsistent := func(label string, cur model) {
		t.Helper()
		sel, ok := cur.selected()
		if !ok {
			t.Fatalf("%s: no selected entry", label)
		}
		assertSingleVisibleCursorRow(t, cur, sel)
		if cur.previewEntry != sel {
			t.Fatalf("%s: previewEntry=%q, want %q", label, cur.previewEntry, sel)
		}

		// Ctrl-s must target the same visible session.
		snModel, _ := cur.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
		sm := snModel.(model)
		if sm.mode != modeSnippetSelect {
			t.Fatalf("%s: Ctrl-s mode=%v, want modeSnippetSelect (err=%q)", label, sm.mode, sm.errText)
		}
		if sm.snippetTarget.session != sel {
			t.Fatalf("%s: Ctrl-s target=%q, want %q", label, sm.snippetTarget.session, sel)
		}

		// Enter must select the same visible session.
		enModel, _ := cur.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		em := enModel.(model)
		if em.result != sel {
			t.Fatalf("%s: Enter result=%q, want %q", label, em.result, sel)
		}
	}

	verifyConsistent("after wrap-up then search 'p'", m)

	// Scroll down into the second half of the filtered list and verify again.
	for range 9 {
		updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		m = updated.(model)
	}
	verifyConsistent("after scrolling down to row 9", m)
}

// A restored last view applies the saved cursor before the items load, and the
// first WindowSizeMsg arrives while the list is still empty.
func TestRestoredCursorSurvivesResizeBeforeItemsLoad(t *testing.T) {
	loaded := newLongSessionModel(100, 11)
	m := newModel()
	applyLastView(&m, lastView{Src: int(srcDefault), Mode: int(modeList), Cursor: 10})

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 11})
	updated, _ = updated.(model).Update(itemsMsg{
		src:        srcDefault,
		items:      loaded.items,
		info:       loaded.sessionInfo,
		generation: m.loadGeneration,
	})
	got := updated.(model)

	if got.cursor != 10 {
		t.Fatalf("restored cursor = %d, want 10", got.cursor)
	}
	assertSingleVisibleCursorRow(t, got, got.items[got.filtered[10]])
}
