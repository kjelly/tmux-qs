package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestReadOnlySelection(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  sourceKind
		row  string
		want string
	}{
		{name: "session", row: "work", want: "work"},
		{name: "qualified session name", row: "[work] name", want: "[work] name"},
		{name: "pane", src: srcPanes, row: "agent pane\twork\t%42", want: "work"},
		{name: "window", src: srcWindows, row: "agent window\twork\t%42", want: "work"},
		{name: "directory", row: "/tmp/work"},
		{name: "file with session name", src: srcFiles, row: "work"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := model{
				src:                tc.src,
				items:              []string{tc.row},
				filtered:           []int{0},
				sessionPaths:       map[string]string{"work": "/work", "[work] name": "/work/name"},
				windowsServerLabel: "other",
			}
			updated, cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}, Alt: true})
			got := updated.(model)
			if tc.want == "" {
				if cmd != nil || got.resultReadOnly || got.errText == "" {
					t.Fatalf("invalid selection quit=%t read-only=%t error=%q", cmd != nil, got.resultReadOnly, got.errText)
				}
				return
			}
			if cmd == nil || !got.resultReadOnly || got.result != tc.want || got.resultPaneID != "" {
				t.Fatalf("selection quit=%t read-only=%t session=%q pane=%q", cmd != nil, got.resultReadOnly, got.result, got.resultPaneID)
			}
			if tc.src == srcWindows && got.resultServer != "other" {
				t.Fatalf("window server = %q, want other", got.resultServer)
			}
		})
	}
}

func TestReadOnlyButtonReceivesClickAfterWrappedTabs(t *testing.T) {
	m := model{
		width:        42,
		height:       24,
		items:        []string{"work"},
		filtered:     []int{0},
		sessionPaths: map[string]string{"work": "/work"},
	}
	row := m.listStartRow() - 1
	if line := strings.Split(m.View(), "\n")[row]; !strings.Contains(line, readOnlyButton) {
		t.Fatalf("header row %d = %q, want %s", row, line, readOnlyButton)
	}
	updated, cmd := m.handleMouse(tea.MouseMsg{X: 2, Y: row, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if cmd == nil || !updated.(model).resultReadOnly {
		t.Fatal("clicking Read-only should select read-only viewing")
	}
}

func TestReadOnlySelectionFromAllServers(t *testing.T) {
	oldMode := allServersMode
	allServersMode = true
	t.Cleanup(func() { allServersMode = oldMode })
	row := "[other] work"
	m := model{
		items:        []string{row},
		filtered:     []int{0},
		sessionPaths: map[string]string{row: "/work"},
	}
	updated, cmd := m.chooseReadOnly()
	got := updated.(model)
	if cmd == nil || !got.resultReadOnly || got.result != "work" || got.resultServer != "other" {
		t.Fatalf("selection: quit=%t read-only=%t session=%q server=%q", cmd != nil, got.resultReadOnly, got.result, got.resultServer)
	}
}

func TestReadOnlyMissingSessionDoesNotMatchPrefix(t *testing.T) {
	withTestTmuxServer(t)
	err := viewReadOnlySession("qs-test", getTmuxServer(), true)
	if err == nil || !strings.Contains(err.Error(), "no longer running") {
		t.Fatalf("missing session error = %v", err)
	}
}
