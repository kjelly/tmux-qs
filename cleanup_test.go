package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestCleanupSessionClassification(t *testing.T) {
	existingDir := t.TempDir()
	missingDir := filepath.Join(t.TempDir(), "gone")
	now := time.Unix(1_700_000_000, 0)
	oldAct := now.Add(-10 * 24 * time.Hour).Unix()
	recentAct := now.Add(-2 * 24 * time.Hour).Unix()
	opts := WatchingConfig{Commands: []string{"claude", "codex"}}

	line := func(name, id string, created, activity int64, pid, attached int, sock, path, dead, cmd, title, marker string) string {
		return fmt.Sprintf("%s\t%s\t%d\t%d\t%d\t%d\t%s\t%s\t%s\t%s\t%s\t%s",
			name, id, created, activity, pid, attached, sock, path, dead, cmd, title, marker)
	}

	got := parseCleanupSessions([]string{
		line("missing", "$1", recentAct, recentAct, 100, 0, "/tmp/test.sock", missingDir, "0", "bash", "", ""),
		line("inactive", "$2", oldAct, oldAct, 100, 0, "/tmp/test.sock", existingDir, "0", "bash", "", ""),
		line("recent", "$3", recentAct, recentAct, 100, 0, "/tmp/test.sock", existingDir, "0", "bash", "", ""),
		line("attached", "$4", oldAct, oldAct, 100, 1, "/tmp/test.sock", missingDir, "0", "bash", "", ""),
		line("agent", "$5", oldAct, oldAct, 100, 0, "/tmp/test.sock", missingDir, "0", "claude", "", ""),
		line("wrapper-agent", "$6", oldAct, oldAct, 100, 0, "/tmp/test.sock", missingDir, "0", "node", "codex task", ""),
		line("dead-agent", "$7", oldAct, oldAct, 100, 0, "/tmp/test.sock", missingDir, "1", "claude", "", ""),
		line("bad-state", "$8", oldAct, oldAct, 100, 0, "/tmp/test.sock", missingDir, "", "bash", "", ""),
		// Base session is old, but its -eink twin is recently active -> not stale.
		line("twin-recent", "$9", oldAct, oldAct, 100, 0, "/tmp/test.sock", existingDir, "0", "bash", "", ""),
		line("twin-recent-eink", "$10", recentAct, recentAct, 100, 0, "/tmp/test.sock", existingDir, "0", "bash", "", ""),
		// Base session is detached, but its -eink twin is attached -> protected.
		line("twin-attached", "$11", oldAct, oldAct, 100, 0, "/tmp/test.sock", missingDir, "0", "bash", "", ""),
		line("twin-attached-eink", "$12", oldAct, oldAct, 100, 1, "/tmp/test.sock", missingDir, "0", "bash", "", ""),
		// Internal tmux-qs pane should be ignored.
		line("missing", "$1", recentAct, recentAct, 100, 0, "/tmp/test.sock", missingDir, "0", "claude", "", "1"),
	}, "srv-a", opts, now)

	if _, ok := got["recent"]; ok {
		t.Error("recent session should not be classified as stale")
	}
	if _, ok := got["twin-recent"]; ok {
		t.Error("session with recently active -eink twin should not be stale")
	}
	if _, ok := got["twin-recent-eink"]; ok {
		t.Error("-eink twin should not be listed directly")
	}

	wantKeep := map[string]string{
		"missing":       "",
		"inactive":      "",
		"attached":      "client attached",
		"agent":         "agent working",
		"wrapper-agent": "agent working",
		"dead-agent":    "",
		"bad-state":     "state unknown",
		"twin-attached": "client attached",
	}
	for name, want := range wantKeep {
		c, ok := got[name]
		if !ok {
			t.Errorf("missing expected stale session %q", name)
			continue
		}
		if reason := c.evalKeepReason(); reason != want {
			t.Errorf("%s: keepReason = %q, want %q", name, reason, want)
		}
	}
	if got["missing"].staleReason != "missing path" {
		t.Errorf("missing staleReason = %q", got["missing"].staleReason)
	}
	if got["inactive"].staleReason != "inactive 10d" {
		t.Errorf("inactive staleReason = %q", got["inactive"].staleReason)
	}
	if !isCurrentCleanupSession("work", "/tmp/a.sock", "work-eink", "/tmp/a.sock") {
		t.Error("expected base session of current -eink session to be protected")
	}
	if isCurrentCleanupSession("work", "/tmp/b.sock", "work", "/tmp/a.sock") {
		t.Error("same-named session on another socket must not be treated as current")
	}
}

