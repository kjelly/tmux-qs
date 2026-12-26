package main

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestSourceTabAtMapsVisibleTabs(t *testing.T) {
	m := model{width: 200}
	pos := 2
	for _, tab := range m.boundSourceTabs() {
		got, ok := m.sourceTabAtPosition(pos+1, 0)
		if !ok || got != tab.src {
			t.Errorf("sourceTabAt(%d) = %v, %v; want %v, true", pos+1, got, ok, tab.src)
		}
		pos += len([]rune(sourceTabText(tab))) + 1
	}
}

func TestSourceTabAtIgnoresSeparators(t *testing.T) {
	if _, ok := (model{width: 200}).sourceTabAtPosition(0, 0); ok {
		t.Fatal("leading padding should not activate a source tab")
	}
}

func TestNarrowSourceTabsRemainVisibleAndClickable(t *testing.T) {
	m := model{width: 42}
	layout := m.sourceTabLayout()
	if m.sourceTabRowCount() < 2 {
		t.Fatal("narrow source tabs should wrap")
	}
	if len(layout) != len(sourceTabs) {
		t.Fatalf("layout has %d tabs, want %d", len(layout), len(sourceTabs))
	}
	for _, item := range layout {
		got, ok := m.sourceTabAtPosition(item.x, item.row)
		if !ok || got != item.tab.src {
			t.Errorf("click at (%d,%d) = %v,%v; want %v,true", item.x, item.row, got, ok, item.tab.src)
		}
	}
}

func TestAdjacentSourceTabWraps(t *testing.T) {
	m := model{src: srcDefault}
	if got := m.adjacentSourceTab(-1); got != sourceTabs[len(sourceTabs)-1].src {
		t.Fatalf("previous tab = %v, want final tab", got)
	}
	if got := m.adjacentSourceTab(1); got != sourceTabs[1].src {
		t.Fatalf("next tab = %v, want second tab", got)
	}
}

func TestArrowKeysDoNotChangeSource(t *testing.T) {
	m := newModel()
	m.src = srcDefault
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if got := updated.(model).src; got != srcDefault {
		t.Fatalf("right arrow changed source to %v", got)
	}
	updated, _ = updated.(model).Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	if got := updated.(model).src; got != srcDefault {
		t.Fatalf("left arrow changed source to %v", got)
	}
}

func TestCtrlFActivatesFilesSource(t *testing.T) {
	m := newModel()
	m.currentPath = t.TempDir()
	updated, _ := m.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	got := updated.(model)
	if got.src != srcFiles || got.fileSearchDir != m.currentPath {
		t.Fatalf("Ctrl-f source=%v dir=%q, want files at %q", got.src, got.fileSearchDir, m.currentPath)
	}
}
