package main

import (
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestLoopSessionCandidateClassification(t *testing.T) {
	loops := parseLoopSessions([]string{
		"tmux-ai-pr-12-123\t$4\t100\t200\t0\t1\t/tmp/test.sock\t/work",
		"tmux-ai-pr-12-123\t$4\t100\t200\t0\t0\t/tmp/test.sock\t/work",
		"tmux-ai-issue-13-234\t$5\t101\t200\t1\t1\t/tmp/test.sock\t/work",
		"tmux-ai-review-14-345\t$6\t102\t200\t0\t1\t/tmp/test.sock\t/work",
		"tmux-ai-review-15-456\t$7\t103\t200\t0\t\t/tmp/test.sock\t/work",
		"tmux-ai-pr-16-manual\t$8\t104\t200\t0\t1\t/tmp/test.sock\t/work",
	}, "example")
	if len(loops) != 4 {
		t.Fatalf("loops = %v", loops)
	}
	for name, want := range map[string]string{
		"tmux-ai-pr-12-123":     "pane running",
		"tmux-ai-issue-13-234":  "client attached",
		"tmux-ai-review-14-345": "",
		"tmux-ai-review-15-456": "state unknown",
	} {
		if got := loops[name].keepReason(func(int) error { return os.ErrProcessDone }); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
	dead := loops["tmux-ai-review-14-345"]
	if got := dead.keepReason(func(int) error { return nil }); got != "runner active" {
		t.Errorf("existing runner: %q", got)
	}
	if got := dead.keepReason(func(int) error { return syscall.EPERM }); got != "runner unknown" {
		t.Errorf("inaccessible runner: %q", got)
	}
}

func TestLoopSessionsPickerConfirmation(t *testing.T) {
	withIsolatedEnv(t)
	installFakeTmuxFormat(t, map[string]string{"session_name": "test"})
	m := newModel(false, false, false)
	m.height, m.width = 20, 88
	m.src, m.items = srcCommands, []string{loopSessionsCommand}
	m.refilter()
	palette, load := m.choose()
	m = palette.(model)
	if load == nil || m.src != srcLoopSessions || m.resultCommand != "" {
		t.Fatal("palette did not open the loop picker in place")
	}
	candidate, pinned, active := "tmux-ai-pr-1-123", "tmux-ai-issue-2-234", "tmux-ai-review-3-345"
	loaded, _ := m.Update(itemsMsg{generation: m.loadGeneration, src: srcLoopSessions,
		items: []string{active, pinned, candidate},
		loops: map[string]loopSession{
			candidate: {entry: candidate, name: candidate, id: "$1"},
			pinned:    {entry: pinned, name: pinned, id: "$2"},
			active:    {entry: active, name: active, id: "$3", reason: "runner active"},
		},
	})
	m = loaded.(model)
	m.pinned = map[string]bool{pinned: true}
	m.refilter()
	if sel, _ := m.selected(); sel != candidate {
		t.Fatalf("first entry = %q", sel)
	}
	for _, want := range []string{"CANDIDATE", "KEEP · pinned", "KEEP · runner active"} {
		if !strings.Contains(m.View().Content, want) {
			t.Errorf("view missing %q", want)
		}
	}
	space := tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	for _, mode := range []vimModeType{vimInsert, vimNormal} {
		m.vimMode = mode
		m.vimEnabled = mode == vimNormal
		for _, want := range []bool{true, false} {
			next, cmd := m.Update(space)
			m = next.(model)
			if cmd != nil || m.mode != modeList || m.loopCleanup.marked[candidate] != want {
				t.Fatalf("Space in vim mode %v: expected candidate marked=%v", mode, want)
			}
		}
	}
	m.vimMode, m.vimEnabled = vimInsert, false
	for row, idx := range m.filtered {
		if m.items[idx] == pinned {
			m.cursor = row
			break
		}
	}
	next, cmd := m.Update(space)
	m = next.(model)
	if cmd != nil || m.loopCleanup.marked[pinned] || !strings.Contains(m.errText, "pinned") {
		t.Fatal("Space should leave pinned sessions unmarked")
	}
	click := func(label string) {
		t.Helper()
		next, cmd := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: strings.Index(loopSessionsHeader, label), Y: m.listStartRow() - 1})
		if cmd != nil {
			t.Fatalf("click %s unexpectedly dispatched a command", label)
		}
		m = next.(model)
	}
	click("[Mark visible]")
	if len(m.marked) > 0 {
		t.Fatal("loop selections leaked into generic batch operations")
	}
	click("[Clean]")
	if targets := m.loopCleanup.targets; len(targets) != 1 || targets[0].name != candidate ||
		!strings.Contains(m.View().Content, candidate) || strings.Contains(m.View().Content, pinned) {
		t.Fatalf("unexpected confirmation: %s", m.View().Content)
	}
	cancelled, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = cancelled.(model)
	if cmd != nil || len(m.loopCleanup.targets) != 0 || m.loopCleanup.running {
		t.Fatal("Esc did not cancel")
	}
	confirmed, _ := m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	m = confirmed.(model)
	started, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || !started.(model).loopCleanup.running {
		t.Fatal("Enter did not start confirmed cleanup")
	}
}

