package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func mockAgents(t *testing.T, available bool) {
	t.Helper()
	oldLookPath := lookPath
	lookPath = func(name string) (string, error) {
		if available {
			return "/mock/bin/" + name, nil
		}
		return "", errors.New("not found")
	}
	t.Cleanup(func() { lookPath = oldLookPath })
}

func makeFakeGitDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func findActionItem(m model, id actionMenuItemID) (int, actionMenuItem, bool) {
	for i, item := range m.actionsMenu.items {
		if item.id == id {
			return i, item, true
		}
	}
	return -1, actionMenuItem{}, false
}

func actionsItemRow(m model, idx int) int {
	for r, vr := range m.actionsVisualRows() {
		if !vr.isHeader && vr.itemIdx == idx {
			return 2 + (r - m.actionsMenu.offset)
		}
	}
	return -1
}

func TestActionsButtonReceivesClickAfterWrappedTabs(t *testing.T) {
	withCleanCacheEnv(t)
	resetConfigCache()
	mockAgents(t, true)

	for _, width := range []int{100, 42} {
		m := newModel()
		m.width = width
		m.height = 24
		m.items = []string{"work"}
		m.sessionPaths = map[string]string{"work": t.TempDir()}
		m.refilter()

		row := m.listStartRow() - 1
		line := strings.Split(m.View(), "\n")[row]
		if !strings.Contains(line, readOnlyButton) || !strings.Contains(line, actionsButton) {
			t.Fatalf("width=%d header row %d = %q, want both %s and %s", width, row, line, readOnlyButton, actionsButton)
		}

		// Read-only button click at X=2 must still work.
		ro, roCmd := m.handleMouse(tea.MouseMsg{X: 2, Y: row, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		if roCmd == nil || !ro.(model).resultReadOnly {
			t.Fatalf("width=%d clicking Read-only should trigger read-only view", width)
		}

		// Actions button click opens modeActions.
		start := m.headerButtons()[1].x
		act, _ := m.handleMouse(tea.MouseMsg{X: start + 1, Y: row, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		got := act.(model)
		if got.mode != modeActions {
			t.Fatalf("width=%d clicking Actions entered mode %v, want modeActions", width, got.mode)
		}
		if got.actionsMenu.targetLabel != "work" || got.actionsMenu.sourceLabel != "Sessions" {
			t.Fatalf("width=%d target=%q source=%q, want work / Sessions", width, got.actionsMenu.targetLabel, got.actionsMenu.sourceLabel)
		}
	}
}

func TestActionsButtonEmptyListOpensGeneralActions(t *testing.T) {
	withCleanCacheEnv(t)
	resetConfigCache()
	m := newModel()
	m.width = 100
	m.height = 24
	row := m.listStartRow() - 1
	start := m.headerButtons()[1].x
	updated, _ := m.handleMouse(tea.MouseMsg{X: start, Y: row, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	got := updated.(model)
	if got.mode != modeActions || got.errText != "" || got.actionsMenu.targetLabel != actionsNoTargetLabel {
		t.Fatalf("empty list Actions: mode=%v err=%q target=%q", got.mode, got.errText, got.actionsMenu.targetLabel)
	}
	// No row is selected, so only the General actions are offered.
	var ids []actionMenuItemID
	for _, item := range got.actionsMenu.items {
		if !item.general || item.destructive || item.disabled {
			t.Fatalf("empty list offers %+v, want enabled General items only", item)
		}
		ids = append(ids, item.id)
	}
	if want := []actionMenuItemID{actionItemNewSession, actionItemTagFilter, actionItemGroupFilter, actionItemCleanup, actionItemHelp}; !slices.Equal(ids, want) {
		t.Fatalf("empty list items = %v, want %v", ids, want)
	}
	if view := got.View(); !strings.Contains(view, actionsGeneralHdr) || strings.Contains(view, actionsDestructiveHdr) {
		t.Fatalf("empty list view:\n%s", view)
	}

	// New session opens its editor, so a controller can create a workspace.
	idx, _, _ := findActionItem(got, actionItemNewSession)
	got.actionsMenu.cursor = idx
	created, _ := got.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if cm := created.(model); cm.mode != modeActionInput || cm.actionKind != actionNewSession {
		t.Fatalf("New session: mode=%v kind=%v", cm.mode, cm.actionKind)
	}
}

func TestActionsMenuGeneralSection(t *testing.T) {
	withCleanCacheEnv(t)
	resetConfigCache()
	m := newModel()
	m.width, m.height = 100, 40
	m.items = []string{"work"}
	m.sessionPaths = map[string]string{"work": t.TempDir()}
	m.refilter()

	opened, _ := m.openActionsMenu()
	menu := opened.(model)
	// Order: target actions, General, then Destructive last.
	generalAt, killAt := -1, -1
	for i, item := range menu.actionsMenu.items {
		if item.general && generalAt < 0 {
			generalAt = i
		}
		if item.destructive {
			killAt = i
		}
		if item.general && (i < generalAt || killAt >= 0) {
			t.Fatalf("General item %q is outside its section", item.label)
		}
	}
	if generalAt <= 0 || killAt != len(menu.actionsMenu.items)-1 {
		t.Fatalf("sections: general starts at %d, kill at %d of %d", generalAt, killAt, len(menu.actionsMenu.items))
	}
	if _, _, ok := findActionItem(menu, actionItemUndo); ok {
		t.Fatal("Undo should be hidden when nothing was killed")
	}
	for _, id := range []actionMenuItemID{actionItemWindows, actionItemCopyPath} {
		if _, item, ok := findActionItem(menu, id); !ok || item.disabled || item.general {
			t.Fatalf("target item %v = %+v ok=%v, want enabled target action", id, item, ok)
		}
	}
	view := menu.View()
	if g, d := strings.Index(view, actionsGeneralHdr), strings.Index(view, actionsDestructiveHdr); g < 0 || d < g {
		t.Fatalf("headers out of order:\n%s", view)
	}

	// Help opens over the menu and closes back to it.
	idx, _, _ := findActionItem(menu, actionItemHelp)
	menu.actionsMenu.cursor = idx
	help, _ := menu.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if help.(model).mode != modeHelp {
		t.Fatalf("Help item: mode=%v", help.(model).mode)
	}
	if closed, _ := help.(model).handleKey(tea.KeyMsg{Type: tea.KeyEsc}); closed.(model).mode != modeActions {
		t.Fatalf("closing Help: mode=%v, want the Actions menu", closed.(model).mode)
	}

	// Cleanup is reachable without its shortcut and Esc returns to the list.
	idx, _, _ = findActionItem(menu, actionItemCleanup)
	menu.actionsMenu.cursor = idx
	cleanup, _ := menu.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if cm := cleanup.(model); cm.mode != modeList || cm.src != srcCleanup || len(cm.returnStack) == 0 {
		t.Fatalf("Cleanup item: mode=%v src=%v stack=%d", cm.mode, cm.src, len(cm.returnStack))
	}

	// After a kill the menu offers Undo, first in General.
	m.killedUndo = []serverResurrectSnapshot{{}}
	opened, _ = m.openActionsMenu()
	menu = opened.(model)
	idx, item, ok := findActionItem(menu, actionItemUndo)
	if !ok || !item.general || idx != generalAt {
		t.Fatalf("Undo item = %+v at %d ok=%v, want first General item at %d", item, idx, ok, generalAt)
	}
	menu.actionsMenu.cursor = idx
	undone, cmd := menu.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if um := undone.(model); cmd == nil || um.mode != modeList || len(um.killedUndo) != 0 {
		t.Fatalf("Undo item: cmd=%v mode=%v killedUndo=%d", cmd != nil, um.mode, len(um.killedUndo))
	}
}

func TestActionsMenuAvailabilityBySource(t *testing.T) {
	withCleanCacheEnv(t)
	resetConfigCache()
	mockAgents(t, true)

	gitDir := makeFakeGitDir(t)
	plainDir := t.TempDir()

	// Running tmux session in a Git repo: all items enabled.
	t.Run("running git session", func(t *testing.T) {
		m := newModel()
		m.width, m.height = 100, 24
		m.src = srcDefault
		m.items = []string{"work"}
		m.sessionPaths = map[string]string{"work": gitDir}
		m.refilter()
		updated, _ := m.openActionsMenu()
		got := updated.(model)
		for _, item := range got.actionsMenu.items {
			if item.disabled {
				t.Fatalf("expected %q enabled for running git session, got disabled (%q)", item.label, item.reason)
			}
		}
		if !strings.Contains(got.View(), actionsDestructiveHdr) {
			t.Fatalf("expected destructive section header in Actions view:\n%s", got.View())
		}
	})

	// Non-running plain directory: tmux-only, git-branch, and worktree items disabled with reasons.
	t.Run("non-running plain directory", func(t *testing.T) {
		m := newModel()
		m.width, m.height = 100, 24
		m.src = srcZoxide
		m.items = []string{plainDir}
		m.refilter()
		updated, _ := m.openActionsMenu()
		got := updated.(model)
		for _, id := range []actionMenuItemID{
			actionItemSnippets, actionItemReadOnly, actionItemNote,
			actionItemAgentWorktree, actionItemBranch, actionItemRename,
			actionItemEink, actionItemKill,
		} {
			_, item, ok := findActionItem(got, id)
			if !ok || !item.disabled || item.reason == "" {
				t.Fatalf("item %v = (%+v, ok=%v), want disabled with reason", id, item, ok)
			}
		}
		for _, id := range []actionMenuItemID{actionItemConnect, actionItemPin, actionItemAgent} {
			_, item, ok := findActionItem(got, id)
			if !ok || item.disabled {
				t.Fatalf("item %v = (%+v, ok=%v), want enabled", id, item, ok)
			}
		}
	})

	// Non-running git directory: branches and worktree enabled, tmux-only disabled.
	t.Run("non-running git directory", func(t *testing.T) {
		m := newModel()
		m.width, m.height = 100, 24
		m.src = srcZoxide
		m.items = []string{gitDir}
		m.refilter()
		updated, _ := m.openActionsMenu()
		got := updated.(model)
		for _, id := range []actionMenuItemID{actionItemBranch, actionItemAgentWorktree} {
			_, item, ok := findActionItem(got, id)
			if !ok || item.disabled {
				t.Fatalf("item %v = (%+v, ok=%v), want enabled for git dir", id, item, ok)
			}
		}
		_, ro, _ := findActionItem(got, actionItemReadOnly)
		if !ro.disabled || ro.reason == "" {
			t.Fatalf("read-only should be disabled for non-running git dir: %+v", ro)
		}
	})

	// Pane/tmux/waiting rows with envelope enable tmux actions.
	for _, src := range []sourceKind{srcPanes, srcTmux, srcWaiting} {
		t.Run("pane source "+sourceDisplayName(src), func(t *testing.T) {
			m := newModel()
			m.width, m.height = 100, 24
			m.src = src
			m.items = []string{"pane title\twork\t%12"}
			m.sessionPaths = map[string]string{"work": gitDir}
			m.refilter()
			updated, _ := m.openActionsMenu()
			got := updated.(model)
			if got.actionsMenu.targetLabel != "work (%12)" {
				t.Fatalf("targetLabel = %q, want work (%%12)", got.actionsMenu.targetLabel)
			}
			for _, id := range []actionMenuItemID{actionItemSnippets, actionItemReadOnly, actionItemNote, actionItemRename, actionItemEink, actionItemKill} {
				_, item, ok := findActionItem(got, id)
				if !ok || item.disabled {
					t.Fatalf("src=%v item %v = (%+v, ok=%v), want enabled", src, id, item, ok)
				}
			}
		})
	}

	// Non-workspace sources expose only their primary action and Help.
	for _, tc := range []struct {
		src   sourceKind
		label string
	}{
		{srcCommands, "Run command"},
		{srcFiles, "Open file"},
		{srcSSH, "Connect"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			m := newModel()
			m.width, m.height = 100, 24
			m.src = tc.src
			m.items = []string{"entry"}
			m.refilter()
			updated, _ := m.openActionsMenu()
			got := updated.(model)
			items := got.actionsMenu.items
			if len(items) != 2 || items[0].label != tc.label || items[1].id != actionItemHelp || !items[1].general {
				t.Fatalf("src=%v items=%+v, want %q then Help", tc.src, items, tc.label)
			}
		})
	}
}

func TestActionsMenuNoAgentsShowsDisabledReason(t *testing.T) {
	withCleanCacheEnv(t)
	resetConfigCache()
	mockAgents(t, false)

	m := newModel()
	m.width, m.height = 100, 24
	m.items = []string{"work"}
	m.sessionPaths = map[string]string{"work": makeFakeGitDir(t)}
	m.refilter()
	updated, _ := m.openActionsMenu()
	got := updated.(model)
	for _, id := range []actionMenuItemID{actionItemAgent, actionItemAgentWorktree} {
		idx, item, ok := findActionItem(got, id)
		if !ok || !item.disabled || !strings.Contains(item.reason, "no monitored AI agents") {
			t.Fatalf("item %v = (%+v, ok=%v), want disabled with agent reason", id, item, ok)
		}
		got.actionsMenu.cursor = idx
		after, cmd := got.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
		am := after.(model)
		if cmd != nil || am.mode != modeActions || am.errText != item.reason {
			t.Fatalf("pressing Enter on disabled %q: mode=%v cmd=%v err=%q", item.label, am.mode, cmd != nil, am.errText)
		}
		row := actionsItemRow(am, idx)
		clicked, cmd := am.handleMouse(tea.MouseMsg{X: 4, Y: row, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		cm := clicked.(model)
		if cmd != nil || cm.mode != modeActions || cm.errText != item.reason {
			t.Fatalf("clicking disabled %q: mode=%v cmd=%v err=%q", item.label, cm.mode, cmd != nil, cm.errText)
		}
	}
}

func TestActionsMenuShowsConfiguredShortcuts(t *testing.T) {
	withCleanCacheEnv(t)
	resetConfigCache()
	mockAgents(t, true)

	cfg := defaultConfig
	cfg.Keybindings = map[string][]string{
		"pin":       {"alt+p"},
		"read-only": {"ctrl+alt+l"},
	}
	m := newModel()
	m.width, m.height = 100, 24
	m.resolvedCfg = cfg
	m.keymap = buildKeymap(cfg)
	m.items = []string{"work"}
	m.sessionPaths = map[string]string{"work": makeFakeGitDir(t)}
	m.refilter()

	updated, _ := m.openActionsMenu()
	got := updated.(model)
	_, pin, _ := findActionItem(got, actionItemPin)
	if pin.shortcut != "Alt-p" {
		t.Fatalf("pin shortcut = %q, want Alt-p", pin.shortcut)
	}
	_, ro, _ := findActionItem(got, actionItemReadOnly)
	if ro.shortcut != "Ctrl-Alt-l" && ro.shortcut != "Ctrl-alt-l" {
		t.Fatalf("read-only shortcut = %q, want Ctrl-alt-l", ro.shortcut)
	}
	_, kill, _ := findActionItem(got, actionItemKill)
	if kill.shortcut != "Ctrl-d" {
		t.Fatalf("kill shortcut = %q, want Ctrl-d", kill.shortcut)
	}
}

func TestActionsMenuPinLabelReflectsStateAndToggles(t *testing.T) {
	withCleanCacheEnv(t)
	resetConfigCache()

	m := newModel()
	m.width, m.height = 100, 24
	m.items = []string{"work"}
	m.sessionPaths = map[string]string{"work": t.TempDir()}
	m.pinned = map[string]bool{"work": true}
	m.refilter()

	updated, _ := m.openActionsMenu()
	got := updated.(model)
	idx, pin, _ := findActionItem(got, actionItemPin)
	if pin.label != "Unpin workspace" {
		t.Fatalf("pin label = %q, want Unpin workspace", pin.label)
	}
	row := actionsItemRow(got, idx)
	click := tea.MouseMsg{X: 4, Y: row, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}
	// The first click only selects; the second one runs the item.
	selected, cmd := got.handleMouse(click)
	if sm := selected.(model); cmd != nil || sm.mode != modeActions || sm.actionsMenu.cursor != idx {
		t.Fatalf("first click: cmd=%v mode=%v cursor=%d, want item %d selected only", cmd != nil, sm.mode, sm.actionsMenu.cursor, idx)
	}
	after, cmd := selected.(model).handleMouse(click)
	if cmd == nil {
		t.Fatal("clicking the selected Unpin should return togglePinCmd")
	}
	msg, ok := cmd().(pinMsg)
	if !ok || msg.entry != "work" || msg.pinned {
		t.Fatalf("pinMsg = %+v (ok=%v), want {work false}", msg, ok)
	}
	if after.(model).mode != modeList {
		t.Fatalf("after pin action mode = %v, want modeList", after.(model).mode)
	}
}

func TestActionsMenuNavigationAndEscRestoresList(t *testing.T) {
	withCleanCacheEnv(t)
	resetConfigCache()
	mockAgents(t, true)

	m := newModel()
	m.width, m.height = 100, 8 // small height to exercise scrolling
	m.items = []string{"alpha", "beta", "gamma"}
	m.sessionPaths = map[string]string{"alpha": t.TempDir(), "beta": t.TempDir(), "gamma": t.TempDir()}
	m.input.SetValue("be")
	m.refilter()
	m.previewEntry = "beta"
	m.previewContent = strings.Repeat("preview line\n", 30)
	m.previewOffset = 2

	updated, _ := m.openActionsMenu()
	got := updated.(model)
	if got.mode != modeActions {
		t.Fatalf("mode = %v, want modeActions", got.mode)
	}

	// Wheel down and Down arrow move cursor forward.
	w1, _ := got.handleMouse(tea.MouseMsg{Button: tea.MouseButtonWheelDown})
	if w1.(model).actionsMenu.cursor != 1 {
		t.Fatalf("wheel down cursor = %d, want 1", w1.(model).actionsMenu.cursor)
	}
	k1, _ := w1.(model).handleKey(tea.KeyMsg{Type: tea.KeyDown})
	if k1.(model).actionsMenu.cursor != 2 {
		t.Fatalf("KeyDown cursor = %d, want 2", k1.(model).actionsMenu.cursor)
	}
	// Wheel up and Up arrow move cursor back.
	w2, _ := k1.(model).handleMouse(tea.MouseMsg{Button: tea.MouseButtonWheelUp})
	if w2.(model).actionsMenu.cursor != 1 {
		t.Fatalf("wheel up cursor = %d, want 1", w2.(model).actionsMenu.cursor)
	}
	k2, _ := w2.(model).handleKey(tea.KeyMsg{Type: tea.KeyUp})
	if k2.(model).actionsMenu.cursor != 0 {
		t.Fatalf("KeyUp cursor = %d, want 0", k2.(model).actionsMenu.cursor)
	}

	// Clicking destructive section header is a no-op.
	m2 := k2.(model)
	m2.height = 24
	m2.actionsMenu.offset = 0
	headerRow := -1
	for r, vr := range m2.actionsVisualRows() {
		if vr.isHeader {
			headerRow = 2 + r
			break
		}
	}
	if headerRow < 0 {
		t.Fatal("destructive section header not found")
	}
	afterHdr, cmd := m2.handleMouse(tea.MouseMsg{X: 4, Y: headerRow, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if cmd != nil || afterHdr.(model).mode != modeActions || afterHdr.(model).actionsMenu.confirmKill {
		t.Fatal("clicking destructive section header should be a no-op")
	}

	// Esc (gamepad B) restores modeList with search, selection, and preview.
	back, _ := afterHdr.(model).handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	bm := back.(model)
	if bm.mode != modeList || bm.input.Value() != "be" || bm.previewEntry != "beta" || bm.previewContent != m.previewContent || bm.previewOffset != 2 {
		t.Fatalf("Esc did not restore list state: mode=%v input=%q preview=(%q,%d)", bm.mode, bm.input.Value(), bm.previewEntry, bm.previewOffset)
	}
}

func TestActionsMenuKillConfirmationAndUndoOnTestServer(t *testing.T) {
	withTestTmuxServer(t)
	resetConfigCache()
	mockAgents(t, true)

	if err := tmuxRun("new-session", "-d", "-s", "qs-kill-target"); err != nil {
		t.Fatal(err)
	}
	m := newModel()
	m.width, m.height = 100, 24
	m.items = []string{"qs-kill-target"}
	m.sessionPaths = map[string]string{"qs-kill-target": t.TempDir()}
	m.refilter()

	opened, _ := m.openActionsMenu()
	menu := opened.(model)
	killIdx, killItem, ok := findActionItem(menu, actionItemKill)
	if !ok || !killItem.destructive || killItem.disabled {
		t.Fatalf("kill item = (%+v, ok=%v), want enabled destructive", killItem, ok)
	}

	// Enter confirmation via Enter key.
	menu.actionsMenu.cursor = killIdx
	conf, cmd := menu.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	cm := conf.(model)
	if cmd != nil || cm.mode != modeActions || !cm.actionsMenu.confirmKill {
		t.Fatalf("Kill should enter confirmation: mode=%v confirm=%v cmd=%v", cm.mode, cm.actionsMenu.confirmKill, cmd != nil)
	}

	// The confirmation opens on [Cancel]: a second Enter keeps the session.
	if cm.actionsMenu.confirmArmed {
		t.Fatal("confirmation should open with [Cancel] focused")
	}
	kept, keptCmd := cm.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if keptCmd != nil || kept.(model).actionsMenu.confirmKill || kept.(model).mode != modeActions {
		t.Fatal("Enter on the default [Cancel] should return to the Actions menu")
	}
	if err := tmuxRun("has-session", "-t", "=qs-kill-target"); err != nil {
		t.Fatalf("session was killed by a repeated Enter: %v", err)
	}
	// Down moves the focus to [Confirm]; Up moves it back.
	armed, _ := cm.handleKey(tea.KeyMsg{Type: tea.KeyDown})
	if !armed.(model).actionsMenu.confirmArmed {
		t.Fatal("Down should focus [Confirm]")
	}
	if back, _ := armed.(model).handleKey(tea.KeyMsg{Type: tea.KeyUp}); back.(model).actionsMenu.confirmArmed {
		t.Fatal("Up should focus [Cancel] again")
	}

	// Esc cancels confirmation without killing.
	cancelled, _ := armed.(model).handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	if cancelled.(model).actionsMenu.confirmKill || cancelled.(model).mode != modeActions {
		t.Fatal("Esc in confirmation should return to Actions menu")
	}
	if err := tmuxRun("has-session", "-t", "=qs-kill-target"); err != nil {
		t.Fatalf("session was killed on Esc cancel: %v", err)
	}

	// Re-enter confirmation via click, then cancel via [Cancel] button click.
	killRow := actionsItemRow(cancelled.(model), killIdx)
	conf2, _ := cancelled.(model).handleMouse(tea.MouseMsg{X: 4, Y: killRow, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if conf2.(model).actionsMenu.confirmArmed {
		t.Fatal("a reopened confirmation should start on [Cancel] again")
	}
	canc2, _ := conf2.(model).handleMouse(tea.MouseMsg{X: 3, Y: 5, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if canc2.(model).actionsMenu.confirmKill {
		t.Fatal("clicking [Cancel] should exit confirmation")
	}

	// Re-enter confirmation, then confirm via [Confirm] button click.
	conf3, _ := canc2.(model).handleMouse(tea.MouseMsg{X: 4, Y: killRow, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	killed, reloadCmd := conf3.(model).handleMouse(tea.MouseMsg{X: 3, Y: 6, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	km := killed.(model)
	if reloadCmd == nil || km.mode != modeList || len(km.killedUndo) != 1 {
		t.Fatalf("confirmed kill: reloadCmd=%v mode=%v killedUndo=%d err=%q", reloadCmd != nil, km.mode, len(km.killedUndo), km.errText)
	}
	if err := tmuxRun("has-session", "-t", "=qs-kill-target"); err == nil {
		t.Fatal("qs-kill-target still exists after confirmed kill")
	}
}

func TestActionsMenuMarkedBatchKillLabel(t *testing.T) {
	withCleanCacheEnv(t)
	resetConfigCache()

	m := newModel()
	m.width, m.height = 100, 24
	m.items = []string{"s1", "s2"}
	m.sessionPaths = map[string]string{"s1": t.TempDir(), "s2": t.TempDir()}
	m.refilter()
	m.marked = map[int]bool{0: true, 1: true}

	opened, _ := m.openActionsMenu()
	menu := opened.(model)
	killIdx, killItem, ok := findActionItem(menu, actionItemKill)
	if !ok || killItem.label != "Kill 2 marked session(s)" || killItem.disabled {
		t.Fatalf("batch kill item = (%+v, ok=%v), want Kill 2 marked session(s)", killItem, ok)
	}
	menu.actionsMenu.cursor = killIdx
	conf, _ := menu.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if !conf.(model).actionsMenu.confirmKill || conf.(model).actionsMenu.confirmLabel != "Kill 2 marked session(s)?" {
		t.Fatalf("batch confirm = %+v", conf.(model).actionsMenu)
	}
}

func TestActionsMenuSharedKeyboardShortcutsRegression(t *testing.T) {
	withCleanCacheEnv(t)
	resetConfigCache()
	mockAgents(t, true)

	gitDir := makeFakeGitDir(t)
	m := newModel()
	m.width, m.height = 100, 24
	m.items = []string{"work"}
	m.sessionPaths = map[string]string{"work": gitDir}
	m.refilter()

	// Alt-l read-only
	ro, cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}, Alt: true})
	if cmd == nil || !ro.(model).resultReadOnly || ro.(model).result != "work" {
		t.Fatalf("Alt-l regression: quit=%v ro=%v result=%q", cmd != nil, ro.(model).resultReadOnly, ro.(model).result)
	}
	// Alt-e e-ink toggle
	ek, cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}, Alt: true})
	if cmd == nil || ek.(model).resultEinkTarget != "work" {
		t.Fatalf("Alt-e regression: quit=%v eink=%q", cmd != nil, ek.(model).resultEinkTarget)
	}
	// Alt-i pin toggle
	_, cmd = m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}, Alt: true})
	if cmd == nil {
		t.Fatal("Alt-i regression: expected togglePinCmd")
	}
	// Ctrl-l session note
	nt, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlL})
	if nt.(model).mode != modeSessionNote {
		t.Fatalf("Ctrl-l regression: mode=%v, want modeSessionNote", nt.(model).mode)
	}
	// Alt-v agent select
	ag, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}, Alt: true})
	if ag.(model).mode != modeAgentSelect {
		t.Fatalf("Alt-v regression: mode=%v, want modeAgentSelect", ag.(model).mode)
	}
	// Ctrl-b git branches
	br, cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlB})
	if cmd == nil || !br.(model).loading {
		t.Fatalf("Ctrl-b regression: cmd=%v loading=%v", cmd != nil, br.(model).loading)
	}
	// Ctrl-d first press arms confirmation
	kd, cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlD})
	if cmd != nil || kd.(model).pendingKill != "work" {
		t.Fatalf("Ctrl-d regression: cmd=%v pendingKill=%q", cmd != nil, kd.(model).pendingKill)
	}
}

