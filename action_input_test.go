package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func startExtraTestTmuxServer(t *testing.T, name string) (tmuxServerSpec, string) {
	t.Helper()
	socket := fmt.Sprintf("tmux-qs-%s-%d", name, os.Getpid())
	spec := tmuxServerSpec{flag: "-L", value: socket}
	_ = run("tmux", "-L", socket, "kill-server")
	if err := run("tmux", "-L", socket, "-f", os.DevNull, "new-session", "-d", "-s", "root"); err != nil {
		t.Fatalf("start extra tmux server %s: %v", name, err)
	}
	t.Cleanup(func() {
		_ = run("tmux", "-L", socket, "kill-server")
		for _, dir := range tmuxSocketCandidateDirs() {
			_ = os.Remove(filepath.Join(dir, socket))
		}
	})
	return spec, name
}

func withAllServerEndpoints(t *testing.T, endpoints []tmuxServerEndpoint) {
	t.Helper()
	allServerEndpoints.RLock()
	prev := make([]tmuxServerEndpoint, 0, len(allServerEndpoints.byLabel))
	for label, spec := range allServerEndpoints.byLabel {
		prev = append(prev, tmuxServerEndpoint{label: label, spec: spec})
	}
	allServerEndpoints.RUnlock()
	setAllServerEndpoints(endpoints)
	t.Cleanup(func() {
		setAllServerEndpoints(prev)
	})
}

func typeRunes(t *testing.T, m model, s string) model {
	t.Helper()
	for _, r := range s {
		var msg tea.KeyPressMsg
		if r == ' ' {
			msg = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
		} else {
			msg = tea.KeyPressMsg{Code: r, Text: string(r)}
		}
		next, _ := m.Update(msg)
		m = next.(model)
	}
	return m
}

func capturePaneText(t *testing.T, server tmuxServerSpec, paneID string) string {
	t.Helper()
	out, err := tmuxRunOutOn(server, "capture-pane", "-p", "-t", paneID)
	if err != nil {
		t.Fatalf("capture-pane %s: %v", paneID, err)
	}
	return out
}

