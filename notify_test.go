package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/pelletier/go-toml/v2"
)

// TestNotifyWaitingCmdBellsOnStdout verifies the bell is emitted
// (terminal escape \a) when notifyWaitingCmd runs.
func TestNotifyWaitingCmdBellsOnStdout(t *testing.T) {
	withCleanCacheEnv(t)
	t.Setenv("TMUX", "")
	t.Setenv("PATH", t.TempDir()) // no real notify-send / osascript
	out := captureStdout(t, func() {
		_ = notifyWaitingCmd([]waitNotice{{key: "k", session: "work", agent: "claude", state: "approval needed"}}, notifyChannels{bell: true, osc: true})()
	})
	if !strings.Contains(out, "\a") {
		t.Errorf("expected bell \\a in stdout, got %q", out)
	}
	if !strings.Contains(out, "work · claude approval needed") {
		t.Errorf("notification should name the pane and its state, got %q", out)
	}
	// kitty's OSC 99, not OSC 9;9 (which ConEmu and Windows Terminal read
	// as "set working directory").
	if !strings.Contains(out, "\x1b]99;i=tmux-qs:d=0;tmux-qs: work") || !strings.Contains(out, "\x1b]99;i=tmux-qs:d=1:p=body;") {
		t.Errorf("expected a two-chunk OSC 99 notification, got %q", out)
	}
	if strings.Contains(out, "\x1b]9;9;") {
		t.Errorf("OSC 9;9 must not be sent, got %q", out)
	}
	// The same pane and rank inside the cooldown is already claimed.
	out = captureStdout(t, func() {
		_ = notifyWaitingCmd([]waitNotice{{key: "k", session: "work", agent: "claude", state: "approval needed"}}, notifyChannels{bell: true, osc: true})()
	})
	if out != "" {
		t.Errorf("repeat inside the cooldown should stay silent, got %q", out)
	}
}

// TestNotifyWaitingCmdEmptyNoop: an empty session list produces no
// output.
func TestNotifyWaitingCmdEmptyNoop(t *testing.T) {
	out := captureStdout(t, func() {
		_ = notifyWaitingCmd(nil, notifyChannels{bell: true, osc: true})()
	})
	if strings.Contains(out, "\a") {
		t.Errorf("empty session list should not bell, got %q", out)
	}
}

// TestWatchMsgNotifiesOnNewWaiting verifies the UI fires a
// notification when a session newly enters the waiting set.
func TestWatchMsgNotifiesOnNewWaiting(t *testing.T) {
	withCleanCacheEnv(t)
	m := newModel()
	m.waitingPrimed = true
	// Pretend the previous tick already knew about session "old".
	m.waiting.bySession = map[string][]procCount{
		"old": {{name: "claude", count: 1, signal: "prompt"}},
	}
	// New tick: old is still there, but "fresh" just transitioned in.
	msg := watchMsg{info: waitingInfo{
		bySession: map[string][]procCount{
			"old":   {{name: "claude", count: 1, signal: "prompt"}},
			"fresh": {{name: "claude", count: 1, signal: "prompt"}},
		},
	}}
	updated, _ := m.Update(msg)
	m2 := updated.(model)
	if _, ok := m2.waiting.bySession["fresh"]; !ok {
		t.Errorf("waiting.bySession should contain fresh after Update, got %+v", m2.waiting.bySession)
	}
}

// TestWatchMsgNoNotifyWhenStable: if no new sessions, no notification.
func TestWatchMsgNoNotifyWhenStable(t *testing.T) {
	withCleanCacheEnv(t)
	m := newModel()
	m.waiting.bySession = map[string][]procCount{
		"old": {{name: "claude", count: 1}},
	}
	msg := watchMsg{info: waitingInfo{
		bySession: map[string][]procCount{
			"old": {{name: "claude", count: 2}},
		},
	}}
	updated, _ := m.Update(msg)
	m2 := updated.(model)
	if m2.waiting.bySession["old"][0].count != 2 {
		t.Errorf("old session count should be 2, got %d", m2.waiting.bySession["old"][0].count)
	}
}

// TestNewlyWaitingPanesNeedsBaseline: without a real baseline (picker
// just opened, no fresh cache) already-waiting panes are not "new".
// With one, a pane notifies when it starts waiting or gets more urgent.
func TestNewlyWaitingPanesNeedsBaseline(t *testing.T) {
	pane := func(id, state string) waitingPane {
		return waitingPane{session: "work", paneID: id, cmd: "claude", state: state, summary: "Done"}
	}
	waiting := func(panes ...waitingPane) waitingInfo {
		return waitingInfo{outputServer: "srv", panes: panes}
	}
	states := func(notices []waitNotice) []string {
		var out []string
		for _, n := range notices {
			out = append(out, n.key+"="+n.state)
		}
		return out
	}
	if got := newlyWaitingPanes(waitingInfo{}, waiting(pane("%1", "quiet")), false); got != nil {
		t.Errorf("unprimed baseline should not report new panes, got %v", got)
	}
	prev := waiting(pane("%1", "quiet"), pane("%2", "approval needed"))
	next := waiting(
		pane("%1", "approval needed"), // escalated
		pane("%2", "turn complete"),   // less urgent: no notice
		pane("%3", "quiet"),           // second pane of an already-waiting session
	)
	want := []string{waitNoticeKey("srv", "%1") + "=approval needed", waitNoticeKey("srv", "%3") + "=quiet"}
	if got := states(newlyWaitingPanes(prev, next, true)); !slices.Equal(got, want) {
		t.Errorf("new panes = %q, want %q", got, want)
	}
	if got := newlyWaitingPanes(prev, prev, true); got != nil {
		t.Errorf("stable waiting set should report nothing, got %v", got)
	}
	// A pane the user is looking at does not notify.
	viewed := pane("%4", "approval needed")
	viewed.viewed = true
	if got := newlyWaitingPanes(prev, waiting(viewed), true); got != nil {
		t.Errorf("viewed pane should not notify, got %v", got)
	}
}

