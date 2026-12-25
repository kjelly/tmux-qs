package main

import (
	"slices"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func gammaWaitingMsg() watchMsg {
	return watchMsg{
		info: waitingInfo{
			bySession: map[string][]procCount{"gamma": {{name: "codex", count: 1}}},
			panes: []waitingPane{
				{session: "gamma", window: "0", index: 0, paneID: "%9", cmd: "codex", state: "turn complete"},
			},
		},
	}
}

func TestWatchReorderHeldAfterKeyInteraction(t *testing.T) {
	m := newPreserveTestModel(100, 12, srcDefault, "current", []string{"alpha", "beta", "gamma", "current"})
	m.floatWaiting = true

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(model)
	updated, _ = m.Update(gammaWaitingMsg())
	m = updated.(model)

	if got := filteredEntries(m); !slices.Equal(got, []string{"alpha", "beta", "gamma", "current"}) {
		t.Fatalf("order after waiting update = %v, want unchanged", got)
	}
	if sel, _ := m.selected(); sel != "beta" || m.cursor != 1 {
		t.Fatalf("sel=%q cursor=%d, want beta at 1", sel, m.cursor)
	}
	if !m.isWaitingEntry("gamma") {
		t.Fatal("gamma should still be marked waiting")
	}

	// A query change is a user action and sorts normally again.
	m.refilter()
	if got := filteredEntries(m); !slices.Equal(got, []string{"gamma", "alpha", "beta", "current"}) {
		t.Fatalf("order after user refilter = %v, want gamma floated", got)
	}
}

func TestWatchReorderHeldAfterMouseMotion(t *testing.T) {
	m := newPreserveTestModel(100, 12, srcDefault, "current", []string{"alpha", "beta", "gamma", "current"})
	m.floatWaiting = true

	updated, _ := m.Update(tea.MouseMsg{X: 2, Y: 5, Action: tea.MouseActionMotion})
	m = updated.(model)
	updated, _ = m.Update(gammaWaitingMsg())
	m = updated.(model)

	if got := filteredEntries(m); !slices.Equal(got, []string{"alpha", "beta", "gamma", "current"}) {
		t.Fatalf("order after waiting update = %v, want unchanged", got)
	}
}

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

func TestFreshListReleasesHeldOrder(t *testing.T) {
	m := newPreserveTestModel(100, 12, srcDefault, "current", []string{"alpha", "beta", "gamma", "current"})
	m.floatWaiting = true
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(model)

	updated, _ = m.Update(itemsMsg{
		src:        srcDefault,
		generation: m.loadGeneration,
		items:      []string{"alpha", "beta", "gamma", "current"},
		info:       m.sessionInfo,
	})
	m = updated.(model)
	updated, _ = m.Update(gammaWaitingMsg())
	m = updated.(model)

	if got := filteredEntries(m); !slices.Equal(got, []string{"gamma", "alpha", "beta", "current"}) {
		t.Fatalf("order after reload + waiting update = %v, want gamma floated", got)
	}
}
