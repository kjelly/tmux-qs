package main

import (
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestHeldOrderAppendsNewRowsAndClosesRemovedGap(t *testing.T) {
	m := newPreserveTestModel(100, 12, srcDefault, "current", []string{"alpha", "beta", "gamma", "current"})
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(model)

	info := map[string]sessionInfo{}
	for _, name := range []string{"alpha", "gamma", "current"} {
		info[name] = m.sessionInfo[name]
	}
	fresh := m.sessionInfo["alpha"]
	fresh.meta.lastActive = fresh.meta.lastActive.Add(1e12)
	info["newest"] = fresh
	updated, _ = m.Update(itemsMsg{
		src:                srcDefault,
		generation:         m.loadGeneration,
		items:              []string{"newest", "alpha", "gamma", "current"},
		info:               info,
		backgroundTopology: "v2",
	})
	m = updated.(model)

	if got := filteredEntries(m); !slices.Equal(got, []string{"alpha", "gamma", "current", "newest"}) {
		t.Fatalf("order after background refresh = %v, want [alpha gamma current newest]", got)
	}
}

// The session list does not react to waiting state: a watcher update neither
// reorders rows nor marks them. Waiting agents are listed in the Waiting tab.
func TestWaitingUpdateLeavesSessionListUntouched(t *testing.T) {
	m := newPreserveTestModel(100, 12, srcDefault, "current", []string{"alpha", "beta", "gamma", "current"})
	updated, _ := m.Update(watchMsg{
		info: waitingInfo{
			bySession: map[string][]procCount{"gamma": {{name: "codex", count: 1, signal: "idle"}}},
			panes: []waitingPane{
				{session: "gamma", window: "0", index: 0, paneID: "%9", cmd: "codex", state: "turn complete"},
			},
		},
	})
	m = updated.(model)

	if got := filteredEntries(m); !slices.Equal(got, []string{"alpha", "beta", "gamma", "current"}) {
		t.Fatalf("order after waiting update = %v, want unchanged", got)
	}
	row := m.renderEntry(m.filtered[2], false)
	if !strings.Contains(row, "gamma") || strings.Contains(row, "waiting") || strings.Contains(row, "codex") {
		t.Fatalf("session row shows waiting state: %q", row)
	}
}