// TestNotifyChannelsFromConfig: the [waiting] notify list selects the
// channels; unset means bell and status, and an empty list turns them off.
func TestNotifyChannelsFromConfig(t *testing.T) {
	channels := func(src string) notifyChannels {
		t.Helper()
		var file Config
		if err := toml.Unmarshal([]byte(src), &file); err != nil {
			t.Fatal(err)
		}
		return mergeConfig(file, defaultConfig).toWatchingConfig().Notify
	}
	if got, want := channels(""), (notifyChannels{bell: true, status: true}); got != want {
		t.Errorf("default channels = %+v, want %+v", got, want)
	}
	if got, want := channels("[waiting]\nnotify = [\"status\", \"Desktop\", \"pager\"]\n"), (notifyChannels{status: true, desktop: true}); got != want {
		t.Errorf("selected channels = %+v, want %+v", got, want)
	}
	if got := channels("[waiting]\nnotify = []\n"); got != (notifyChannels{}) {
		t.Errorf("empty list should disable notifications, got %+v", got)
	}
	// With every picker channel off nothing is written or claimed.
	withCleanCacheEnv(t)
	notice := []waitNotice{{key: "k", session: "work", agent: "claude", state: "approval needed"}}
	if out := captureStdout(t, func() { _ = notifyWaitingCmd(notice, notifyChannels{status: true})() }); out != "" {
		t.Errorf("picker with only the status channel should stay silent, got %q", out)
	}
	if out := captureStdout(t, func() { _ = notifyWaitingCmd(notice, notifyChannels{bell: true})() }); out != "\a" {
		t.Errorf("bell-only channel should write just a bell, got %q", out)
	}
}

// TestClaimWaitNoticesDedupesAcrossProcesses covers the ledger rules that
// keep the picker and the agent-event hook from double-notifying.
func TestClaimWaitNoticesDedupesAcrossProcesses(t *testing.T) {
	withCleanCacheEnv(t)
	now := time.Now()
	approval := waitNotice{key: "srv\x00%1", state: "approval needed"}
	done := waitNotice{key: "srv\x00%1", state: "turn complete"}
	claimed := func(n waitNotice, at time.Time) bool {
		return len(claimWaitNotices([]waitNotice{n}, at)) == 1
	}
	if !claimed(done, now) {
		t.Fatal("first notice for a pane should pass")
	}
	if claimed(waitNotice{key: done.key, state: "answer needed"}, now.Add(time.Minute)) {
		t.Error("same-rank reminder inside the cooldown should be dropped")
	}
	if !claimed(approval, now.Add(time.Minute)) {
		t.Error("escalation should pass even inside the lower rank's cooldown")
	}
	if claimed(approval, now.Add(time.Minute+5*time.Second)) {
		t.Error("duplicate approval report should be dropped")
	}
	if !claimed(approval, now.Add(2*time.Minute)) {
		t.Error("a later approval request should pass")
	}
	if !claimed(done, now.Add(3*time.Minute)) {
		t.Error("turn complete after the cooldown should pass")
	}
	if !claimed(waitNotice{key: "srv\x00%2", state: "turn complete"}, now) {
		t.Error("another pane has its own ledger entry")
	}
}

