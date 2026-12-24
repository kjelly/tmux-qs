package main

import (
	"fmt"
	"slices"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func newPreserveTestModel(width, height int, src sourceKind, current string, items []string) model {
	info := make(map[string]sessionInfo, len(items))
	paths := make(map[string]string, len(items))
	meta := make(map[string]sessionMeta, len(items))
	base := time.Unix(5000, 0)
	for i, name := range items {
		si := sessionInfo{
			path: fmt.Sprintf("/tmp/%s", name),
			meta: sessionMeta{lastActive: base.Add(-time.Duration(i) * time.Minute), hasLastAct: true},
		}
		info[name] = si
		paths[name] = si.path
		meta[name] = si.meta
	}
	m := newModel()
	m.width = width
	m.height = height
	m.src = src
	m.mode = modeList
	m.currentSession = current
	m.items = append([]string(nil), items...)
	m.sessionInfo = info
	m.sessionPaths = paths
	m.sessionMeta = meta
	m.annots = map[string]string{}
	m.dirty = map[string]bool{}
	m.pinned = map[string]bool{}
	m.input.Focus()
	m.refilter()
	return m
}

func filteredEntries(m model) []string {
	out := make([]string, len(m.filtered))
	for i, idx := range m.filtered {
		out[i] = m.items[idx]
	}
	return out
}

func withAllServerTestEndpoints(t *testing.T, endpoints []tmuxServerEndpoint) {
	t.Helper()
	oldAll := allServersMode
	oldServer := getTmuxServer()
	allServersMode = true
	setAllServerEndpoints(endpoints)
	t.Cleanup(func() {
		allServersMode = oldAll
		setTmuxServer(oldServer)
		setAllServerEndpoints(nil)
	})
}

func TestPinAndUnpinPreserveSelectionAndCurrentAtBottom(t *testing.T) {
	m := newPreserveTestModel(100, 12, srcDefault, "current", []string{"alpha", "beta", "current"})
	if got := filteredEntries(m); !slices.Equal(got, []string{"alpha", "beta", "current"}) {
		t.Fatalf("initial order = %v, want [alpha beta current]", got)
	}

	// Select beta (row 1).
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(model)
	sel, ok := m.selected()
	if !ok || sel != "beta" || m.cursor != 1 {
		t.Fatalf("before pin: sel=%q cursor=%d, want beta at 1", sel, m.cursor)
	}
	assertSingleVisibleCursorRow(t, m, "beta")

	// Pin beta: beta floats to top (index 0), cursor follows beta, current stays at bottom.
	updated, cmd := m.Update(pinMsg{entry: "beta", pinned: true})
	m = updated.(model)
	if got := filteredEntries(m); !slices.Equal(got, []string{"beta", "alpha", "current"}) {
		t.Fatalf("after pin order = %v, want [beta alpha current]", got)
	}
	sel, _ = m.selected()
	if sel != "beta" || m.cursor != 0 || m.offset != 0 {
		t.Fatalf("after pin: sel=%q cursor=%d offset=%d, want beta at 0 offset 0", sel, m.cursor, m.offset)
	}
	if m.previewEntry != "beta" {
		t.Fatalf("after pin: previewEntry=%q, want beta", m.previewEntry)
	}
	if cmd == nil {
		t.Fatal("expected preview refresh cmd after pin")
	}
	assertSingleVisibleCursorRow(t, m, "📌 beta")

	// Unpin beta: order returns to [alpha, beta, current], cursor follows beta back to index 1.
	updated, cmd = m.Update(pinMsg{entry: "beta", pinned: false})
	m = updated.(model)
	if got := filteredEntries(m); !slices.Equal(got, []string{"alpha", "beta", "current"}) {
		t.Fatalf("after unpin order = %v, want [alpha beta current]", got)
	}
	sel, _ = m.selected()
	if sel != "beta" || m.cursor != 1 {
		t.Fatalf("after unpin: sel=%q cursor=%d, want beta at 1", sel, m.cursor)
	}
	if m.previewEntry != "beta" {
		t.Fatalf("after unpin: previewEntry=%q, want beta", m.previewEntry)
	}
	if cmd == nil {
		t.Fatal("expected preview refresh cmd after unpin")
	}
	assertSingleVisibleCursorRow(t, m, "beta")
}

func TestPinAndUnpinScrolledListSyncScrollAndPreview(t *testing.T) {
	items := make([]string, 0, 14)
	for i := 1; i <= 12; i++ {
		items = append(items, fmt.Sprintf("sess-%02d", i))
	}
	items = append(items, "target", "current")

	m := newPreserveTestModel(100, 11, srcDefault, "current", items)
	// Scroll down to "target" (index 12).
	for i := 0; i < 12; i++ {
		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = updated.(model)
	}
	sel, _ := m.selected()
	if sel != "target" || m.cursor != 12 {
		t.Fatalf("before pin: sel=%q cursor=%d, want target at 12", sel, m.cursor)
	}
	assertSingleVisibleCursorRow(t, m, "target")

	// Pin target -> moves to index 0, viewport scrolls to top.
	updated, _ := m.Update(pinMsg{entry: "target", pinned: true})
	m = updated.(model)
	sel, _ = m.selected()
	if sel != "target" || m.cursor != 0 || m.offset != 0 {
		t.Fatalf("after pin: sel=%q cursor=%d offset=%d, want target at 0 offset 0", sel, m.cursor, m.offset)
	}
	if m.previewEntry != "target" {
		t.Fatalf("after pin: previewEntry=%q, want target", m.previewEntry)
	}
	assertSingleVisibleCursorRow(t, m, "📌 target")

	// Unpin target -> returns to index 12, viewport scrolls back down.
	updated, _ = m.Update(pinMsg{entry: "target", pinned: false})
	m = updated.(model)
	sel, _ = m.selected()
	if sel != "target" || m.cursor != 12 {
		t.Fatalf("after unpin: sel=%q cursor=%d, want target at 12", sel, m.cursor)
	}
	if m.offset == 0 {
		t.Fatalf("after unpin: expected offset > 0 to keep target visible, got 0")
	}
	if m.previewEntry != "target" {
		t.Fatalf("after unpin: previewEntry=%q, want target", m.previewEntry)
	}
	assertSingleVisibleCursorRow(t, m, "target")
}

func TestPinCurrentWorkspaceStaysAtBottomWithEmptyQuery(t *testing.T) {
	for _, src := range []sourceKind{srcDefault, srcAll} {
		t.Run(fmt.Sprintf("src=%d", src), func(t *testing.T) {
			m := newPreserveTestModel(100, 12, src, "current", []string{"alpha", "beta", "current"})
			m.cursor = 2
			m.clampScroll()
			m.previewEntry = "current"

			updated, _ := m.Update(pinMsg{entry: "current", pinned: true})
			m = updated.(model)
			got := filteredEntries(m)
			if !slices.Equal(got, []string{"alpha", "beta", "current"}) {
				t.Fatalf("order after pinning current = %v, want [alpha beta current]", got)
			}
			sel, _ := m.selected()
			if sel != "current" || m.cursor != 2 {
				t.Fatalf("sel=%q cursor=%d, want current at 2", sel, m.cursor)
			}
			if m.previewEntry != "current" {
				t.Fatalf("previewEntry=%q, want current", m.previewEntry)
			}
		})
	}
}

func TestSelectionIdentityDistinguishesServersForSession(t *testing.T) {
	srvA := tmuxServerSpec{flag: "-S", value: "/tmp/tmux-test/srv-a"}
	srvB := tmuxServerSpec{flag: "-S", value: "/tmp/tmux-test/srv-b"}
	withAllServerTestEndpoints(t, []tmuxServerEndpoint{
		{label: "srv-a", spec: srvA},
		{label: "srv-b", spec: srvB},
	})
	setTmuxServer(srvA)

	items := []string{"[srv-a] dev", "[srv-b] dev", "[srv-a] other"}
	m := newPreserveTestModel(100, 12, srcAll, "", items)
	// Select [srv-b] dev.
	m.cursor = 1
	m.clampScroll()
	if sel, _ := m.selected(); sel != "[srv-b] dev" {
		t.Fatalf("setup sel=%q, want [srv-b] dev", sel)
	}

	// Pin [srv-a] other so ordering shifts; selection must stay on [srv-b] dev.
	updated, _ := m.Update(pinMsg{entry: "[srv-a] other", pinned: true})
	m = updated.(model)
	sel, _ := m.selected()
	if sel != "[srv-b] dev" || m.cursor != 2 {
		t.Fatalf("after reorder: sel=%q cursor=%d, want [srv-b] dev at 2", sel, m.cursor)
	}
	if m.previewEntry != "[srv-b] dev" {
		t.Fatalf("previewEntry=%q, want [srv-b] dev", m.previewEntry)
	}

	// Pin [srv-b] dev itself; must track [srv-b] dev, not [srv-a] dev.
	updated, _ = m.Update(pinMsg{entry: "[srv-b] dev", pinned: true})
	m = updated.(model)
	sel, _ = m.selected()
	if sel != "[srv-b] dev" {
		t.Fatalf("after pinning [srv-b] dev: sel=%q, want [srv-b] dev", sel)
	}
	if m.previewEntry != "[srv-b] dev" {
		t.Fatalf("previewEntry=%q, want [srv-b] dev", m.previewEntry)
	}
}

func TestSelectionIdentityDistinguishesServerAndPane(t *testing.T) {
	srvA := tmuxServerSpec{flag: "-S", value: "/tmp/tmux-test/srv-a"}
	srvB := tmuxServerSpec{flag: "-S", value: "/tmp/tmux-test/srv-b"}
	withAllServerTestEndpoints(t, []tmuxServerEndpoint{
		{label: "srv-a", spec: srvA},
		{label: "srv-b", spec: srvB},
	})
	setTmuxServer(srvA)

	rowA := "dev:0.0 [bash]\t[srv-a] dev\t%3\t/tmp/a"
	rowB := "dev:0.0 [vim]\t[srv-b] dev\t%3\t/tmp/b"
	m := newPreserveTestModel(100, 12, srcPanes, "", []string{rowA, rowB})
	m.cursor = 1
	m.clampScroll()
	m.previewEntry = rowB

	// Background refresh updates rowB's display title and reorders rows.
	rowBUpdated := "dev:0.0 [claude]\t[srv-b] dev\t%3\t/tmp/b"
	m.loadGeneration = 1
	updated, _ := m.Update(itemsMsg{
		generation:         1,
		src:                srcPanes,
		backgroundTopology: "v2",
		items:              []string{rowBUpdated, rowA},
		info:               m.sessionInfo,
	})
	m = updated.(model)
	sel, _ := m.selected()
	if sel != rowBUpdated || m.cursor != 0 {
		t.Fatalf("after background pane refresh: sel=%q cursor=%d, want %q at 0", sel, m.cursor, rowBUpdated)
	}
	if m.previewEntry != rowBUpdated {
		t.Fatalf("previewEntry=%q, want %q", m.previewEntry, rowBUpdated)
	}

	// Direct identity check: same session and paneID on different servers must not match.
	idA, okA := m.selectionIdentityFor(rowA)
	idB, okB := m.selectionIdentityFor(rowB)
	if !okA || !okB {
		t.Fatal("expected valid selection identities")
	}
	if idA.matches(idB) {
		t.Fatalf("expected identities on different servers not to match: %+v vs %+v", idA, idB)
	}
}

func TestWatchReorderPreservesSelectionAndUpdatesPreview(t *testing.T) {
	m := newPreserveTestModel(100, 12, srcDefault, "current", []string{"alpha", "beta", "gamma", "current"})
	m.floatWaiting = true
	m.cursor = 1
	m.clampScroll()
	m.previewEntry = "beta"

	// gamma starts waiting and floats above alpha and beta; current stays at bottom.
	updated, _ := m.Update(watchMsg{
		info: waitingInfo{
			bySession: map[string][]procCount{"gamma": {{name: "codex", count: 1}}},
			panes: []waitingPane{
				{session: "gamma", window: "0", index: 0, paneID: "%9", cmd: "codex", state: "turn complete"},
			},
		},
	})
	m = updated.(model)
	if got := filteredEntries(m); !slices.Equal(got, []string{"gamma", "alpha", "beta", "current"}) {
		t.Fatalf("order after waiting update = %v, want [gamma alpha beta current]", got)
	}
	sel, _ := m.selected()
	if sel != "beta" || m.cursor != 2 {
		t.Fatalf("after watch reorder: sel=%q cursor=%d, want beta at 2", sel, m.cursor)
	}
	if m.previewEntry != "beta" {
		t.Fatalf("previewEntry=%q, want beta", m.previewEntry)
	}
	assertSingleVisibleCursorRow(t, m, "beta")
}

func TestWatchSelectedBelowFoldFloatsToTopAndSyncsViewport(t *testing.T) {
	items := make([]string, 0, 14)
	for i := 1; i <= 12; i++ {
		items = append(items, fmt.Sprintf("sess-%02d", i))
	}
	items = append(items, "agent", "current")
	m := newPreserveTestModel(100, 11, srcAll, "current", items)
	m.floatWaiting = true
	m.cursor = 12
	m.clampScroll()
	m.previewEntry = "agent"

	updated, _ := m.Update(watchMsg{
		info: waitingInfo{
			bySession: map[string][]procCount{"agent": {{name: "claude", count: 1}}},
			panes: []waitingPane{
				{session: "agent", window: "0", index: 0, paneID: "%5", cmd: "claude", state: "approval needed"},
			},
		},
	})
	m = updated.(model)
	sel, _ := m.selected()
	if sel != "agent" || m.cursor != 0 || m.offset != 0 {
		t.Fatalf("after selected agent waits: sel=%q cursor=%d offset=%d, want agent at 0 offset 0", sel, m.cursor, m.offset)
	}
	if got := filteredEntries(m); got[len(got)-1] != "current" {
		t.Fatalf("expected current at bottom, got %v", got)
	}
	if m.previewEntry != "agent" {
		t.Fatalf("previewEntry=%q, want agent", m.previewEntry)
	}
	assertSingleVisibleCursorRow(t, m, "agent")
}

func TestWatchWaitingPaneRelabelAndDisappearClearsConfirm(t *testing.T) {
	initial := waitingInfo{
		panes: []waitingPane{
			{session: "alpha", window: "0", index: 0, paneID: "%1", cmd: "codex", state: "approval needed", ttyIdle: 10 * time.Second},
			{session: "beta", window: "0", index: 1, paneID: "%2", cmd: "claude", state: "turn complete", ttyIdle: 5 * time.Second},
			{session: "gamma", window: "0", index: 0, paneID: "%3", cmd: "codex", state: "possibly stalled", ttyIdle: 2 * time.Second},
		},
	}
	rows := waitingPaneRows(initial)
	m := newPreserveTestModel(100, 12, srcWaiting, "", rows)
	m.waiting = initial
	m.cursor = 1
	m.clampScroll()
	m.previewEntry = rows[1]

	// Relabel and promote beta (%2) to top.
	relabeled := waitingInfo{
		panes: []waitingPane{
			{session: "beta", window: "0", index: 1, paneID: "%2", cmd: "claude", state: "approval needed", task: "needs review", ttyIdle: 20 * time.Second},
			{session: "alpha", window: "0", index: 0, paneID: "%1", cmd: "codex", state: "turn complete", ttyIdle: 5 * time.Second},
			{session: "gamma", window: "0", index: 0, paneID: "%3", cmd: "codex", state: "possibly stalled", ttyIdle: 2 * time.Second},
		},
	}
	updated, _ := m.Update(watchMsg{info: relabeled})
	m = updated.(model)
	wantRows := waitingPaneRows(relabeled)
	sel, _ := m.selected()
	if sel != wantRows[0] || m.cursor != 0 {
		t.Fatalf("after relabel: sel=%q cursor=%d, want %q at 0", sel, m.cursor, wantRows[0])
	}
	if m.previewEntry != wantRows[0] {
		t.Fatalf("previewEntry=%q, want %q", m.previewEntry, wantRows[0])
	}

	// Arm kill confirmation on gamma (last row), then remove gamma.
	m.cursor = 2
	m.clampScroll()
	gammaRow, _ := m.selected()
	m.previewEntry = gammaRow
	m.pendingKill = gammaRow
	m.errText = "press Ctrl-d again to kill " + gammaRow
	m.vimLastKey = "d"

	withoutGamma := waitingInfo{
		panes: relabeled.panes[:2],
	}
	updated, _ = m.Update(watchMsg{info: withoutGamma})
	m = updated.(model)
	sel, _ = m.selected()
	if sel != wantRows[1] || m.cursor != 1 {
		t.Fatalf("after last item disappeared: sel=%q cursor=%d, want %q at 1", sel, m.cursor, wantRows[1])
	}
	if m.pendingKill != "" || m.errText != "" || m.vimLastKey != "" {
		t.Fatalf("expected confirmation cleared, got pendingKill=%q errText=%q vimLastKey=%q", m.pendingKill, m.errText, m.vimLastKey)
	}
	if m.previewEntry != wantRows[1] {
		t.Fatalf("previewEntry=%q, want %q", m.previewEntry, wantRows[1])
	}
	assertSingleVisibleCursorRow(t, m, "turn complete now · alpha")

	// Also test removing the middle item (index 0 of 2 -> clamps to remaining item).
	m.cursor = 0
	m.clampScroll()
	firstRow, _ := m.selected()
	m.pendingKill = firstRow
	m.errText = "press dd again to kill " + firstRow
	m.vimLastKey = "d"

	onlyAlpha := waitingInfo{
		panes: []waitingPane{relabeled.panes[1]},
	}
	updated, _ = m.Update(watchMsg{info: onlyAlpha})
	m = updated.(model)
	sel, _ = m.selected()
	if sel != wantRows[1] || m.cursor != 0 {
		t.Fatalf("after first item disappeared: sel=%q cursor=%d, want %q at 0", sel, m.cursor, wantRows[1])
	}
	if m.pendingKill != "" || m.errText != "" || m.vimLastKey != "" {
		t.Fatalf("expected confirmation cleared, got pendingKill=%q errText=%q vimLastKey=%q", m.pendingKill, m.errText, m.vimLastKey)
	}
	if m.previewEntry != wantRows[1] {
		t.Fatalf("previewEntry=%q, want %q", m.previewEntry, wantRows[1])
	}
}

func TestAnnotMsgPreservesSelectionAndSyncsPreview(t *testing.T) {
	items := []string{"/tmp/dir-a", "/tmp/dir-b", "/tmp/dir-c"}
	m := newModel()
	m.width = 100
	m.height = 12
	m.src = srcDefault
	m.mode = modeList
	m.items = items
	m.sessionInfo = map[string]sessionInfo{}
	m.sessionPaths = map[string]string{}
	m.sessionMeta = map[string]sessionMeta{}
	m.annots = map[string]string{}
	m.zoxideScores = map[string]float64{
		"/tmp/dir-a": 100,
		"/tmp/dir-b": 50,
		"/tmp/dir-c": 10,
	}
	m.loadGeneration = 1
	m.refilter()

	// Select /tmp/dir-b (index 1).
	m.cursor = 1
	m.clampScroll()
	m.previewEntry = "/tmp/dir-b"

	// Git annotation arrives: /tmp/dir-c is a git repo so it floats to index 0.
	updated, _ := m.Update(annotMsg{
		generation: 1,
		entries:    items,
		values:     map[string]string{"/tmp/dir-c": "main"},
	})
	m = updated.(model)
	if got := filteredEntries(m); !slices.Equal(got, []string{"/tmp/dir-c", "/tmp/dir-a", "/tmp/dir-b"}) {
		t.Fatalf("order after annotMsg = %v, want [dir-c dir-a dir-b]", got)
	}
	sel, _ := m.selected()
	if sel != "/tmp/dir-b" || m.cursor != 2 {
		t.Fatalf("after annotMsg: sel=%q cursor=%d, want /tmp/dir-b at 2", sel, m.cursor)
	}
	if m.previewEntry != "/tmp/dir-b" {
		t.Fatalf("previewEntry=%q, want /tmp/dir-b", m.previewEntry)
	}
	assertSingleVisibleCursorRow(t, m, "/tmp/dir-b")
}

func TestSourceEnrichmentPreservesSelectionAndCurrentAtBottom(t *testing.T) {
	m := newPreserveTestModel(100, 12, srcDefault, "current", []string{"alpha", "beta", "current"})
	m.loadGeneration = 2
	m.sourceBaseItems = []string{"alpha", "beta", "current"}
	m.cursor = 1
	m.clampScroll()
	m.previewEntry = "beta"

	updated, _ := m.Update(sourceEnrichmentMsg{
		generation: 2,
		items:      []string{"/tmp/z-one", "/tmp/z-two"},
		zoxideScores: map[string]float64{
			"/tmp/z-one": 90,
			"/tmp/z-two": 40,
		},
	})
	m = updated.(model)
	got := filteredEntries(m)
	if got[len(got)-1] != "current" {
		t.Fatalf("expected current at bottom after enrichment, got %v", got)
	}
	sel, _ := m.selected()
	if sel != "beta" {
		t.Fatalf("after enrichment: sel=%q, want beta", sel)
	}
	if m.previewEntry != "beta" {
		t.Fatalf("previewEntry=%q, want beta", m.previewEntry)
	}
	assertSingleVisibleCursorRow(t, m, "beta")
}

func TestBackgroundItemsRemovalSelectsAdjacentAndClearsConfirm(t *testing.T) {
	m := newPreserveTestModel(100, 12, srcDefault, "current", []string{"alpha", "beta", "gamma", "current"})
	m.loadGeneration = 3
	m.cursor = 1
	m.clampScroll()
	m.previewEntry = "beta"
	m.pendingKill = "beta"
	m.errText = "press Ctrl-d again to kill beta"
	m.vimLastKey = "d"

	nextInfo := map[string]sessionInfo{
		"alpha":   m.sessionInfo["alpha"],
		"gamma":   m.sessionInfo["gamma"],
		"current": m.sessionInfo["current"],
	}
	updated, _ := m.Update(itemsMsg{
		generation:         3,
		src:                srcDefault,
		backgroundTopology: "v2",
		items:              []string{"alpha", "gamma", "current"},
		info:               nextInfo,
	})
	m = updated.(model)
	if got := filteredEntries(m); !slices.Equal(got, []string{"alpha", "gamma", "current"}) {
		t.Fatalf("order after background removal = %v, want [alpha gamma current]", got)
	}
	sel, _ := m.selected()
	if sel != "gamma" || m.cursor != 1 {
		t.Fatalf("after removal: sel=%q cursor=%d, want gamma at 1", sel, m.cursor)
	}
	if m.pendingKill != "" || m.errText != "" || m.vimLastKey != "" {
		t.Fatalf("expected confirmation cleared, got pendingKill=%q errText=%q vimLastKey=%q", m.pendingKill, m.errText, m.vimLastKey)
	}
	if m.previewEntry != "gamma" {
		t.Fatalf("previewEntry=%q, want gamma", m.previewEntry)
	}
	assertSingleVisibleCursorRow(t, m, "gamma")
}

func TestWatchWaitingPaneRelabelKeepsPreviewScroll(t *testing.T) {
	info := waitingInfo{panes: []waitingPane{
		{session: "alpha", window: "0", paneID: "%1", cmd: "codex", state: "turn complete", ttyIdle: 2 * time.Minute},
	}}
	rows := waitingPaneRows(info)
	m := newPreserveTestModel(100, 12, srcWaiting, "", rows)
	m.waiting = info
	m.previewEntry = rows[0]
	m.previewContent = "scrolled output"
	m.previewOffset = 3
	m.previewFollowTail = false

	// The same pane only ages, which changes its row label.
	aged := waitingInfo{panes: []waitingPane{info.panes[0]}}
	aged.panes[0].ttyIdle = 3 * time.Minute
	updated, cmd := m.Update(watchMsg{info: aged})
	m = updated.(model)

	if want := waitingPaneRows(aged)[0]; m.previewEntry != want {
		t.Fatalf("previewEntry=%q, want %q", m.previewEntry, want)
	}
	if cmd == nil || m.previewContent != "scrolled output" || m.previewOffset != 3 || m.previewFollowTail {
		t.Fatalf("relabel reset preview: content=%q offset=%d followTail=%v", m.previewContent, m.previewOffset, m.previewFollowTail)
	}
}