func waitForPaneText(t *testing.T, server tmuxServerSpec, paneID, substr string) string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	var out string
	for time.Now().Before(deadline) {
		out = capturePaneText(t, server, paneID)
		if strings.Contains(out, substr) {
			return out
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %q in pane %s; last capture:\n%s", substr, paneID, out)
	return ""
}

func startShellSession(t *testing.T, server tmuxServerSpec, name string) string {
	t.Helper()
	if err := tmuxRunOn(server, "new-session", "-d", "-s", name, "sh", "-c", "stty echo; while IFS= read -r line; do printf 'GOT:%s\\n' \"$line\"; done"); err != nil {
		t.Fatalf("create session %s: %v", name, err)
	}
	paneID, err := tmuxRunOutOn(server, "display-message", "-p", "-t", "="+name+":", "#{pane_id}")
	if err != nil {
		t.Fatalf("get pane id for %s: %v", name, err)
	}
	return strings.TrimSpace(paneID)
}

func TestActionSendZeroMatchCompatibilityPrefillsLastSelected(t *testing.T) {
	withTestTmuxServer(t)
	for _, s := range []string{"alpha", "beta", "gamma"} {
		if err := tmuxRun("new-session", "-d", "-s", s); err != nil {
			t.Fatalf("new-session %s: %v", s, err)
		}
	}

	m := newModel()
	m.items = []string{"alpha", "beta", "gamma"}
	m.sessionPaths = map[string]string{"alpha": "/tmp", "beta": "/tmp", "gamma": "/tmp"}
	m.refilter()
	// Select beta.
	for i, idx := range m.filtered {
		if m.items[idx] == "beta" {
			m.cursor = i
			break
		}
	}
	m.rememberSelection()

	// Type "/continue", producing 0/3 matches.
	m = typeRunes(t, m, "/continue")
	m.refilterFromTop()
	if len(m.filtered) != 0 {
		t.Fatalf("expected 0 matches for /continue, got %d", len(m.filtered))
	}

	// Alt-Enter opens Send editor pinned to beta with "/continue" prefilled.
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	m2 := next.(model)
	if m2.mode != modeActionInput || m2.actionKind != actionSend {
		t.Fatalf("expected modeActionInput/actionSend, got mode=%v kind=%v err=%q", m2.mode, m2.actionKind, m2.errText)
	}
	if m2.actionTarget.session != "beta" {
		t.Fatalf("pinned session = %q, want beta", m2.actionTarget.session)
	}
	if m2.actionInput.Value() != "/continue" {
		t.Fatalf("prefill = %q, want /continue", m2.actionInput.Value())
	}
	view := m2.View().Content
	for _, want := range []string{"Server:", "Session: beta", "Pane: beta:", m2.actionTarget.paneID} {
		if !strings.Contains(view, want) {
			t.Errorf("Send editor view missing %q:\n%s", want, view)
		}
	}
	// Esc cancels and restores the search query.
	next, _ = m2.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m3 := next.(model)
	if m3.mode != modeList || m3.input.Value() != "/continue" {
		t.Fatalf("after Esc: mode=%v input=%q, want modeList and /continue", m3.mode, m3.input.Value())
	}
}

func TestActionSendSpaceIsolationAndSubmitDistinction(t *testing.T) {
	withTestTmuxServer(t)
	server := getTmuxServer()
	paneID := startShellSession(t, server, "beta")

	m := newModel()
	m.items = []string{"alpha", "beta", "gamma"}
	m.sessionPaths = map[string]string{"alpha": "/tmp", "beta": "/tmp", "gamma": "/tmp"}
	m.filtered = []int{0, 1, 2}
	m.cursor = 1
	m.input.SetValue("be")
	m.rememberSelection()

	// Open Send editor.
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	m2 := next.(model)
	if m2.mode != modeActionInput || m2.actionTarget.paneID != paneID {
		t.Fatalf("unexpected open state: mode=%v pane=%q want=%q", m2.mode, m2.actionTarget.paneID, paneID)
	}

	// Typing text containing spaces must not alter search input, filtered list, or open snippets.
	m2 = typeRunes(t, m2, "hello world")
	if m2.mode != modeActionInput {
		t.Fatalf("space changed mode to %v", m2.mode)
	}
	if m2.input.Value() != "be" || len(m2.filtered) != 3 || m2.cursor != 1 {
		t.Fatalf("search state mutated: input=%q filtered=%v cursor=%d", m2.input.Value(), m2.filtered, m2.cursor)
	}
	if m2.actionInput.Value() != "hello world" {
		t.Fatalf("actionInput = %q, want %q", m2.actionInput.Value(), "hello world")
	}

	// Alt-Enter inside Send editor sends text WITHOUT Enter (stays buffered, no GOT: line).
	next, cmd := m2.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	m3 := next.(model)
	if cmd == nil {
		t.Fatal("expected cmd for text-only send")
	}
	done := cmd().(actionSendDoneMsg)
	if done.err != nil || done.submit {
		t.Fatalf("text-only send result: err=%v submit=%v", done.err, done.submit)
	}
	next, _ = m3.Update(done)
	m4 := next.(model)
	if !strings.Contains(m4.sendConfirm, "sent text to") {
		t.Errorf("sendConfirm = %q, want prefix 'sent text to'", m4.sendConfirm)
	}
	capText := waitForPaneText(t, server, paneID, "hello world")
	if strings.Contains(capText, "GOT:hello world") {
		t.Fatalf("text-only send should not press Enter, got:\n%s", capText)
	}

	// Open Send editor again and press Enter (send + Enter) to submit.
	next, _ = m4.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	m5 := next.(model)
	m5 = typeRunes(t, m5, "!")
	next, cmd = m5.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m6 := next.(model)
	if cmd == nil {
		t.Fatal("expected cmd for send+Enter")
	}
	done = cmd().(actionSendDoneMsg)
	if done.err != nil || !done.submit {
		t.Fatalf("send+Enter result: err=%v submit=%v", done.err, done.submit)
	}
	next, _ = m6.Update(done)
	m7 := next.(model)
	if !strings.Contains(m7.sendConfirm, "sent + Enter to") {
		t.Errorf("sendConfirm = %q, want prefix 'sent + Enter to'", m7.sendConfirm)
	}
	waitForPaneText(t, server, paneID, "GOT:hello world!")
}

func TestActionSendWaitingPaneTargetingAndExplicitPaneRow(t *testing.T) {
	withTestTmuxServer(t)
	server := getTmuxServer()
	activePane := startShellSession(t, server, "agent")
	waitingPaneID, err := tmuxRunOutOn(server, "split-window", "-d", "-P", "-F", "#{pane_id}", "-t", "=agent:", "sh", "-c", "stty echo; while IFS= read -r line; do printf 'WAIT:%s\\n' \"$line\"; done")
	if err != nil {
		t.Fatalf("split-window: %v", err)
	}
	waitingPaneID = strings.TrimSpace(waitingPaneID)
	if waitingPaneID == activePane {
		t.Fatal("expected distinct waiting pane")
	}

	// Session row should pin the waiting pane.
	m := newModel()
	m.items = []string{"agent"}
	m.sessionPaths = map[string]string{"agent": "/tmp"}
	m.filtered = []int{0}
	m.waiting = waitingInfo{
		panes: []waitingPane{{session: "agent", paneID: waitingPaneID, state: "answer needed"}},
	}

	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	m2 := next.(model)
	if m2.actionTarget.paneID != waitingPaneID || !m2.actionWaitingPane {
		t.Fatalf("expected waiting pane %s pinned, got pane=%s waiting=%v", waitingPaneID, m2.actionTarget.paneID, m2.actionWaitingPane)
	}
	if !strings.Contains(m2.View().Content, "(waiting)") {
		t.Errorf("expected (waiting) indicator in view:\n%s", m2.View().Content)
	}
	m2.actionInput.SetValue("ping-wait")
	_, cmd := m2.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	done := cmd().(actionSendDoneMsg)
	if done.err != nil {
		t.Fatalf("send to waiting pane failed: %v", done.err)
	}
	waitForPaneText(t, server, waitingPaneID, "WAIT:ping-wait")

	// Explicit pane row pointing at activePane must NOT redirect to waitingPaneID.
	m3 := newModel()
	m3.src = srcPanes
	m3.items = []string{"agent:0.0 [sh] /tmp\tagent\t" + activePane + "\t/tmp"}
	m3.filtered = []int{0}
	m3.waiting = m.waiting
	next, _ = m3.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	m4 := next.(model)
	if m4.actionTarget.paneID != activePane || m4.actionWaitingPane {
		t.Fatalf("explicit pane row redirected: got pane=%s waiting=%v want=%s", m4.actionTarget.paneID, m4.actionWaitingPane, activePane)
	}
}

func TestActionCrossServerDuplicateAndPrefixNames(t *testing.T) {
	srv1, label1 := startExtraTestTmuxServer(t, "srv1")
	srv2, label2 := startExtraTestTmuxServer(t, "srv2")
	withAllServerEndpoints(t, []tmuxServerEndpoint{
		{label: label1, spec: srv1},
		{label: label2, spec: srv2},
	})

	pane1 := startShellSession(t, srv1, "beta")
	pane2 := startShellSession(t, srv2, "beta")
	// Prefix-overlapping session on srv1.
	if err := tmuxRunOn(srv1, "new-session", "-d", "-s", "beta-2"); err != nil {
		t.Fatalf("new-session beta-2: %v", err)
	}

	m := newModel()
	m.src = srcAll
	m.items = []string{"[srv1] beta", "[srv2] beta", "[srv1] beta-2"}
	m.sessionPaths = map[string]string{"[srv1] beta": "/tmp", "[srv2] beta": "/tmp", "[srv1] beta-2": "/tmp"}
	m.filtered = []int{0, 1, 2}
	m.cursor = 1 // [srv2] beta

	// Send to [srv2] beta only.
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	m2 := next.(model)
	if m2.actionServerLabel != "srv2" || m2.actionTarget.paneID != pane2 {
		t.Fatalf("expected srv2/%s, got %s/%s", pane2, m2.actionServerLabel, m2.actionTarget.paneID)
	}
	if !strings.Contains(m2.View().Content, "Server: srv2") {
		t.Errorf("view missing Server: srv2:\n%s", m2.View().Content)
	}
	m2.actionInput.SetValue("only-srv2")
	_, cmd := m2.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if done := cmd().(actionSendDoneMsg); done.err != nil {
		t.Fatalf("cross-server send failed: %v", done.err)
	}
	waitForPaneText(t, srv2, pane2, "GOT:only-srv2")
	if strings.Contains(capturePaneText(t, srv1, pane1), "only-srv2") {
		t.Fatalf("message leaked to srv1 beta")
	}

	// Rename [srv2] beta -> beta-renamed without touching srv1 beta or beta-2.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	m3 := next.(model)
	if m3.actionServerLabel != "srv2" || m3.actionTarget.session != "beta" {
		t.Fatalf("rename target = %s/%s, want srv2/beta", m3.actionServerLabel, m3.actionTarget.session)
	}
	m3.actionInput.SetValue("beta-renamed")
	_, cmd = m3.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if done := cmd().(actionRenameDoneMsg); done.err != nil {
		t.Fatalf("cross-server rename failed: %v", done.err)
	}
	list1, _ := tmuxRunOutOn(srv1, "list-sessions", "-F", "#{session_name}")
	list2, _ := tmuxRunOutOn(srv2, "list-sessions", "-F", "#{session_name}")
	if !strings.Contains(list1, "beta\n") && !strings.HasSuffix(list1, "beta") {
		t.Errorf("srv1 should still have beta, got:\n%s", list1)
	}
	if !strings.Contains(list2, "beta-renamed") {
		t.Errorf("srv2 should have beta-renamed, got:\n%s", list2)
	}

	// Missing exact session "beta" on srv2 must NOT fall back to "beta-renamed".
	if _, _, _, err := m.resolveActionTarget("[srv2] beta", false); err == nil {
		t.Fatal("expected exact lookup failure for missing [srv2] beta")
	}
}

func TestActionTargetVerificationFailurePreservesTextAndEscCancels(t *testing.T) {
	withTestTmuxServer(t)
	if err := tmuxRun("new-session", "-d", "-s", "alpha"); err != nil {
		t.Fatalf("new-session alpha: %v", err)
	}
	if err := tmuxRun("new-session", "-d", "-s", "beta"); err != nil {
		t.Fatalf("new-session beta: %v", err)
	}

	// Send editor: kill beta before confirming.
	m := newModel()
	m.items = []string{"alpha", "beta"}
	m.sessionPaths = map[string]string{"alpha": "/tmp", "beta": "/tmp"}
	m.filtered = []int{0, 1}
	m.cursor = 1
	m.input.SetValue("b")

	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	m2 := next.(model)
	if m2.mode != modeActionInput || m2.actionKind != actionSend {
		t.Fatalf("expected Send editor to open, got mode=%v err=%q", m2.mode, m2.errText)
	}
	m2.actionInput.SetValue("important prompt")
	if err := tmuxRun("kill-session", "-t", "=beta"); err != nil {
		t.Fatalf("kill beta: %v", err)
	}
	next, cmd := m2.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m3 := next.(model)
	done := cmd().(actionSendDoneMsg)
	if done.err == nil {
		t.Fatal("expected error when pinned pane was killed")
	}
	next, _ = m3.Update(done)
	m4 := next.(model)
	if m4.mode != modeActionInput || m4.actionPending {
		t.Fatalf("expected to stay in modeActionInput not pending, got mode=%v pending=%v", m4.mode, m4.actionPending)
	}
	if m4.actionInput.Value() != "important prompt" {
		t.Fatalf("typed text lost on error: got %q", m4.actionInput.Value())
	}
	if m4.errText == "" {
		t.Fatal("expected error message in status")
	}
	// Esc cancels and restores search input.
	next, _ = m4.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m5 := next.(model)
	if m5.mode != modeList || m5.input.Value() != "b" {
		t.Fatalf("Esc did not restore list state: mode=%v input=%q", m5.mode, m5.input.Value())
	}

	// Rename editor: duplicate target name fails and preserves typed text.
	if err := tmuxRun("new-session", "-d", "-s", "gamma"); err != nil {
		t.Fatalf("new-session gamma: %v", err)
	}
	m6 := newModel()
	m6.items = []string{"alpha", "gamma"}
	m6.filtered = []int{0, 1}
	m6.cursor = 1
	next, _ = m6.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	m7 := next.(model)
	m7.actionInput.SetValue("alpha")
	next, cmd = m7.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m8 := next.(model)
	rdone := cmd().(actionRenameDoneMsg)
	if rdone.err == nil {
		t.Fatal("expected duplicate-name rename error")
	}
	next, _ = m8.Update(rdone)
	m9 := next.(model)
	if m9.mode != modeActionInput || m9.actionInput.Value() != "alpha" || m9.errText == "" {
		t.Fatalf("rename error state invalid: mode=%v value=%q err=%q", m9.mode, m9.actionInput.Value(), m9.errText)
	}
}

func TestActionNewSessionIndependentFieldAndEscRestore(t *testing.T) {
	withTestTmuxServer(t)

	m := newModel()
	m.items = []string{"alpha", "beta"}
	m.sessionPaths = map[string]string{"alpha": "/tmp", "beta": "/tmp"}
	m.filtered = []int{0, 1}
	m.cursor = 1
	m.input.SetValue("al")
	m.rememberSelection()

	next, _ := m.Update(tea.KeyPressMsg{Code: 'm', Mod: tea.ModAlt})
	m2 := next.(model)
	if m2.mode != modeActionInput || m2.actionKind != actionNewSession {
		t.Fatalf("expected New session editor, got mode=%v kind=%v", m2.mode, m2.actionKind)
	}
	m2 = typeRunes(t, m2, "my workspace")
	if m2.input.Value() != "al" || m2.cursor != 1 {
		t.Fatalf("new-session typing mutated list state: input=%q cursor=%d", m2.input.Value(), m2.cursor)
	}
	// Cancel restores search & cursor.
	next, _ = m2.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m3 := next.(model)
	if m3.mode != modeList || m3.input.Value() != "al" {
		t.Fatalf("Esc did not restore list: mode=%v input=%q", m3.mode, m3.input.Value())
	}

	// Reopen and confirm creation.
	next, _ = m3.Update(tea.KeyPressMsg{Code: 'm', Mod: tea.ModAlt})
	m4 := next.(model)
	m4 = typeRunes(t, m4, "my workspace")
	_, cmd := m4.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	msg := cmd().(switchedMsg)
	if msg.path != "my-workspace" {
		t.Fatalf("created session = %q, want my-workspace", msg.path)
	}
}

// A grouped sibling (like the normal/-eink pair) shares every pane, so
// verification must stay bound to the session the user selected.
func TestActionGroupedSessionKeepsSelectedSession(t *testing.T) {
	server := getTmuxServer()
	pane := startShellSession(t, server, "grouped")
	if err := tmuxRunOn(server, "new-session", "-d", "-s", "grouped-eink", "-t", "=grouped"); err != nil {
		t.Fatalf("create grouped session: %v", err)
	}
	t.Cleanup(func() {
		for _, name := range []string{"grouped", "grouped-eink", "grouped-renamed"} {
			_ = tmuxRunOn(server, "kill-session", "-t", "="+name)
		}
	})

	for _, session := range []string{"grouped", "grouped-eink"} {
		target, err := resolveSessionPaneOn(session, pane, server)
		if err != nil || target.session != session {
			t.Fatalf("resolve %s = %q, %v", session, target.session, err)
		}
		msg := actionSendCmd(target, "to-"+session, true, false)().(actionSendDoneMsg)
		if msg.err != nil {
			t.Fatalf("send via %s: %v", session, msg.err)
		}
		waitForPaneText(t, server, pane, "GOT:to-"+session)
	}

	target, err := resolveSessionPaneOn("grouped", pane, server)
	if err != nil {
		t.Fatal(err)
	}
	if msg := actionRenameCmd(target, "grouped-renamed", false)().(actionRenameDoneMsg); msg.err != nil {
		t.Fatalf("rename: %v", msg.err)
	}
	if err := tmuxRunOn(server, "has-session", "-t", "=grouped-eink"); err != nil {
		t.Fatalf("rename touched the grouped sibling: %v", err)
	}

	other := startShellSession(t, server, "grouped-other")
	t.Cleanup(func() { _ = tmuxRunOn(server, "kill-session", "-t", "=grouped-other") })
	if _, err := resolveSessionPaneOn("grouped-eink", other, server); err == nil {
		t.Fatal("pane outside the session must be rejected")
	}
}

func TestActionEscIgnoredWhilePending(t *testing.T) {
	m := newModel()
	m.mode = modeActionInput
	m.actionPending = true
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if got := next.(model).mode; got != modeActionInput {
		t.Fatalf("mode = %v, want the editor to wait for its result", got)
	}
}
