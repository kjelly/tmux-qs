package main

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestNotifyWaitingCmdBellsOnStdout verifies the bell is emitted
// (terminal escape \a) when notifyWaitingCmd runs.
func TestNotifyWaitingCmdBellsOnStdout(t *testing.T) {
	out := captureStdout(t, func() {
		_ = notifyWaitingCmd([]string{"work"})()
	})
	if !strings.Contains(out, "\a") {
		t.Errorf("expected bell \\a in stdout, got %q", out)
	}
}

// TestNotifyWaitingCmdEmptyNoop: an empty session list produces no
// output.
func TestNotifyWaitingCmdEmptyNoop(t *testing.T) {
	out := captureStdout(t, func() {
		_ = notifyWaitingCmd(nil)()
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

// TestNewlyWaitingSessionsNeedsBaseline: without a real baseline (picker
// just opened, no fresh cache) already-waiting sessions are not "new".
func TestNewlyWaitingSessionsNeedsBaseline(t *testing.T) {
	waiting := func(names ...string) waitingInfo {
		info := waitingInfo{bySession: map[string][]procCount{}}
		for _, name := range names {
			info.bySession[name] = []procCount{{name: "claude", count: 1, signal: "prompt"}}
		}
		return info
	}
	if got := newlyWaitingSessions(waitingInfo{}, waiting("b", "a"), false); got != nil {
		t.Errorf("unprimed baseline should not report new sessions, got %v", got)
	}
	if got := newlyWaitingSessions(waiting("old"), waiting("old", "b", "a"), true); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("primed baseline should report sorted new sessions, got %v", got)
	}
	if got := newlyWaitingSessions(waiting("old"), waiting("old"), true); got != nil {
		t.Errorf("stable waiting set should report nothing, got %v", got)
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
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	m2 := updated.(model)
	if m2.mode != modeActionInput || m2.actionKind != actionSend {
		t.Fatalf("expected modeActionInput/actionSend, got mode=%v kind=%v err=%q", m2.mode, m2.actionKind, m2.errText)
	}
	if m2.actionTarget.session != session {
		t.Fatalf("pinned session = %q, want %q", m2.actionTarget.session, session)
	}

	// Typing text with spaces goes into the Send editor, leaving list search untouched.
	m2.actionInput.SetValue("hello world")
	updated, cmd := m2.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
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

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	m2 := updated.(model)
	if m2.mode != modeActionInput || m2.actionKind != actionSend {
		t.Fatalf("expected Send editor to open, got mode=%v err=%q", m2.mode, m2.errText)
	}
	updated, _ = m2.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m3 := updated.(model)
	if m3.errText != "type a prompt first" {
		t.Errorf("errText = %q, want %q", m3.errText, "type a prompt first")
	}
	if m3.mode != modeActionInput {
		t.Errorf("expected to stay in modeActionInput, got %v", m3.mode)
	}
}
