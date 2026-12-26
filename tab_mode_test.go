package main

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestTabTogglesSessionAndWindowModes(t *testing.T) {
	m := newModel()
	m.src = srcDefault
	m.input.SetValue("keep no query")

	next, cmd := m.handleKey(tea.KeyPressMsg{Code: tea.KeyTab})
	m = next.(model)
	if m.src != srcPanes || !m.loading || cmd == nil {
		t.Fatalf("Tab from session mode = src=%v loading=%v cmd=%v; want window mode reload", m.src, m.loading, cmd)
	}
	if m.input.Value() != "" {
		t.Fatalf("mode switch should clear filter, got %q", m.input.Value())
	}

	next, cmd = m.handleKey(tea.KeyPressMsg{Code: tea.KeyTab})
	m = next.(model)
	if m.src != srcDefault || !m.loading || cmd == nil {
		t.Fatalf("Tab from window mode = src=%v loading=%v cmd=%v; want session mode reload", m.src, m.loading, cmd)
	}
}

func TestTabMovesInTransientPickers(t *testing.T) {
	m := newModel()
	// The snippet picker is the exception: there Tab cycles categories
	// (TestSnippetCategoryBracketKeysCycleWithoutMutatingQuery). Every other transient picker moves down.
	for _, mode := range []uiMode{modeAgentSelect, modeTag, modeGroup} {
		m.mode = mode
		m.items = []string{"one", "two"}
		m.refilterFromTop()

		next, _ := m.handleKey(tea.KeyPressMsg{Code: tea.KeyTab})
		if got := next.(model); got.cursor != 1 || got.src != srcDefault || got.mode != mode {
			t.Fatalf("Tab in picker mode %v should move the cursor, got cursor=%d src=%v mode=%v", mode, got.cursor, got.src, got.mode)
		}
	}
}