func TestCleanupPickerSelectionConfirmationAndHiddenMarks(t *testing.T) {
	withIsolatedEnv(t)
	m := newModel(false, false, false)
	m.height, m.width = 24, 110
	m.src = srcCleanup

	old1, old2, old3 := "old-1", "old-2", "old-3"
	pinned, busy, current, attached := "pin-1", "agent-1", "cur-1", "att-1"
	items := []string{old1, old2, old3, pinned, busy, current, attached}
	cleanups := map[string]cleanupSession{
		old1:     {entry: old1, name: old1, id: "$1", server: tmuxServerSpec{flag: "-S", value: "/tmp/s1"}, staleReason: "missing path"},
		old2:     {entry: old2, name: old2, id: "$2", server: tmuxServerSpec{flag: "-S", value: "/tmp/s1"}, staleReason: "missing path"},
		old3:     {entry: old3, name: old3, id: "$3", server: tmuxServerSpec{flag: "-S", value: "/tmp/s1"}, staleReason: "inactive 9d"},
		pinned:   {entry: pinned, name: pinned, id: "$4", server: tmuxServerSpec{flag: "-S", value: "/tmp/s1"}, staleReason: "missing path"},
		busy:     {entry: busy, name: busy, id: "$5", server: tmuxServerSpec{flag: "-S", value: "/tmp/s1"}, staleReason: "missing path", agentBusy: true, keepReason: "agent working"},
		current:  {entry: current, name: current, id: "$6", server: tmuxServerSpec{flag: "-S", value: "/tmp/s1"}, staleReason: "missing path", current: true, keepReason: "current session"},
		attached: {entry: attached, name: attached, id: "$7", server: tmuxServerSpec{flag: "-S", value: "/tmp/s1"}, staleReason: "missing path", attached: true, keepReason: "client attached"},
	}
	loaded, _ := m.Update(itemsMsg{generation: m.loadGeneration, src: srcCleanup, items: items, cleanups: cleanups})
	m = loaded.(model)
	m.pinned = map[string]bool{pinned: true}
	m.refilter()

	// Filter to 1/3: old-2 only. Unmarked Ctrl-d confirms only old-2.
	m.input.SetValue("old-2")
	m.refilter()
	if len(m.filtered) != 1 || m.items[m.filtered[0]] != old2 {
		t.Fatalf("expected only old-2 filtered, got %v", m.filtered)
	}
	next, cmd := m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	m = next.(model)
	if cmd != nil || len(m.cleanup.targets) != 1 || m.cleanup.targets[0].name != old2 {
		t.Fatalf("expected only old-2 in confirmation, got %+v", m.cleanup.targets)
	}
	confirmView := m.View().Content
	for _, want := range []string{"Remove 1 stale session(s)?", "[s1] old-2 · missing path", "Alt-u restores windows/panes/layout & dirs only"} {
		if !strings.Contains(confirmView, want) {
			t.Errorf("confirmation missing %q:\n%s", want, confirmView)
		}
	}
	if strings.Contains(confirmView, old1) || strings.Contains(confirmView, old3) {
		t.Fatalf("confirmation leaked unfiltered sessions:\n%s", confirmView)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(model)
	if len(m.cleanup.targets) != 0 {
		t.Fatal("Esc did not cancel confirmation")
	}

	// Alt-a marks ONLY matching candidates.
	m.input.SetValue("old-2")
	m.refilter()
	next, _ = m.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModAlt})
	m = next.(model)
	if len(m.cleanup.marked) != 1 || !m.cleanup.marked[old2] {
		t.Fatalf("Alt-a marked unexpected set: %+v", m.cleanup.marked)
	}

	// Mark old-1, then filter to old-2 -> hidden mark must be disclosed in header and confirmation.
	m.cleanup.marked = nil
	m.input.SetValue("")
	m.refilter()
	for row, idx := range m.filtered {
		if m.items[idx] == old1 {
			m.cursor = row
			break
		}
	}
	space := tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	for _, mode := range []vimModeType{vimInsert, vimNormal} {
		m.vimMode = mode
		m.vimEnabled = mode == vimNormal
		for _, want := range []bool{true, false} {
			next, cmd := m.Update(space)
			m = next.(model)
			if cmd != nil || m.cleanup.marked[old1] != want {
				t.Fatalf("Space in vim mode %v: marked=%v want=%v", mode, m.cleanup.marked[old1], want)
			}
		}
	}
	m.vimMode, m.vimEnabled = vimInsert, false
	next, _ = m.Update(space)
	m = next.(model)
	m.input.SetValue("old-2")
	m.refilter()
	if !strings.Contains(m.View().Content, "1 marked (1 hidden by filter)") {
		t.Fatalf("header did not disclose hidden marked item:\n%s", m.View().Content)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	m = next.(model)
	hiddenView := m.View().Content
	if !strings.Contains(hiddenView, "includes 1 marked session(s) hidden by current filter") ||
		!strings.Contains(hiddenView, "[s1] old-1 · missing path (hidden by filter)") {
		t.Fatalf("confirmation did not disclose hidden marked item:\n%s", hiddenView)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(model)

	// Protected rows cannot be marked.
	m.cleanup.marked = nil
	m.input.SetValue("")
	m.refilter()
	for name, wantReason := range map[string]string{
		pinned:   "pinned",
		busy:     "agent working",
		current:  "current session",
		attached: "client attached",
	} {
		for row, idx := range m.filtered {
			if m.items[idx] == name {
				m.cursor = row
				break
			}
		}
		next, _ = m.Update(space)
		m = next.(model)
		if m.cleanup.marked[name] || !strings.Contains(m.errText, wantReason) {
			t.Errorf("protected %s: marked=%v err=%q (want %q)", name, m.cleanup.marked[name], m.errText, wantReason)
		}
	}

	// Vim dd opens confirmation for cursor candidate; mouse clicks work.
	m.cursor = 0
	for row, idx := range m.filtered {
		if m.items[idx] == old3 {
			m.cursor = row
			break
		}
	}
	m.vimMode, m.vimEnabled = vimNormal, true
	next, _ = m.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
	m = next.(model)
	next, _ = m.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
	m = next.(model)
	if len(m.cleanup.targets) != 1 || m.cleanup.targets[0].name != old3 {
		t.Fatalf("vim dd did not confirm old-3: %+v", m.cleanup.targets)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(model)
	m.vimMode, m.vimEnabled = vimInsert, false

	click := func(label string) {
		t.Helper()
		next, cmd := m.Update(tea.MouseClickMsg{
			Button: tea.MouseLeft, X: strings.Index(cleanupSessionsHeader, label), Y: m.listStartRow() - 1,
		})
		if cmd != nil {
			t.Fatalf("click %s unexpectedly dispatched a command", label)
		}
		m = next.(model)
	}
	click("[Mark visible]")
	if len(m.cleanup.marked) != 3 {
		t.Fatalf("expected 3 eligible candidates marked, got %+v", m.cleanup.marked)
	}
	click("[Clean]")
	if len(m.cleanup.targets) != 3 {
		t.Fatalf("expected 3 targets in confirmation, got %+v", m.cleanup.targets)
	}
}

func startIsolatedCleanupServer(t *testing.T, name string) tmuxServerSpec {
	t.Helper()
	sock := filepath.Join(t.TempDir(), name+".sock")
	server := tmuxServerSpec{flag: "-S", value: sock}
	if err := tmuxRunOn(server, "new-session", "-d", "-s", "root-keep"); err != nil {
		t.Fatalf("start isolated tmux server %s: %v", name, err)
	}
	t.Cleanup(func() {
		_ = tmuxRunOn(server, "kill-server")
	})
	return server
}

func makeMissingPathSession(t *testing.T, server tmuxServerSpec, name string, cmd ...string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	args := []string{"new-session", "-d", "-s", name, "-c", dir}
	args = append(args, cmd...)
	if err := tmuxRunOn(server, args...); err != nil {
		t.Fatalf("create session %s: %v", name, err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCleanupNativeSearchCancelAndUndo(t *testing.T) {
	withIsolatedEnv(t)
	server := startIsolatedCleanupServer(t, "search")
	oldServer := getTmuxServer()
	oldAll := allServersMode
	setTmuxServer(server)
	allServersMode = false
	t.Cleanup(func() {
		setTmuxServer(oldServer)
		allServersMode = oldAll
	})

	for _, name := range []string{"old-1", "old-2", "old-3"} {
		makeMissingPathSession(t, server, name, "sleep 120")
	}

	msg := loadCleanupSessions(1, "root-keep", nil)
	loaded, ok := msg.(itemsMsg)
	if !ok {
		t.Fatalf("loadCleanupSessions failed: %+v", msg)
	}
	if !slices.Equal(loaded.items, []string{"old-1", "old-2", "old-3"}) {
		t.Fatalf("items = %v", loaded.items)
	}

	m := newModel(false, false, false)
	m.height, m.width = 24, 110
	m.src = srcCleanup
	m.loadGeneration = loaded.generation
	shown, _ := m.Update(loaded)
	m = shown.(model)
	m.input.SetValue("old-2")
	m.refilter()

	// First Ctrl-d shows confirmation for only old-2; Esc cancels.
	confirm, _ := m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	m = confirm.(model)
	if len(m.cleanup.targets) != 1 || m.cleanup.targets[0].name != "old-2" {
		t.Fatalf("expected only old-2 confirmed, got %+v", m.cleanup.targets)
	}
	cancelled, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = cancelled.(model)
	for _, name := range []string{"old-1", "old-2", "old-3"} {
		if err := tmuxRunOn(server, "has-session", "-t", "="+name); err != nil {
			t.Fatalf("cancel should preserve %s: %v", name, err)
		}
	}

	// Confirm and execute old-2 only.
	confirm, _ = m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	started, runCmd := confirm.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if runCmd == nil {
		t.Fatal("Enter did not start cleanup")
	}
	res := runCmd().(cleanupResultMsg)
	if !slices.Equal(res.removed, []string{"old-2"}) || res.skipped != 0 || len(res.errors) != 0 {
		t.Fatalf("unexpected cleanup result: %s", res.summary())
	}
	if err := tmuxRunOn(server, "has-session", "-t", "=old-2"); err == nil {
		t.Fatal("old-2 should have been removed")
	}
	for _, name := range []string{"old-1", "old-3", "root-keep"} {
		if err := tmuxRunOn(server, "has-session", "-t", "="+name); err != nil {
			t.Errorf("expected %s to remain: %v", name, err)
		}
	}

	// Alt-u rebuilds session layout (even though original process cannot be recovered).
	after, reloadCmd := started.Update(res)
	m = after.(model)
	if reloadCmd == nil || !strings.Contains(m.View().Content, "Removed 1 · Skipped 0 · Failed 0") || !strings.Contains(m.View().Content, "undo layout only") {
		t.Fatalf("unexpected result view:\n%s", m.View().Content)
	}
	if len(m.killedUndo) != 1 {
		t.Fatalf("expected 1 undo snapshot, got %d", len(m.killedUndo))
	}
	if err := undoKillCmd(m.killedUndo)(); err != nil {
		t.Fatalf("undoKillCmd failed: %v", err)
	}
	if err := tmuxRunOn(server, "has-session", "-t", "=old-2"); err != nil {
		t.Fatalf("old-2 should be recreated by undo: %v", err)
	}
}

func TestCleanupNativeCrossServerSameName(t *testing.T) {
	withIsolatedEnv(t)
	srvA := startIsolatedCleanupServer(t, "srv-a")
	srvB := startIsolatedCleanupServer(t, "srv-b")
	makeMissingPathSession(t, srvA, "shared", "sleep 120")
	makeMissingPathSession(t, srvB, "shared", "sleep 120")

	endpoints := []tmuxServerEndpoint{
		{label: "srv-a", spec: srvA},
		{label: "srv-b", spec: srvB},
	}
	msg := loadCleanupSessionsOn(endpoints, 1, "", "", nil, WatchingConfig{})
	loaded, ok := msg.(itemsMsg)
	if !ok {
		t.Fatalf("loadCleanupSessionsOn failed: %+v", msg)
	}
	if !slices.Equal(loaded.items, []string{"[srv-a] shared", "[srv-b] shared"}) {
		t.Fatalf("items = %v", loaded.items)
	}
	target := loaded.cleanups["[srv-a] shared"]
	res := cleanupStaleSessions([]cleanupSession{target}, WatchingConfig{}, "", "")().(cleanupResultMsg)
	if !slices.Equal(res.removed, []string{"[srv-a] shared"}) || res.skipped != 0 || len(res.errors) != 0 {
		t.Fatalf("unexpected result: %s", res.summary())
	}
	if err := tmuxRunOn(srvA, "has-session", "-t", "=shared"); err == nil {
		t.Fatal("srv-a shared should have been removed")
	}
	if err := tmuxRunOn(srvB, "has-session", "-t", "=shared"); err != nil {
		t.Fatalf("srv-b shared must be preserved: %v", err)
	}
}

func TestCleanupNativeStateChangesAndPartialFailure(t *testing.T) {
	withIsolatedEnv(t)
	server := startIsolatedCleanupServer(t, "changes")
	oldServer := getTmuxServer()
	setTmuxServer(server)
	t.Cleanup(func() { setTmuxServer(oldServer) })

	recreatedDir := makeMissingPathSession(t, server, "recreated", "sleep 120")
	makeMissingPathSession(t, server, "replaced", "sleep 120")
	makeMissingPathSession(t, server, "pinned", "sleep 120")
	makeMissingPathSession(t, server, "became-agent", "sleep 120")
	makeMissingPathSession(t, server, "candidate", "sleep 120")

	opts := WatchingConfig{Commands: []string{"claude"}}
	loaded := loadCleanupSessionsOn([]tmuxServerEndpoint{{label: "changes", spec: server}}, 1, "root-keep", "", nil, opts).(itemsMsg)
	if len(loaded.cleanups) != 5 {
		t.Fatalf("expected 5 stale sessions, got %+v", loaded.cleanups)
	}

	// Mutate state during confirmation window.
	if err := os.MkdirAll(recreatedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := tmuxRunOn(server, "kill-session", "-t", "=replaced"); err != nil {
		t.Fatal(err)
	}
	makeMissingPathSession(t, server, "replaced", "sleep 120")
	if err := savePinned(map[string]bool{"[changes] pinned": true}); err != nil {
		t.Fatal(err)
	}
	// Replace the pane command with a process whose argv[0] is "claude" (matching opts.Commands).
	// Pass -c /tmp so respawn succeeds even though the session's original path was deleted.
	if err := tmuxRunOn(server, "respawn-pane", "-k", "-t", "=became-agent:", "-c", t.TempDir(), "bash", "-c", "exec -a claude sleep 120"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		out, _ := tmuxRunOutOn(server, "display-message", "-p", "-t", "=became-agent:", "#{pane_current_command}")
		if out == "claude" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("became-agent pane command stayed %q", out)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Broken target: socket path under a nonexistent directory causes tmux to fail with "error connecting to ...".
	badSocket := filepath.Join(t.TempDir(), "missing", "broken.sock")
	badTarget := cleanupSession{
		entry:       "[broken] fail-me",
		label:       "broken",
		name:        "fail-me",
		id:          "$99",
		created:     "100",
		serverPID:   "100",
		server:      tmuxServerSpec{flag: "-S", value: badSocket},
		staleReason: "missing path",
	}

	targets := []cleanupSession{
		loaded.cleanups["[changes] recreated"],
		loaded.cleanups["[changes] replaced"],
		loaded.cleanups["[changes] pinned"],
		loaded.cleanups["[changes] became-agent"],
		loaded.cleanups["[changes] candidate"],
		badTarget,
	}
	res := cleanupStaleSessions(targets, opts, "root-keep", "")().(cleanupResultMsg)
	if !slices.Equal(res.removed, []string{"[changes] candidate"}) || res.skipped != 4 || len(res.errors) != 1 {
		t.Fatalf("unexpected result: %s; removed=%v skipped=%d errors=%v", res.summary(), res.removed, res.skipped, res.errors)
	}
	if err := tmuxRunOn(server, "has-session", "-t", "=candidate"); err == nil {
		t.Fatal("candidate should have been removed")
	}
	for _, name := range []string{"recreated", "replaced", "pinned", "became-agent", "root-keep"} {
		if err := tmuxRunOn(server, "has-session", "-t", "="+name); err != nil {
			t.Errorf("expected %s to be preserved: %v", name, err)
		}
	}
}

// tmux ends a format argument at an unescaped "}", which used to drop the
// attached check that follows the name comparison in the atomic kill guard.
func TestCleanupNativeKillGuardFormatCharactersInName(t *testing.T) {
	withIsolatedEnv(t)
	server := startIsolatedCleanupServer(t, "format-name")
	const name = "a,b}c#d"
	makeMissingPathSession(t, server, name, "sleep 120")

	loaded := loadCleanupSessionsOn([]tmuxServerEndpoint{{spec: server}}, 1, "", "", nil, WatchingConfig{}).(itemsMsg)
	target, ok := loaded.cleanups[name]
	if !ok {
		t.Fatalf("items = %v", loaded.items)
	}
	guard := func() string {
		out, err := tmuxRunOutOn(server, "display-message", "-p", "-t", target.id, cleanupKillGuard(target))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := guard(); got != "1" {
		t.Fatalf("detached guard = %q, want 1", got)
	}

	client := exec.Command("tmux", "-S", server.value, "-C", "attach-session", "-t", target.id)
	stdin, err := client.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = client.Wait()
	})
	deadline := time.Now().Add(2 * time.Second)
	for {
		out, _ := tmuxRunOutOn(server, "display-message", "-p", "-t", target.id, "#{session_attached}")
		if out == "1" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("control client did not attach, session_attached=%q", out)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := guard(); got != "0" {
		t.Fatalf("attached guard = %q, want 0", got)
	}
}
