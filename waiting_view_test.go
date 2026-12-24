package main

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func newWaitingTestModel(t *testing.T, width, height int, info waitingInfo) model {
	t.Helper()
	withIsolatedEnv(t)
	resetConfigCache()
	t.Cleanup(resetConfigCache)
	m := newModel()
	m.width, m.height, m.loading = width, height, false
	m.waiting = info
	next, _ := m.showWaiting()
	return next.(model)
}

func requireViewFits(t *testing.T, m model) string {
	t.Helper()
	view := m.View()
	lines := strings.Split(view, "\n")
	if len(lines) > m.height {
		t.Fatalf("view has %d lines, height %d:\n%s", len(lines), m.height, view)
	}
	for _, line := range lines[1:] {
		if lipgloss.Width(line) > m.width {
			t.Fatalf("line wider than %d: %q", m.width, line)
		}
	}
	return stripANSIForPTY(view)
}

func TestWaitingEmptyListExplainsReasonAt48x12(t *testing.T) {
	pinned := func(monitored, total, agents int) watchScope {
		return watchScope{known: true, pinnedOnly: true, monitored: monitored, total: total, agents: agents}
	}
	for _, tc := range []struct {
		name  string
		scope watchScope
		setup func(*model)
		want  []string
	}{
		{"disabled", pinned(1, 3, 0), func(m *model) { m.watchOpt.Commands = []string{""} }, []string{"Detection off", "Agent detection is not enabled"}},
		{"loading", watchScope{}, nil, []string{"Scanning…", "Scanning workspaces for agents…"}},
		{"no pins", pinned(0, 3, 0), nil, []string{"Pinned 0/3 workspaces", "No pinned workspaces to monitor", "(Alt-i)", "pinned_only = false"}},
		{"pins not running", pinned(0, 3, 0), func(m *model) { m.pinned = map[string]bool{"gone": true} }, []string{"Pinned 0/3 workspaces", "No running workspace is pinned"}},
		{"none waiting", pinned(2, 3, 4), func(m *model) { m.pinned = map[string]bool{"a": true, "b": true} }, []string{"Pinned 2/3 workspaces", "No agents waiting", "4 agent(s) in 2 monitored", "1 unpinned workspace(s)"}},
		{"all sessions", watchScope{known: true, monitored: 3, total: 3}, nil, []string{"All 3/3 workspaces", "No agents waiting"}},
		{"one server failed", watchScope{known: true, monitored: 3, total: 3, failedServers: 1}, nil, []string{"No agents waiting", "1 server(s) could not be read"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newWaitingTestModel(t, 48, 12, waitingInfo{scope: tc.scope})
			if tc.setup != nil {
				tc.setup(&m)
			}
			view := requireViewFits(t, m)
			for _, want := range tc.want {
				if !strings.Contains(view, want) {
					t.Fatalf("missing %q:\n%s", want, view)
				}
			}
		})
	}
}

func TestWaitingReadFailureIsNotReportedAsEmpty(t *testing.T) {
	m := newWaitingTestModel(t, 48, 12, waitingInfo{scope: watchScope{known: true, pinnedOnly: true, monitored: 1, total: 2}})
	next, _ := m.Update(watchMsg{err: errors.New("no server running"), consecutiveErrs: 1})
	m = next.(model)
	view := requireViewFits(t, m)
	if !strings.Contains(view, "Read failed") || !strings.Contains(view, "no server running") || strings.Contains(view, "No agents waiting") {
		t.Fatalf("read failure view:\n%s", view)
	}
	next, _ = m.Update(watchMsg{info: waitingInfo{scope: watchScope{known: true, monitored: 2, total: 2}}})
	if view = requireViewFits(t, next.(model)); strings.Contains(view, "Read failed") || !strings.Contains(view, "No agents waiting") {
		t.Fatalf("recovered view:\n%s", view)
	}
}

func TestWatchScopeCountsPinnedSessions(t *testing.T) {
	states := map[paneKey]paneState{
		{session: "a", window: "@1"}:               {cmd: "claude"},
		{session: "a", window: "@1", paneIndex: 1}: {cmd: "bash"},
		{session: "b", window: "@2"}:               {cmd: "codex"},
		{session: "b-eink", window: "@2"}:          {cmd: "codex"},
		{session: "self", window: "@3"}:            {cmd: "tmux-qs"},
	}
	opts := defaultConfig.toWatchingConfig()
	self := paneKey{session: "self", window: "@3"}
	got := collectWatchScope(states, self, opts, map[string]bool{"a": true, "gone": true})
	if want := (watchScope{known: true, pinnedOnly: true, monitored: 1, total: 3, agents: 1}); got != want {
		t.Fatalf("pinned scope = %+v, want %+v", got, want)
	}
	opts.PinnedOnly = false
	got = collectWatchScope(states, self, opts, nil)
	if want := (watchScope{known: true, monitored: 3, total: 3, agents: 2}); got != want {
		t.Fatalf("all scope = %+v, want %+v", got, want)
	}
}

