package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

var issue49PaneRows = []string{
	"alpha:0.0 [zsh] ~/work/repo 「host」\talpha\t%1\t/home/u/work/repo",
	"beta:0.0 [zsh] ~/work/repo 「host」\tbeta\t%2\t/home/u/work/repo",
	"beta:1.0 [zsh] /tmp/scratchpad 「host」\tbeta\t%3\t/tmp/scratchpad",
}

func requireFrameFits(t *testing.T, m model) {
	t.Helper()
	view := m.View().Content
	if strings.Contains(view, "\t") {
		t.Fatalf("frame contains a raw tab:\n%q", view)
	}
	for _, line := range strings.Split(view, "\n") {
		if w := lipgloss.Width(line); w > m.width {
			t.Fatalf("line is %d columns wide, terminal is %d: %q", w, m.width, line)
		}
	}
}

func loadedSourceModel(t *testing.T, src sourceKind, items []string, width, height int) model {
	t.Helper()
	m := newModel()
	m.width, m.height = width, height
	m.src = src
	next, _ := m.Update(itemsMsg{generation: m.loadGeneration, src: src, items: items})
	m = next.(model)
	if len(m.filtered) != len(items) {
		t.Fatalf("loaded %d rows, want %d", len(m.filtered), len(items))
	}
	requireFrameFits(t, m)
	return m
}

// Issue #49: between the source switch and the arrival of the new list, no
// frame may show rows of the previous source's format.
func TestSourceSwitchFrameHasNoPaneFields(t *testing.T) {
	sessions := []string{"alpha", "beta", "ui"}
	tab := tea.KeyPressMsg{Code: tea.KeyTab}
	key := func(msg tea.Msg) func(*testing.T, model) (model, tea.Cmd) {
		return func(_ *testing.T, m model) (model, tea.Cmd) {
			next, cmd := m.Update(msg)
			return next.(model), cmd
		}
	}
	cases := []struct {
		name  string
		from  sourceKind
		items []string
		do    func(*testing.T, model) (model, tea.Cmd)
		want  sourceKind
	}{
		{"Tab from Panes", srcPanes, issue49PaneRows, key(tab), srcDefault},
		{"Tab from Sessions", srcDefault, sessions, key(tab), srcPanes},
		{"ctrl+a from Panes", srcPanes, issue49PaneRows, key(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl}), srcAll},
		{"ctrl+t from Sessions", srcDefault, sessions, key(tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl}), srcPanes},
		{"ctrl+e from Sessions", srcDefault, sessions, key(tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl}), srcPanes},
		{"click Sessions from Panes", srcPanes, issue49PaneRows, func(t *testing.T, m model) (model, tea.Cmd) { return clickSourceTab(t, m, srcDefault) }, srcDefault},
		{"click Panes from Sessions", srcDefault, sessions, func(t *testing.T, m model) (model, tea.Cmd) { return clickSourceTab(t, m, srcPanes) }, srcPanes},
		{"click Config from Panes", srcPanes, issue49PaneRows, func(t *testing.T, m model) (model, tea.Cmd) { return clickSourceTab(t, m, srcConfigs) }, srcConfigs},
	}
	for _, size := range [][2]int{{60, 12}, {79, 30}, {100, 30}} {
		for _, tc := range cases {
			m := loadedSourceModel(t, tc.from, tc.items, size[0], size[1])
			m, cmd := tc.do(t, m)
			if m.src != tc.want || !m.loading || cmd == nil {
				t.Fatalf("%s at %dx%d: src=%v loading=%v cmd=%v, want a reload of %v", tc.name, size[0], size[1], m.src, m.loading, cmd != nil, tc.want)
			}
			if len(m.items) != 0 || len(m.filtered) != 0 {
				t.Fatalf("%s at %dx%d: %d rows of the previous source remain", tc.name, size[0], size[1], len(m.items))
			}
			requireFrameFits(t, m)
			if view := m.View().Content; strings.Contains(view, "%1") || !strings.Contains(view, "… Loading") {
				t.Fatalf("%s at %dx%d: transition frame:\n%s", tc.name, size[0], size[1], view)
			}
		}
	}
}

// Switching between two pane sources keeps the rows: both cut the fields off.
func TestSourceSwitchKeepsRowsOfSameFormat(t *testing.T) {
	m := loadedSourceModel(t, srcPanes, issue49PaneRows, 60, 12)
	next, _ := m.Update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl})
	m = next.(model)
	if m.src != srcPanes || len(m.items) != len(issue49PaneRows) {
		t.Fatalf("src=%v rows=%d, want Panes with the previous rows", m.src, len(m.items))
	}
	requireFrameFits(t, m)
}

// A row that still holds a tab must not reach the terminal as one.
func TestListRowsNeverOutputTabs(t *testing.T) {
	for _, width := range []int{60, 79, 100} {
		m := newModel()
		m.width, m.height = width, 12
		m.src = srcDefault
		m.items = issue49PaneRows
		m.refilter()
		requireFrameFits(t, m)
	}
}
