package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestSessionTitleKeepsOnlyWhatTheRowLacks(t *testing.T) {
	for _, tc := range []struct{ name, title, want string }{
		{"agent task", "✳ Review the pending issue", "Review the pending issue"},
		{"spinner frame", "⠐ Review the pending issue", "Review the pending issue"},
		{"symbol with variation selector", "✳\ufe0f 更新 terminal title", "更新 terminal title"},
		{"editor", "main.go - NVIM", "main.go - NVIM"},
		{"control characters", "build\x1b\tlog", "build log"},
		{"shell path", "~/work/demo", ""},
		{"shell path and command", "~/work/demo> make", ""},
		{"absolute path", "/srv/demo", ""},
		{"host", "box.example.com", ""},
		{"short host", "box", ""},
		{"foreground command", "nvim", ""},
		{"session name", "demo", ""},
		{"only a symbol", "✳", ""},
		{"empty", "", ""},
	} {
		if got := sessionTitle(tc.title, "demo", "nvim", "box.example.com", "box"); got != tc.want {
			t.Errorf("%s: sessionTitle(%q) = %q, want %q", tc.name, tc.title, got, tc.want)
		}
	}
}

func TestSessionInfoReadsActivePaneTitle(t *testing.T) {
	withTestTmuxServer(t)
	dir := t.TempDir()
	for _, args := range [][]string{
		{"new-session", "-d", "-s", "agent", "-c", dir},
		{"select-pane", "-t", "agent:", "-T", "background pane"},
		{"split-window", "-t", "agent:", "-c", dir},
		{"select-pane", "-t", "agent:", "-T", "✳ Fix the flaky test"},
		{"new-session", "-d", "-s", "shell", "-c", dir},
		{"select-pane", "-t", "shell:", "-T", "~/work/shell"},
		{"new-session", "-d", "-s", "untouched", "-c", dir},
	} {
		if err := tmuxRun(args...); err != nil {
			t.Fatalf("tmux %v: %v", args, err)
		}
	}
	info := tmuxSessionInfo()
	if got := info["agent"]; got.title != "Fix the flaky test" || got.panes != 2 {
		t.Errorf("agent = title %q, %d panes; want the active pane's title and 2 panes", got.title, got.panes)
	}
	for _, name := range []string{"shell", "untouched"} {
		if got := info[name].title; got != "" {
			t.Errorf("%s title = %q, want none", name, got)
		}
	}
}

func TestSessionInfoSkipsPickerPaneTitle(t *testing.T) {
	withTestTmuxServer(t)
	dir := t.TempDir()
	for _, args := range [][]string{
		{"new-session", "-d", "-s", "work", "-c", dir},
		{"select-pane", "-t", "work:", "-T", "Write the report"},
		{"split-window", "-t", "work:", "-c", dir},
		{"select-pane", "-t", "work:", "-T", "picker"},
		{"set-option", "-p", "-t", "work:", "@tmux_qs", "1"},
	} {
		if err := tmuxRun(args...); err != nil {
			t.Fatalf("tmux %v: %v", args, err)
		}
	}
	if got := tmuxSessionInfo()["work"]; got.title != "Write the report" || got.panes != 1 {
		t.Errorf("work = title %q, %d panes; want the previous pane's title and 1 pane", got.title, got.panes)
	}
}

func sessionTitleModel(width int, title string) model {
	m := newModel()
	m.width = width
	m.items = []string{"demo"}
	m.sessionInfo = map[string]sessionInfo{"demo": {path: "/srv/demo", windows: 1, panes: 1, title: title}}
	return m
}

func TestRowShowsSessionTitle(t *testing.T) {
	m := sessionTitleModel(70, "Fix the flaky test")
	if row := m.renderEntry(0, false); !strings.Contains(row, "「Fix the flaky test」") {
		t.Errorf("row %q lacks the title", row)
	}
	off := false
	m.resolvedCfg.UI.SessionTitle = &off
	if row := m.renderEntry(0, false); strings.Contains(row, "Fix") {
		t.Errorf("row %q shows the title with session_title = false", row)
	}
}

func TestRowClipsSessionTitleToListWidth(t *testing.T) {
	m := sessionTitleModel(40, "更新設定檔說明並補上所有缺少的測試案例與文件")
	row := m.renderEntry(0, false)
	if got := lipgloss.Width(row); got > m.listWidth() {
		t.Errorf("row is %d columns, list is %d: %q", got, m.listWidth(), row)
	}
	if !strings.Contains(row, "「更新") || !strings.Contains(row, "…」") {
		t.Errorf("row %q: want a clipped title inside its brackets", row)
	}
}

func TestSessionTitleYieldsToOtherRowParts(t *testing.T) {
	title := func(int) string { return "「title」" }
	row := layoutRow("  demo", "main", "", []string{"[go, web]"}, title, "3m", 30)
	if strings.Contains(row, "title") || !strings.Contains(row, "[go, web]") || !strings.HasSuffix(row, "3m") {
		t.Errorf("row %q: the title must not take room from details or the tail", row)
	}
}

func TestTableRowPlacesSessionTitleAfterDetails(t *testing.T) {
	cols := tableColumns{cells: [4]int{8, 6}}
	title := func(width int) string { return fitLine("「title」", width) }
	row := layoutTableRow("  demo", "main", "", []string{"[go]"}, title, "3m", 60, cols)
	if !strings.Contains(row, "[go]  「title」") || !strings.HasSuffix(row, "3m") || lipgloss.Width(row) != 60 {
		t.Errorf("row %q: want the title one gutter after the details", row)
	}
	// Without details the title starts in their column.
	row = layoutTableRow("  demo", "", "", nil, title, "3m", 60, cols)
	if got := strings.Index(row, "「"); got != cols.start(2) {
		t.Errorf("row %q: title at column %d, want %d", row, got, cols.start(2))
	}
	row = layoutTableRow("  demo", "main", "", []string{"[go, web, cli]"}, title, "3m", 38, cols)
	if strings.Contains(row, "「") || !strings.Contains(row, "[go, web, cli]") {
		t.Errorf("row %q: the title must not take room from details", row)
	}
}