const claudeApprovalScreen = `╭──────────────────────────────╮
│ Bash command                 │
│   rm -rf build               │
│   Remove build output        │
│ Do you want to proceed?      │
│ ❯ 1. Yes                     │
│   2. No, tell Claude more    │
╰──────────────────────────────╯
  ? for shortcuts`

func TestPendingQuestion(t *testing.T) {
	for _, tc := range []struct{ name, state, buf, want string }{
		{"approval menu", "approval needed", claudeApprovalScreen, "Do you want to proceed? — rm -rf build · Remove build output"},
		{"yes no", "approval needed", "building\nOverwrite file? [y/N]", "Overwrite file? [y/N]"},
		{"plain question", "answer needed", "Which port\tshould I use?\n> ", "Which port should I use?"},
		{"footer only", "answer needed", "done\n? for shortcuts", ""},
		{"not asking", "quiet", "Really?", ""},
	} {
		if got := pendingQuestion(tc.state, tc.buf); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestAgentStateSeparatesApprovalFromQuiet(t *testing.T) {
	for _, tc := range []struct{ signal, buf, want string }{
		{"idle", claudeApprovalScreen, "approval needed"},
		{"stuck", claudeApprovalScreen, "approval needed"},
		{"idle", "done", "quiet"},
		{"stuck", "thinking", "possibly stalled"},
		{"prompt", "continue?\nbypass permissions on", "answer needed"},
		{"prompt", "Continue? [Y/n]", "approval needed"},
		{"error", "", "error"},
		{"dead", "", "exited"},
	} {
		if got := agentState(tc.signal, tc.buf); got != tc.want {
			t.Errorf("agentState(%q, %q) = %q, want %q", tc.signal, tc.buf, got, tc.want)
		}
	}
}

func waitingOverviewInfo() waitingInfo {
	return waitingInfo{
		scope: watchScope{known: true, pinnedOnly: true, monitored: 2, total: 3, agents: 2},
		panes: []waitingPane{
			{session: "beta", window: "@2", index: 0, paneID: "%2", cmd: "codex", state: "quiet", ttyIdle: time.Hour},
			{session: "alpha", window: "@1", index: 1, paneID: "%1", cmd: "claude", state: "approval needed", ttyIdle: 3 * time.Minute, question: "Do you want to proceed? — rm -rf build"},
		},
	}
}

func TestWaitingOverviewShowsStateAgeTargetAndQuestion(t *testing.T) {
	m := newWaitingTestModel(t, 48, 12, waitingOverviewInfo())
	view := requireViewFits(t, m)
	for _, want := range []string{"approval needed 3m · alpha", "└ @1.1 · Do you want to proceed?", "quiet 1h · beta", "Pinned 2/3 workspaces"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q:\n%s", want, view)
		}
	}
	// The detail row belongs to the row above it; the next line is the next pane.
	next, _ := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 4, Y: m.listStartRow() + 2})
	if got, _ := next.(model).selected(); paneLookupTarget(got) != "%2" {
		t.Fatalf("click below detail selected %q", got)
	}
}

func TestWaitingBackgroundUpdateKeepsSelectedPane(t *testing.T) {
	m := newWaitingTestModel(t, 48, 12, waitingOverviewInfo())
	m.move(1)
	info := waitingOverviewInfo()
	info.panes = append(info.panes, waitingPane{session: "new", window: "@9", paneID: "%9", cmd: "claude", state: "approval needed", ttyIdle: time.Hour, question: "Deploy?"})
	next, _ := m.Update(watchMsg{info: info})
	m = next.(model)
	if got, _ := m.selected(); paneLookupTarget(got) != "%2" || m.mode != modeList {
		t.Fatalf("background update moved selection to %q", got)
	}
}

func TestWaitingQuestionIsNotWrittenToCache(t *testing.T) {
	withCleanCacheEnv(t)
	info := waitingOverviewInfo()
	info.lastUpdated = time.Now()
	if err := writeWaitingCache(info); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(cachePath())
	if err != nil || strings.Contains(string(data), "rm -rf") {
		t.Fatalf("cache = %s, %v", data, err)
	}
	if got, ok := loadWaitingCache(); !ok || got.scope.known {
		t.Fatalf("cached snapshot claims a scan scope: %+v, %v", got.scope, ok)
	}
}