func TestActionsMenuKillTargetsKeepWindowsServer(t *testing.T) {
	m := model{src: srcWindows, windowsServerLabel: "other", items: []string{
		"0: a\twork\t%1", "1: b\twork\t%2",
	}}
	m.actionsMenu.targetEntry = m.items[0]
	want := []string{"[other] work"}
	if got := m.actionsKillTargets(); !slices.Equal(got, want) {
		t.Fatalf("single target = %q, want %q", got, want)
	}
	m.marked = map[int]bool{0: true, 1: true}
	if got := m.actionsKillTargets(); !slices.Equal(got, want) {
		t.Fatalf("marked targets = %q, want %q", got, want)
	}
}

func TestActionsMenuConfirmButtonsHitByColumn(t *testing.T) {
	for _, label := range actionsConfirmButtons {
		line := "  " + label
		if !actionsButtonHit(line, label, 2) || actionsButtonHit(line, label, 1) || actionsButtonHit(line, label, 2+len(label)) {
			t.Errorf("%s hit zone is not columns 2..%d", label, 1+len(label))
		}
	}
}

func TestKillServerCommandNeedsConfirmation(t *testing.T) {
	withCleanCacheEnv(t)
	resetConfigCache()

	m := newModel()
	m.width, m.height = 100, 24
	m.src = srcCommands
	m.items = []string{"Tmux: Detach Client", killServerCommand}
	m.refilter()
	m.cursor = 1

	conf, cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	cm := conf.(model)
	if cmd != nil || cm.resultCommand != "" || cm.mode != modeActions || !cm.actionsMenu.confirmKill || cm.actionsMenu.confirmArmed {
		t.Fatalf("Enter on Kill Server should ask first: mode=%v result=%q cmd=%v", cm.mode, cm.resultCommand, cmd != nil)
	}
	if view := cm.View(); !strings.Contains(view, "Kill the tmux server?") || strings.Contains(view, killUndoNote) {
		t.Fatalf("confirmation view = %q", view)
	}

	// A second Enter lands on [Cancel] and returns to the Commands list.
	kept, _ := cm.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	km := kept.(model)
	if km.resultCommand != "" || km.mode != modeList || km.src != srcCommands {
		t.Fatalf("default Enter should cancel: mode=%v src=%v result=%q", km.mode, km.src, km.resultCommand)
	}
	if esc, _ := cm.handleKey(tea.KeyMsg{Type: tea.KeyEsc}); esc.(model).mode != modeList || esc.(model).resultCommand != "" {
		t.Fatal("Esc should cancel back to the Commands list")
	}

	// Without the note line the buttons sit one row higher: [Cancel] 4, [Confirm] 5.
	if clicked, _ := cm.handleMouse(tea.MouseMsg{X: 3, Y: 4, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}); clicked.(model).mode != modeList || clicked.(model).resultCommand != "" {
		t.Fatal("clicking [Cancel] should return to the Commands list")
	}
	armed, _ := cm.handleKey(tea.KeyMsg{Type: tea.KeyDown})
	done, cmd := armed.(model).handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || done.(model).resultCommand != killServerCommand {
		t.Fatalf("confirmed Kill Server: result=%q cmd=%v", done.(model).resultCommand, cmd != nil)
	}
	done, cmd = cm.handleMouse(tea.MouseMsg{X: 3, Y: 5, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if cmd == nil || done.(model).resultCommand != killServerCommand {
		t.Fatal("clicking [Confirm] should run Kill Server")
	}

	// Other commands still run on a single Enter.
	m.cursor = 0
	ran, cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || ran.(model).resultCommand != "Tmux: Detach Client" {
		t.Fatalf("plain command: result=%q", ran.(model).resultCommand)
	}
}

func TestActionsMenuCursorSkipsDisabledItems(t *testing.T) {
	m := newModel()
	m.width, m.height = 100, 24
	m.mode = modeActions
	m.actionsMenu.items = []actionMenuItem{
		{id: actionItemSnippets, label: "off", disabled: true, reason: "needs tmux"},
		{id: actionItemConnect, label: "a"},
		{id: actionItemBranch, label: "off", disabled: true, reason: "needs git"},
		{id: actionItemRename, label: "off", disabled: true},
		{id: actionItemPin, label: "b"},
		{id: actionItemKill, label: "off", disabled: true},
	}
	m.actionsMenu.cursor = 1
	press := func(m model, key tea.KeyType) model {
		next, _ := m.handleKey(tea.KeyMsg{Type: key})
		return next.(model)
	}
	down := press(m, tea.KeyDown)
	if down.actionsMenu.cursor != 4 {
		t.Fatalf("Down from 1 = %d, want 4 (two disabled items skipped)", down.actionsMenu.cursor)
	}
	if end := press(down, tea.KeyDown); end.actionsMenu.cursor != 4 {
		t.Fatalf("Down past the last enabled item moved to %d", end.actionsMenu.cursor)
	}
	up := press(down, tea.KeyUp)
	if up.actionsMenu.cursor != 1 {
		t.Fatalf("Up from 4 = %d, want 1", up.actionsMenu.cursor)
	}
	if top := press(up, tea.KeyUp); top.actionsMenu.cursor != 1 {
		t.Fatalf("Up past the first enabled item moved to %d", top.actionsMenu.cursor)
	}
	wheel, _ := m.handleMouse(tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	if wheel.(model).actionsMenu.cursor != 4 {
		t.Fatalf("wheel down = %d, want 4", wheel.(model).actionsMenu.cursor)
	}

	// A click on a disabled item explains it and leaves the cursor alone.
	clicked, cmd := m.handleMouse(tea.MouseMsg{X: 4, Y: actionsItemRow(m, 2), Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if cm := clicked.(model); cmd != nil || cm.actionsMenu.cursor != 1 || cm.errText != "needs git" {
		t.Fatalf("click on disabled: cursor=%d err=%q", cm.actionsMenu.cursor, cm.errText)
	}
}

func TestActionsMenuOpensOnFirstEnabledItem(t *testing.T) {
	withCleanCacheEnv(t)
	resetConfigCache()
	m := newModel()
	m.width, m.height = 100, 40
	m.items = []string{"work"}
	m.sessionPaths = map[string]string{"work": t.TempDir()}
	m.refilter()
	opened, _ := m.openActionsMenu()
	menu := opened.(model)
	if item := menu.actionsMenu.items[menu.actionsMenu.cursor]; item.disabled || item.id != actionItemConnect {
		t.Fatalf("menu opens on %+v, want Connect", item)
	}
	// Walking the whole menu never rests on a disabled item.
	for range menu.actionsMenu.items {
		next, _ := menu.handleKey(tea.KeyMsg{Type: tea.KeyDown})
		menu = next.(model)
		if item := menu.actionsMenu.items[menu.actionsMenu.cursor]; item.disabled {
			t.Fatalf("cursor rests on disabled %q", item.label)
		}
	}
	if last := menu.actionsMenu.items[menu.actionsMenu.cursor]; last.id != actionItemKill {
		t.Fatalf("walk ended on %q, want Kill", last.label)
	}
}