func TestLoopSessionsNativeCleanup(t *testing.T) {
	withTestTmuxServer(t)
	tmux := func(args ...string) {
		t.Helper()
		if err := tmuxRun(args...); err != nil {
			t.Fatal(err)
		}
	}
	// The synthetic runner PID is beyond the PID range of supported kernels.
	candidate, restarted, replaced, pinned := "tmux-ai-pr-91-2147483647", "tmux-ai-issue-92-2147483647",
		"tmux-ai-review-93-2147483647", "tmux-ai-pr-94-2147483647"
	makeDead := func(name string) {
		t.Helper()
		tmux("new-session", "-d", "-s", name, "sleep 120")
		tmux("set-option", "-w", "-t", "="+name+":", "remain-on-exit", "on")
		tmux("respawn-pane", "-k", "-t", "="+name+":", "exit 0")
	}
	for _, name := range []string{candidate, restarted, replaced, pinned} {
		makeDead(name)
	}
	tmux("new-window", "-d", "-t", "="+candidate+":", "sleep 120")
	tmux("set-option", "-w", "-t", "="+candidate+":1", "remain-on-exit", "on")
	tmux("respawn-pane", "-k", "-t", "="+candidate+":1", "exit 0")

	var loaded itemsMsg
	deadline := time.Now().Add(3 * time.Second)
	for {
		var ok bool
		msg := loadLoopSessions(1, "qs-test-root", nil)
		loaded, ok = msg.(itemsMsg)
		if !ok {
			t.Fatalf("loop sessions did not load: %+v", msg)
		}
		ready := len(loaded.loops) == 4
		for _, loop := range loaded.loops {
			ready = ready && loop.reason == ""
		}
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("panes did not exit: %+v", loaded.loops)
		}
		time.Sleep(10 * time.Millisecond)
	}

	tmux("new-window", "-d", "-t", "="+restarted+":", "sleep 120")
	tmux("kill-session", "-t", "="+replaced)
	makeDead(replaced)
	if err := savePinned(map[string]bool{pinned: true}); err != nil {
		t.Fatal(err)
	}
	m := newModel(false, false, false)
	m.pinned = nil // The in-flight list predates the external pin.
	m.loadGeneration = loaded.generation
	shown, _ := m.Update(loaded)
	m = shown.(model)
	m.markVisibleLoops()
	confirm, _ := m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	started, clean := confirm.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if clean == nil {
		t.Fatal("confirmed batch did not start")
	}
	result := clean().(loopCleanupMsg)
	if !slices.Equal(result.removed, []string{candidate}) || result.skipped != 3 || len(result.errors) != 0 ||
		len(result.undo) != 1 || len(result.undo[0].session.Windows) != 2 {
		t.Fatalf("unexpected cleanup: %s; removed = %v; undo = %+v", result.summary(), result.removed, result.undo)
	}
	reloading, reload := started.Update(result)
	if next := reloading.(model); reload == nil || !next.loading || next.loopCleanup.running ||
		len(next.killedUndo) != 1 || !strings.Contains(next.View().Content, "Removed 1 · Skipped 3 · Failed 0") {
		t.Fatalf("cleanup result was not displayed before reloading: %s", next.View().Content)
	}
	for _, name := range []string{restarted, replaced, pinned, "qs-test-root"} {
		if err := tmuxRun("has-session", "-t", "="+name); err != nil {
			t.Errorf("expected to preserve %s: %v", name, err)
		}
	}
	if err := tmuxRun("has-session", "-t", "="+candidate); err == nil {
		t.Fatalf("candidate %s was not removed", candidate)
	}
}

// tmux ends a format argument at an unescaped "}", which used to drop the
// all-panes-dead check that follows the name comparison in the kill guard.
func TestLoopSessionsNativeKillGuardBraceInName(t *testing.T) {
	withTestTmuxServer(t)
	const name = "x}y"
	if err := tmuxRun("new-session", "-d", "-s", name, "sleep 120"); err != nil {
		t.Fatal(err)
	}
	if err := tmuxRun("set-option", "-w", "-t", "="+name+":", "remain-on-exit", "on"); err != nil {
		t.Fatal(err)
	}
	identity, err := tmuxRunOut("display-message", "-p", "-t", "="+name+":", "#{session_id}\t#{session_created}\t#{pid}")
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Split(identity, "\t")
	if len(fields) != 3 {
		t.Fatalf("identity = %q", identity)
	}
	loop := loopSession{name: name, id: fields[0], created: fields[1], serverPID: fields[2]}
	// The same command removeLoopSession runs, so the kill branch is real.
	kill := func() string {
		t.Helper()
		out, err := tmuxRunOut("if-shell", "-F", "-t", loop.id, loopKillGuard(loop),
			"kill-session -t '"+loop.id+"'", "display-message -p skipped")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	guard := func() string {
		t.Helper()
		out, err := tmuxRunOut("display-message", "-p", "-t", loop.id, loopKillGuard(loop))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	if got := guard(); got != "0" {
		t.Fatalf("live pane guard = %q, want 0", got)
	}
	if got := kill(); got != "skipped" {
		t.Fatalf("live pane kill output = %q, want skipped", got)
	}
	if err := tmuxRun("has-session", "-t", loop.id); err != nil {
		t.Fatalf("session with a live pane was removed: %v", err)
	}

	if err := tmuxRun("respawn-pane", "-k", "-t", "="+name+":", "exit 0"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for guard() != "1" {
		if time.Now().After(deadline) {
			t.Fatalf("dead pane guard = %q, want 1", guard())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := kill(); got != "" {
		t.Fatalf("dead pane kill output = %q, want empty", got)
	}
	if err := tmuxRun("has-session", "-t", loop.id); err == nil {
		t.Fatal("session with only dead panes and no client was not removed")
	}
}
