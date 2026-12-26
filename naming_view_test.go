package main

import (
	"strings"
	"testing"
)

func TestViewDisambiguatesCollidingSessions(t *testing.T) {
	m := newModel()
	m.width = 120
	m.items = []string{"foo", "work-foo", "other", "[local] foo", "[remote] demo"}
	m.sessionInfo = map[string]sessionInfo{
		"foo":           {path: "/home/u/work/foo"},
		"work-foo":      {path: "/home/u/personal/foo"},
		"other":         {path: "/home/u/work/bar"},
		"[local] foo":   {path: "/home/u/local/foo"},
		"[remote] demo": {path: "/home/u/remote/foo"},
	}
	m.dupBasenames = findDuplicateBasenames(m.sessionInfo)
	show := true
	m.resolvedCfg.Naming.ShowPathWhenDuplicate = &show
	for i, want := range []string{"", "personal/foo", "work/bar", "", "remote/foo"} {
		row := m.renderEntry(i, false)
		if strings.Contains(row, "/") != (want != "") || !strings.Contains(row, want) {
			t.Errorf("row %q: want path label %q", row, want)
		}
	}
}

func TestSharedRootKeepsConnectionHintsAndLabelsOtherNames(t *testing.T) {
	m := newModel()
	const root = "/projects/shared"
	info := map[string]sessionInfo{"shared": {path: root}, "agent": {path: root}, "review": {path: root + "/./"}}
	next, _ := m.Update(itemsMsg{generation: m.loadGeneration, src: srcDefault, items: []string{"shared", "agent", "review"}, info: info})
	m = next.(model)
	for i, name := range m.items {
		row := m.renderEntry(i, false)
		if want := name != "shared"; strings.Contains(row, "projects/shared") != want {
			t.Errorf("row %q: path label shown = %v, want %v", row, !want, want)
		}
		if got := m.entryHintPath[i]; got != info[name].path {
			t.Errorf("%s connection hint = %q, want %q", name, got, info[name].path)
		}
	}
}

func TestViewDoesNotDisambiguateWhenDisabled(t *testing.T) {
	m := newModel()
	m.items = []string{"foo", "foo-1"}
	m.filtered = []int{0, 1}
	m.sessionInfo = map[string]sessionInfo{
		"foo":   {path: "/home/u/work/foo", windows: 1, panes: 1},
		"foo-1": {path: "/home/u/personal/foo", windows: 1, panes: 1},
	}
	m.sessionPaths = map[string]string{
		"foo":   "/home/u/work/foo",
		"foo-1": "/home/u/personal/foo",
	}
	m.dupBasenames = findDuplicateBasenames(m.sessionInfo)
	no := false
	m.resolvedCfg.Naming.ShowPathWhenDuplicate = &no

	// The preview column still names the selected path; the rows must not.
	view := m.renderEntry(0, true) + "\n" + m.renderEntry(1, false)
	if strings.Contains(view, "work/foo") || strings.Contains(view, "personal/foo") {
		t.Errorf("show_path_when_duplicate = false should suppress path fragments; view:\n%s", view)
	}
}

func TestPaneRowsFollowSessionPathRule(t *testing.T) {
	items := []string{
		"foo:1.0 [nu]\tfoo\t%1\t/tmp/work/foo",
		"demo:1.0 [nu]\tdemo\t%2\t/tmp/personal/foo",
		"demo:1.1 [nu]\tdemo\t%3\t/tmp/personal/bar",
		"other:1.0 [nu]\tother\t%4\t/tmp/personal/bar",
	}
	dup := paneDuplicateBasenames(items)
	want := []string{"", "personal/foo", "", ""}
	for i, item := range items {
		if got := panePathLabel(item, dup); got != want[i] {
			t.Errorf("panePathLabel(%q) = %q, want %q", item, got, want[i])
		}
	}

	m := newModel()
	m.width = 120
	m.src = srcPanes
	m.items = items
	m.dupBasenames = dup
	show := true
	m.resolvedCfg.Naming.ShowPathWhenDuplicate = &show
	for i := range items {
		row := m.renderEntry(i, false)
		if strings.Contains(row, "/") != (want[i] != "") || !strings.Contains(row, want[i]) {
			t.Errorf("row %q: want path label %q", row, want[i])
		}
	}
	show = false
	if row := m.renderEntry(1, false); strings.Contains(row, "/") {
		t.Errorf("row %q: label shown with show_path_when_duplicate = false", row)
	}
}