func TestWaitingActionsReviewAndSnoozeExactPane(t *testing.T) {
	for _, tc := range []struct {
		id      actionMenuItemID
		confirm string
	}{{actionItemReviewed, "reviewed"}, {actionItemSnooze, "snoozed"}} {
		t.Run(tc.confirm, func(t *testing.T) {
			withTestTmuxServer(t)
			resetConfigCache()
			t.Cleanup(resetConfigCache)
			mockAgents(t, true)
			first, err := resolvePaneTarget("qs-test-root")
			if err != nil {
				t.Fatal(err)
			}
			second, err := tmuxRunOut("split-window", "-d", "-P", "-F", "#{pane_id}", "-t", first.paneID)
			if err != nil {
				t.Fatal(err)
			}
			second = strings.TrimSpace(second)
			for _, pane := range []string{first.paneID, second} {
				if err := writePaneAgentEvent(getTmuxServer(), pane, agentEvent{Agent: "claude", State: "answer needed", At: time.Now()}); err != nil {
					t.Fatal(err)
				}
			}
			m := newModel()
			m.width, m.height, m.loading = 48, 12, false
			m.waiting = waitingInfo{panes: []waitingPane{
				{session: "qs-test-root", window: "@0", paneID: first.paneID, cmd: "claude", state: "answer needed", ttyIdle: time.Hour},
				{session: "qs-test-root", window: "@0", index: 1, paneID: second, cmd: "claude", state: "answer needed"},
			}}
			shown, _ := m.showWaiting()
			m = shown.(model)
			m.move(1)
			opened, _ := m.openActionsMenu()
			m = opened.(model)
			idx, _, ok := findActionItem(m, tc.id)
			if !ok {
				t.Fatal("Waiting Actions menu lacks the item")
			}
			click := tea.MouseMsg{X: 4, Y: actionsItemRow(m, idx), Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}
			// The first click selects the item, the second runs it.
			next, cmd := m.handleActionsMouse(click)
			if cmd != nil || next.(model).actionsMenu.cursor != idx {
				t.Fatal("first click should only select the item")
			}
			next, cmd = next.(model).handleActionsMouse(click)
			if cmd == nil {
				t.Fatal("click did not start the action")
			}
			next, _ = next.(model).Update(cmd())
			m = next.(model)
			if m.mode != modeList || m.src != srcWaiting || m.errText != "" || !strings.Contains(m.sendConfirm, tc.confirm) {
				t.Fatalf("mode=%v src=%v err=%q confirm=%q", m.mode, m.src, m.errText, m.sendConfirm)
			}
			event := readPaneAgentEvent(getTmuxServer(), second)
			if handled := event.State == "reviewed" || event.SnoozeUntil.After(time.Now()); !handled {
				t.Fatalf("selected pane event = %+v", event)
			}
			if other := readPaneAgentEvent(getTmuxServer(), first.paneID); other.State != "answer needed" || !other.SnoozeUntil.IsZero() {
				t.Fatalf("other pane changed: %+v", other)
			}
		})
	}
}

func TestReviewActionsOnlyInWaiting(t *testing.T) {
	withCleanCacheEnv(t)
	resetConfigCache()
	mockAgents(t, true)
	m := newModel()
	m.width, m.height, m.loading = 100, 24, false
	m.items = []string{"work"}
	m.refilter()
	next, _ := m.openActionsMenu()
	if _, _, ok := findActionItem(next.(model), actionItemReviewed); ok {
		t.Fatal("session row offers a pane review action")
	}
}

// Server resolution reads the "[server] " prefix from the start of the row, so
// an all-servers Waiting row must keep it ahead of the state.
func TestWaitingRowKeepsServerPrefixFirst(t *testing.T) {
	rows := waitingPaneRows(waitingInfo{panes: []waitingPane{{
		session: "[work] api", paneID: "%3", cmd: "claude", state: "approval needed",
	}}})
	if len(rows) != 1 {
		t.Fatalf("rows = %q", rows)
	}
	if _, label, _ := tmuxTargetContext(rows[0], ""); label != "work" {
		t.Errorf("server label = %q, want work (row %q)", label, rows[0])
	}
	if got := sessionKeyForItem(rows[0]); got != "[work] api" {
		t.Errorf("session key = %q", got)
	}
	if strings.Count(rows[0], "[work]") != 2 {
		t.Errorf("row should show the server once before the envelope: %q", rows[0])
	}
}