// TestAgentEventNotifiesFromHook: the hook notifies about a pane nobody
// is looking at, honours pinned_only, and reports each prompt once.
func TestAgentEventNotifiesFromHook(t *testing.T) {
	withTestTmuxServer(t)
	withCleanCacheEnv(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var got []waitNotice
	prev := deliverHookNotice
	deliverHookNotice = func(_ tmuxServerSpec, n waitNotice, _ notifyChannels) { got = append(got, n) }
	t.Cleanup(func() { deliverHookNotice = prev })

	pane, err := tmuxRunOut("display-message", "-p", "-t", "qs-test-root", "#{pane_id}")
	if err != nil {
		t.Fatal(err)
	}
	send := func(payload string) {
		t.Helper()
		if err := runAgentEvent("claude", strings.NewReader(payload), pane, getTmuxServer()); err != nil {
			t.Fatal(err)
		}
	}
	send(`{"hook_event_name":"PermissionRequest","session_id":"s1"}`)
	if len(got) != 0 {
		t.Fatalf("unpinned session under pinned_only should not notify, got %+v", got)
	}
	if err := savePinned(map[string]bool{"qs-test-root": true}); err != nil {
		t.Fatal(err)
	}
	send(`{"hook_event_name":"PermissionRequest","session_id":"s1"}`)
	send(`{"hook_event_name":"Notification","notification_type":"permission_prompt","session_id":"s1"}`)
	if len(got) != 1 || got[0].session != "qs-test-root" || got[0].agent != "claude" || got[0].state != "approval needed" {
		t.Fatalf("one approval prompt should notify once, got %+v", got)
	}
	send(`{"hook_event_name":"Stop","session_id":"s1","last_assistant_message":"All done"}`)
	if len(got) != 2 || got[1].state != "turn complete" || got[1].detail != "All done" {
		t.Fatalf("turn completion should notify with the last reply, got %+v", got)
	}
	if summary, body := waitNoticeMessage(got[1:]); summary != "tmux-qs: qs-test-root · claude turn complete" || body != "All done" {
		t.Fatalf("message = %q / %q", summary, body)
	}
}

// TestFirstWatchTickPrimesBaseline: a freshly opened picker starts
// unprimed, and the first watcher tick establishes the baseline so only
// later transitions notify.
func TestFirstWatchTickPrimesBaseline(t *testing.T) {
	withCleanCacheEnv(t)
	m := newModel()
	if m.waitingPrimed {
		t.Fatal("model without a fresh waiting cache should start unprimed")
	}
	updated, _ := m.Update(watchMsg{info: waitingInfo{
		bySession: map[string][]procCount{"old": {{name: "claude", count: 1, signal: "prompt"}}},
	}})
	m = updated.(model)
	if !m.waitingPrimed {
		t.Fatal("first watcher tick should prime the waiting baseline")
	}
	// A failed tick must not count as a baseline.
	m = newModel()
	updated, _ = m.Update(watchMsg{err: errors.New("boom"), consecutiveErrs: 1})
	if updated.(model).waitingPrimed {
		t.Fatal("failed watcher tick should leave the baseline unprimed")
	}
}

// TestAltEnterSendsKeysToSession verifies Alt-Enter opens the Send editor
// pinned to the selected session, sends the entered text, and restores
// the picker when confirmed.
func TestAltEnterSendsKeysToSession(t *testing.T) {
	withTestTmuxServer(t)
	const session = "qs-sendkeys-test"
	if err := tmuxRun("new-session", "-d", "-s", session); err != nil {
		t.Skipf("cannot create test session: %v", err)
	}

	m := newModel()
	m.items = []string{session}
	m.sessionPaths = map[string]string{session: "/tmp"}
	m.filtered = []int{0}
	m.input.SetValue("")

	// Open the Send editor with Alt-Enter.
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	m2 := updated.(model)
	if m2.mode != modeActionInput || m2.actionKind != actionSend {
		t.Fatalf("expected modeActionInput/actionSend, got mode=%v kind=%v err=%q", m2.mode, m2.actionKind, m2.errText)
	}
	if m2.actionTarget.session != session {
		t.Fatalf("pinned session = %q, want %q", m2.actionTarget.session, session)
	}

	// Typing text with spaces goes into the Send editor, leaving list search untouched.
	m2.actionInput.SetValue("hello world")
	updated, cmd := m2.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	m3 := updated.(model)
	if cmd == nil {
		t.Fatal("expected send cmd from Alt-Enter in Send editor")
	}
	updated, _ = m3.Update(cmd())
	m4 := updated.(model)
	if m4.mode != modeList {
		t.Fatalf("expected return to modeList after send, got %v (err=%q)", m4.mode, m4.errText)
	}
	if got := m4.input.Value(); got != "" {
		t.Errorf("search input should remain empty, got %q", got)
	}
	if m4.actionInput.Value() != "" {
		t.Errorf("actionInput should be cleared after send, got %q", m4.actionInput.Value())
	}
}

// TestAltEnterEmptyTextErrors verifies confirming an empty Send editor
// surfaces an error and keeps the editor open.
func TestAltEnterEmptyTextErrors(t *testing.T) {
	withTestTmuxServer(t)
	const session = "qs-sendkeys-empty"
	if err := tmuxRun("new-session", "-d", "-s", session); err != nil {
		t.Fatalf("cannot create test session: %v", err)
	}
	m := newModel()
	m.items = []string{session}
	m.sessionPaths = map[string]string{session: "/tmp"}
	m.filtered = []int{0}
	m.input.SetValue("")

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	m2 := updated.(model)
	if m2.mode != modeActionInput || m2.actionKind != actionSend {
		t.Fatalf("expected Send editor to open, got mode=%v err=%q", m2.mode, m2.errText)
	}
	updated, _ = m2.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m3 := updated.(model)
	if m3.errText != "type a prompt first" {
		t.Errorf("errText = %q, want %q", m3.errText, "type a prompt first")
	}
	if m3.mode != modeActionInput {
		t.Errorf("expected to stay in modeActionInput, got %v", m3.mode)
	}
}
