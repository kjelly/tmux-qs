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

func newNavTestModel(t *testing.T, vimEnabled bool) model {
	t.Helper()
	withIsolatedEnv(t)
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	resetConfigCache()
	t.Cleanup(resetConfigCache)

	// Write minimal config with group, template, and snippet so Alt-v/Alt-t/Ctrl-;/Space work.
	cfgPath := filepath.Join(cfgDir, "tmux-qs", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	cfgContent := `
[[session]]
name = "alpha"
path = "/tmp/alpha"
group = "work"

[[session]]
name = "beta-0"
path = "/tmp/beta-0"
group = "work"

[[session]]
name = "beta-1"
path = "/tmp/beta-1"
group = "work"

[[session]]
name = "beta-2"
path = "/tmp/beta-2"
group = "work"

[[session]]
name = "beta-3"
path = "/tmp/beta-3"
group = "work"

[[session]]
name = "beta-4"
path = "/tmp/beta-4"
group = "work"

[[session]]
name = "beta-5"
path = "/tmp/beta-5"
group = "work"

[[session]]
name = "beta-6"
path = "/tmp/beta-6"
group = "work"

[[session]]
name = "beta-7"
path = "/tmp/beta-7"
group = "work"

[[session]]
name = "gamma"
path = "/tmp/gamma"
group = "ops"

[[template]]
name = "dev"

[[template.windows]]
name = "editor"

[[snippet]]
name = "Continue"
text = "continue"
submit = true

[[snippet]]
name = "Review changes"
text = "review changes"
submit = true
`
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0o644); err != nil {
		t.Fatal(err)
	}
	resetConfigCache()

	m := newModel(false, false, vimEnabled)
	m.width = 120
	m.height = 10 // short height so listHeight() forces non-zero offset
	m.src = srcDefault
	m.mode = modeList
	m.items = []string{
		"alpha",
		"beta-0",
		"beta-1",
		"beta-2",
		"beta-3",
		"beta-4",
		"beta-5",
		"beta-6",
		"beta-7",
		"gamma",
	}
	m.sessionPaths = map[string]string{}
	m.sessionInfo = map[string]sessionInfo{}
	for _, name := range m.items {
		p := "/tmp/" + name
		m.sessionPaths[name] = p
		m.sessionInfo[name] = sessionInfo{path: p}
	}
	m.currentSession = "alpha"
	m.currentPath = "/tmp/alpha"
	m.refilter()
	return m
}

func seedPreviewScroll(m *model, entry string, lines, offset int) {
	var b strings.Builder
	for i := 0; i < lines; i++ {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "preview line %d", i)
	}
	m.previewEntry = entry
	m.previewContent = b.String()
	m.previewPaneEnd = lines
	m.previewOffset = offset
	m.previewFollowTail = false
	m.previewCache[entry] = previewCacheEntry{
		content: m.previewContent,
		paneEnd: m.previewPaneEnd,
		at:      time.Now(),
	}
}

func assertQuitCmd(t *testing.T, cmd tea.Cmd, label string) {
	t.Helper()
	if cmd == nil {
		t.Fatalf("%s: expected tea.Quit cmd, got nil", label)
	}
	// Call cmd only once: a tea.Tick command blocks forever on a second call.
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); !ok {
		t.Fatalf("%s: expected tea.QuitMsg, got %T", label, msg)
	}
}

func assertNotQuitCmd(t *testing.T, cmd tea.Cmd, label string) {
	t.Helper()
	if cmd == nil {
		return
	}
	if _, ok := cmd().(tea.QuitMsg); ok {
		t.Fatalf("%s: unexpectedly returned tea.QuitMsg", label)
	}
}

func setSelection(t *testing.T, m *model, target string) {
	t.Helper()
	for i, idx := range m.filtered {
		if strings.TrimSpace(m.items[idx]) == target {
			m.cursor = i
			m.clampScroll()
			return
		}
	}
	t.Fatalf("target %q not found in filtered items", target)
}

func assertRestoredListState(t *testing.T, m model, wantSrc sourceKind, wantInput, wantTag, wantGroup, wantSel string, wantOffset, wantPreviewOffset int) {
	t.Helper()
	if m.mode != modeList {
		t.Fatalf("mode = %v, want modeList", m.mode)
	}
	if m.src != wantSrc {
		t.Fatalf("src = %v, want %v", m.src, wantSrc)
	}
	if m.input.Value() != wantInput {
		t.Fatalf("input = %q, want %q", m.input.Value(), wantInput)
	}
	if m.tagFilter != wantTag {
		t.Fatalf("tagFilter = %q, want %q", m.tagFilter, wantTag)
	}
	if m.groupFilter != wantGroup {
		t.Fatalf("groupFilter = %q, want %q", m.groupFilter, wantGroup)
	}
	gotSel, ok := m.selected()
	if !ok || gotSel != wantSel {
		t.Fatalf("selected = (%q, %v), want (%q, true)", gotSel, ok, wantSel)
	}
	if m.offset != wantOffset {
		t.Fatalf("offset = %d, want %d", m.offset, wantOffset)
	}
	if m.previewOffset != wantPreviewOffset {
		t.Fatalf("previewOffset = %d, want %d", m.previewOffset, wantPreviewOffset)
	}
	if m.previewEntry != wantSel {
		t.Fatalf("previewEntry = %q, want %q", m.previewEntry, wantSel)
	}
}

func TestIssue18EscFromSnippetsRestoresQueryCursorAndPreview(t *testing.T) {
	installFakeTmuxFormat(t, map[string]string{
		"session_name":         "beta-6",
		"window_index":         "0",
		"pane_index":           "0",
		"pane_current_command": "claude",
		"pane_current_path":    "/tmp/beta-6",
		"pane_id":              "%42",
	})
	m := newNavTestModel(t, false)
	m.tagFilter = "go"
	m.groupFilter = "work"
	m.autoTags = map[string]tagSnapshot{}
	for _, name := range m.items {
		m.autoTags[m.sessionPaths[name]] = tagSnapshot{tags: []string{"go"}, at: time.Now()}
	}
	m.input.SetValue("beta")
	m.input.SetCursor(2)
	m.refilter()
	setSelection(t, &m, "beta-6")
	wantOffset := m.offset
	if wantOffset == 0 {
		t.Fatalf("test setup expected non-zero offset for beta-6 (listHeight=%d filtered=%d)", m.listHeight(), len(m.filtered))
	}
	seedPreviewScroll(&m, "beta-6", 40, 7)

	// Open snippets via Space (gamepad Y).
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	m = next.(model)
	if m.mode != modeSnippetSelect {
		t.Fatalf("mode = %v, want modeSnippetSelect", m.mode)
	}
	if m.input.Value() != "" {
		t.Fatalf("snippet picker should clear its own filter input, got %q", m.input.Value())
	}

	// Return via Esc (gamepad B).
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(model)
	assertNotQuitCmd(t, cmd, "Esc from snippets")
	assertRestoredListState(t, m, srcDefault, "beta", "go", "work", "beta-6", wantOffset, 7)
	if m.input.Position() != 2 {
		t.Fatalf("input cursor = %d, want 2", m.input.Position())
	}
}

func TestEscRestoresStateFromAllSubViews(t *testing.T) {
	setupParent := func(t *testing.T) (model, int) {
		t.Helper()
		m := newNavTestModel(t, false)
		m.groupFilter = "work"
		m.autoTags = map[string]tagSnapshot{
			"/tmp/beta-6": {tags: []string{"go"}, at: time.Now()},
		}
		m.input.SetValue("beta")
		m.refilter()
		setSelection(t, &m, "beta-6")
		seedPreviewScroll(&m, "beta-6", 40, 5)
		return m, m.offset
	}

	t.Run("agent select", func(t *testing.T) {
		// Ensure at least one monitored agent command is installed in PATH.
		fakeBin := t.TempDir()
		agent := "claude"
		if err := os.WriteFile(filepath.Join(fakeBin, agent), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))
		m, wantOff := setupParent(t)
		next, _ := m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModAlt})
		m = next.(model)
		if m.mode != modeAgentSelect {
			t.Fatalf("mode = %v, want modeAgentSelect", m.mode)
		}
		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc from agent select")
		assertRestoredListState(t, m, srcDefault, "beta", "", "work", "beta-6", wantOff, 5)
	})

	t.Run("template select", func(t *testing.T) {
		m, wantOff := setupParent(t)
		next, _ := m.Update(tea.KeyPressMsg{Code: 't', Mod: tea.ModAlt})
		m = next.(model)
		if m.mode != modeAgentSelect || !m.templateMode {
			t.Fatalf("mode=%v templateMode=%v, want modeAgentSelect templateMode=true", m.mode, m.templateMode)
		}
		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc from template select")
		if m.templateMode {
			t.Fatal("templateMode was not cleared on Esc")
		}
		assertRestoredListState(t, m, srcDefault, "beta", "", "work", "beta-6", wantOff, 5)
	})

	t.Run("files", func(t *testing.T) {
		m, wantOff := setupParent(t)
		next, _ := m.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
		m = next.(model)
		if m.src != srcFiles {
			t.Fatalf("src = %v, want srcFiles", m.src)
		}
		cancelledGen := m.loadGeneration
		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc from files")
		assertRestoredListState(t, m, srcDefault, "beta", "", "work", "beta-6", wantOff, 5)

		// Late filesMsg from the cancelled files load must be discarded.
		next, _ = m.Update(filesMsg{generation: cancelledGen, dir: "/tmp/beta-6", files: []string{"late.go"}})
		m = next.(model)
		assertRestoredListState(t, m, srcDefault, "beta", "", "work", "beta-6", wantOff, 5)
	})

	t.Run("branches", func(t *testing.T) {
		m, wantOff := setupParent(t)
		next, _ := m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
		m = next.(model)
		next, _ = m.Update(branchesMsg{
			generation: m.loadGeneration,
			repo:       "/tmp/beta-6",
			branches:   []branchEntry{{name: "main"}, {name: "feat/esc"}},
		})
		m = next.(model)
		if m.mode != modeBranch {
			t.Fatalf("mode = %v, want modeBranch", m.mode)
		}
		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc from branches")
		assertRestoredListState(t, m, srcDefault, "beta", "", "work", "beta-6", wantOff, 5)
	})

	t.Run("tags", func(t *testing.T) {
		m, _ := setupParent(t)
		m.autoTags = map[string]tagSnapshot{}
		for _, name := range m.items {
			m.autoTags[m.sessionPaths[name]] = tagSnapshot{tags: []string{"go"}, at: time.Now()}
		}
		m.tagFilter = "go"
		m.refilter()
		setSelection(t, &m, "beta-6")
		wantOff := m.offset
		seedPreviewScroll(&m, "beta-6", 40, 5)
		next, _ := m.Update(tea.KeyPressMsg{Code: ',', Mod: tea.ModCtrl})
		m = next.(model)
		if m.mode != modeTag {
			t.Fatalf("mode = %v, want modeTag", m.mode)
		}
		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc from tags")
		assertRestoredListState(t, m, srcDefault, "beta", "go", "work", "beta-6", wantOff, 5)
	})

	t.Run("groups", func(t *testing.T) {
		m, wantOff := setupParent(t)
		next, _ := m.Update(tea.KeyPressMsg{Code: ';', Mod: tea.ModCtrl})
		m = next.(model)
		if m.mode != modeGroup {
			t.Fatalf("mode = %v, want modeGroup", m.mode)
		}
		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc from groups")
		assertRestoredListState(t, m, srcDefault, "beta", "", "work", "beta-6", wantOff, 5)
	})

	t.Run("session notes", func(t *testing.T) {
		m, wantOff := setupParent(t)
		next, _ := m.Update(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl})
		m = next.(model)
		if m.mode != modeSessionNote {
			t.Fatalf("mode = %v, want modeSessionNote", m.mode)
		}
		m.noteEditor.SetValue("discard")
		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc from session notes")
		assertRestoredListState(t, m, srcDefault, "beta", "", "work", "beta-6", wantOff, 5)
	})

	t.Run("actions (commands palette)", func(t *testing.T) {
		m, wantOff := setupParent(t)
		next, _ := m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
		m = next.(model)
		if m.src != srcCommands {
			t.Fatalf("src = %v, want srcCommands", m.src)
		}
		cancelledGen := m.loadGeneration
		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc from commands")
		assertRestoredListState(t, m, srcDefault, "beta", "", "work", "beta-6", wantOff, 5)

		// Late itemsMsg from cancelled Commands load must be discarded.
		next, _ = m.Update(itemsMsg{generation: cancelledGen, src: srcCommands, items: []string{"late"}})
		m = next.(model)
		assertRestoredListState(t, m, srcDefault, "beta", "", "work", "beta-6", wantOff, 5)
	})

	t.Run("windows", func(t *testing.T) {
		m, wantOff := setupParent(t)
		next, _ := m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
		m = next.(model)
		next, _ = m.Update(windowsMsg{
			generation: m.loadGeneration,
			items:      []string{"0   main                 [claude]\tbeta-6\t%10"},
		})
		m = next.(model)
		if m.src != srcWindows {
			t.Fatalf("src = %v, want srcWindows", m.src)
		}
		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc from windows")
		assertRestoredListState(t, m, srcDefault, "beta", "", "work", "beta-6", wantOff, 5)
	})
}

func TestMultiLayerEscReturns(t *testing.T) {
	t.Run("sessions -> snippets -> session note -> esc -> esc -> esc", func(t *testing.T) {
		installFakeTmuxFormat(t, map[string]string{
			"session_name":         "beta-6",
			"window_index":         "0",
			"pane_index":           "0",
			"pane_current_command": "claude",
			"pane_current_path":    "/tmp/beta-6",
			"pane_id":              "%42",
		})
		m := newNavTestModel(t, false)
		m.input.SetValue("beta")
		m.refilter()
		setSelection(t, &m, "beta-6")
		wantOff := m.offset
		seedPreviewScroll(&m, "beta-6", 40, 6)

		// Layer 1: open snippets
		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
		m = next.(model)
		if m.mode != modeSnippetSelect {
			t.Fatalf("mode = %v, want modeSnippetSelect", m.mode)
		}
		m.input.SetValue("review")
		m.refilter()
		wantSnippetSel := m.snippetChoices[m.filtered[m.cursor]]

		// Layer 2: open session note from snippets
		next, _ = m.Update(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl})
		m = next.(model)
		if m.mode != modeSessionNote {
			t.Fatalf("mode = %v, want modeSessionNote", m.mode)
		}

		// Esc 1: note -> snippets (restoring snippet query and selection)
		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc 1 from note")
		if m.mode != modeSnippetSelect || m.input.Value() != "review" {
			t.Fatalf("after Esc 1: mode=%v input=%q, want modeSnippetSelect %q", m.mode, m.input.Value(), "review")
		}
		if got := m.snippetChoices[m.filtered[m.cursor]]; snippetActionKey(got) != snippetActionKey(wantSnippetSel) {
			t.Fatalf("after Esc 1: snippet=%q, want %q", got.Name, wantSnippetSel.Name)
		}

		// Esc 2: snippets -> sessions (restoring query, cursor, offset, preview)
		next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc 2 from snippets")
		assertRestoredListState(t, m, srcDefault, "beta", "", "", "beta-6", wantOff, 6)

		// Esc 3: outermost -> quit
		_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		assertQuitCmd(t, cmd, "Esc 3 at outermost")
	})

	t.Run("sessions -> snippets -> help -> esc -> esc -> esc", func(t *testing.T) {
		installFakeTmuxFormat(t, map[string]string{
			"session_name":         "beta-5",
			"window_index":         "0",
			"pane_index":           "0",
			"pane_current_command": "claude",
			"pane_current_path":    "/tmp/beta-5",
			"pane_id":              "%43",
		})
		m := newNavTestModel(t, false)
		m.input.SetValue("beta")
		m.refilter()
		setSelection(t, &m, "beta-5")
		wantOff := m.offset
		seedPreviewScroll(&m, "beta-5", 40, 4)

		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
		m = next.(model)
		next, _ = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
		m = next.(model)
		if m.mode != modeHelp {
			t.Fatalf("mode = %v, want modeHelp", m.mode)
		}

		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc from help")
		if m.mode != modeSnippetSelect {
			t.Fatalf("after help Esc: mode=%v, want modeSnippetSelect", m.mode)
		}

		next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc from snippets")
		assertRestoredListState(t, m, srcDefault, "beta", "", "", "beta-5", wantOff, 4)

		_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		assertQuitCmd(t, cmd, "Esc at outermost")
	})

	t.Run("sessions -> commands -> loop sessions -> loop confirm -> 4x esc", func(t *testing.T) {
		m := newNavTestModel(t, false)
		m.input.SetValue("beta")
		m.refilter()
		setSelection(t, &m, "beta-6")
		wantOff := m.offset
		seedPreviewScroll(&m, "beta-6", 40, 8)

		// Layer 1: Commands
		next, _ := m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
		m = next.(model)
		next, _ = m.Update(itemsMsg{
			generation: m.loadGeneration,
			src:        srcCommands,
			items:      []string{loopSessionsCommand, "Tmux: Reload Tmux Config"},
		})
		m = next.(model)
		m.input.SetValue("Loop")
		m.refilter()
		seedPreviewScroll(&m, loopSessionsCommand, 30, 3)

		// Layer 2: Loop Sessions
		next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = next.(model)
		if m.src != srcLoopSessions {
			t.Fatalf("src = %v, want srcLoopSessions", m.src)
		}
		loopName := "tmux-ai-issue-18-999"
		next, _ = m.Update(itemsMsg{
			generation: m.loadGeneration,
			src:        srcLoopSessions,
			items:      []string{loopName},
			loops:      map[string]loopSession{loopName: {entry: loopName, name: loopName, id: "$9"}},
		})
		m = next.(model)
		m.input.SetValue("issue-18")
		m.refilter()
		seedPreviewScroll(&m, loopName, 30, 2)

		// Layer 3: Loop confirmation
		next, _ = m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
		m = next.(model)
		if len(m.loopCleanup.targets) != 1 {
			t.Fatalf("expected loop confirmation open, got %+v", m.loopCleanup.targets)
		}

		// Esc 1: cancel confirmation -> stay on loop sessions with query/preview intact
		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc 1 from loop confirm")
		if len(m.loopCleanup.targets) != 0 {
			t.Fatal("loop confirmation should be closed")
		}
		assertRestoredListState(t, m, srcLoopSessions, "issue-18", "", "", loopName, 0, 2)

		// Esc 2: loop sessions -> commands (restoring query "Loop" and preview)
		next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc 2 from loop sessions")
		assertRestoredListState(t, m, srcCommands, "Loop", "", "", loopSessionsCommand, 0, 3)

		// Esc 3: commands -> sessions (restoring query "beta", selection, offset, preview)
		next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc 3 from commands")
		assertRestoredListState(t, m, srcDefault, "beta", "", "", "beta-6", wantOff, 8)

		// Esc 4: outermost -> quit
		_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		assertQuitCmd(t, cmd, "Esc 4 at outermost")
	})

	t.Run("sessions -> cleanup -> cleanup confirm -> 3x esc", func(t *testing.T) {
		m := newNavTestModel(t, false)
		m.input.SetValue("beta")
		m.refilter()
		setSelection(t, &m, "beta-6")
		wantOff := m.offset
		seedPreviewScroll(&m, "beta-6", 40, 6)

		// Layer 1: Cleanup
		next, _ := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModAlt})
		m = next.(model)
		if m.src != srcCleanup {
			t.Fatalf("src = %v, want srcCleanup", m.src)
		}
		stale1, stale2 := "old-1", "old-2"
		next, _ = m.Update(itemsMsg{
			generation: m.loadGeneration,
			src:        srcCleanup,
			items:      []string{stale1, stale2},
			cleanups: map[string]cleanupSession{
				stale1: {entry: stale1, name: stale1, id: "$1", staleReason: "missing path"},
				stale2: {entry: stale2, name: stale2, id: "$2", staleReason: "inactive 9d"},
			},
		})
		m = next.(model)
		m.input.SetValue("old-2")
		m.refilter()
		seedPreviewScroll(&m, stale2, 30, 4)

		// Layer 2: Cleanup confirmation
		next, _ = m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
		m = next.(model)
		if len(m.cleanup.targets) != 1 {
			t.Fatalf("expected cleanup confirmation open, got %+v", m.cleanup.targets)
		}
		m.cleanup.offset = 1

		// Esc 1: cancel confirmation
		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc 1 from cleanup confirm")
		if len(m.cleanup.targets) != 0 || m.cleanup.offset != 0 {
			t.Fatalf("cleanup confirmation not reset: targets=%v offset=%d", m.cleanup.targets, m.cleanup.offset)
		}
		assertRestoredListState(t, m, srcCleanup, "old-2", "", "", stale2, 0, 4)

		// Esc 2: cleanup -> sessions
		next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc 2 from cleanup")
		assertRestoredListState(t, m, srcDefault, "beta", "", "", "beta-6", wantOff, 6)

		// Esc 3: outermost -> quit
		_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		assertQuitCmd(t, cmd, "Esc 3 at outermost")
	})
}

func TestEscFallbackWhenWaitingTargetVanishesAndEnrichmentPreserved(t *testing.T) {
	t.Run("waiting target vanishes during background update", func(t *testing.T) {
		m := newNavTestModel(t, false)
		m.waiting = waitingInfo{
			panes: []waitingPane{
				{session: "alpha", window: "0", index: 0, paneID: "%1", cmd: "claude", state: "approval needed", ttyIdle: 10 * time.Second},
				{session: "beta", window: "0", index: 0, paneID: "%2", cmd: "claude", state: "turn complete", ttyIdle: 5 * time.Second},
			},
		}
		next, _ := m.showWaiting()
		m = next.(model)
		setSelection(t, &m, m.items[1])
		seedPreviewScroll(&m, m.items[1], 30, 5)

		// Enter Commands sub-view.
		next, _ = m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
		m = next.(model)
		if m.src != srcCommands {
			t.Fatalf("src = %v, want srcCommands", m.src)
		}

		// Background watcher removes the previously selected beta pane.
		m.waiting = waitingInfo{
			panes: []waitingPane{
				{session: "alpha", window: "0", index: 0, paneID: "%1", cmd: "claude", state: "approval needed", ttyIdle: 20 * time.Second},
			},
		}

		// Esc returns to Waiting and falls back safely to the remaining row, resetting preview scroll.
		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "Esc to waiting after target vanished")
		if m.src != srcWaiting || m.mode != modeList {
			t.Fatalf("src=%v mode=%v, want srcWaiting modeList", m.src, m.mode)
		}
		if len(m.filtered) != 1 || m.cursor != 0 {
			t.Fatalf("filtered=%d cursor=%d, want 1 and 0", len(m.filtered), m.cursor)
		}
		sel, ok := m.selected()
		if !ok || !strings.Contains(sel, "alpha") {
			t.Fatalf("fallback selected = %q, want alpha pane", sel)
		}
		if m.previewOffset != 0 {
			t.Fatalf("previewOffset = %d, want 0 after target vanished", m.previewOffset)
		}
	})

	t.Run("source enrichment updates stacked parent frame", func(t *testing.T) {
		m := newNavTestModel(t, false)
		m.sourceBaseItems = append([]string(nil), m.items...)
		m.pushReturnFrame()
		m.mode = modeSnippetSelect
		m.items = []string{"Continue"}
		m.refilter()

		next, _ := m.Update(sourceEnrichmentMsg{generation: m.loadGeneration, items: []string{"/late/enriched"}})
		m = next.(model)
		next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		if m.mode != modeList {
			t.Fatalf("mode = %v, want modeList", m.mode)
		}
		found := false
		for _, item := range m.items {
			if item == "/late/enriched" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("enriched item lost on Esc: %v", m.items)
		}
	})
}

func TestVimModeAndCtrlCSemanticsPreserved(t *testing.T) {
	t.Run("vim nested sub-source toggles normal then returns then quits", func(t *testing.T) {
		m := newNavTestModel(t, true)
		m.input.SetValue("beta")
		m.refilter()
		setSelection(t, &m, "beta-6")
		wantOff := m.offset
		seedPreviewScroll(&m, "beta-6", 40, 5)

		// Enter Commands sub-source in vimInsert.
		next, _ := m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
		m = next.(model)
		if m.src != srcCommands || m.vimMode != vimInsert {
			t.Fatalf("src=%v vimMode=%v, want srcCommands vimInsert", m.src, m.vimMode)
		}

		// Esc 1 in vimInsert -> vimNormal (stays in Commands).
		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "vim Esc 1 in commands")
		if m.src != srcCommands || m.vimMode != vimNormal {
			t.Fatalf("after Esc 1: src=%v vimMode=%v, want srcCommands vimNormal", m.src, m.vimMode)
		}

		// Esc 2 in vimNormal -> pops back to Sessions (restoring query, cursor, offset, preview).
		next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "vim Esc 2 in commands normal")
		assertRestoredListState(t, m, srcDefault, "beta", "", "", "beta-6", wantOff, 5)
		if m.vimMode != vimInsert {
			t.Fatalf("vimMode = %v, want vimInsert restored", m.vimMode)
		}

		// Esc 3 at outermost vimInsert -> vimNormal.
		next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		m = next.(model)
		assertNotQuitCmd(t, cmd, "vim Esc 3 at outermost insert")
		if m.vimMode != vimNormal {
			t.Fatalf("vimMode = %v, want vimNormal", m.vimMode)
		}

		// Esc 4 at outermost vimNormal -> quit.
		_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		assertQuitCmd(t, cmd, "vim Esc 4 at outermost normal")
	})

	t.Run("ctrl+c quits immediately from any nested layer", func(t *testing.T) {
		installFakeTmuxFormat(t, map[string]string{
			"session_name":         "alpha",
			"window_index":         "0",
			"pane_index":           "0",
			"pane_current_command": "claude",
			"pane_current_path":    "/tmp/alpha",
			"pane_id":              "%1",
		})
		cases := []struct {
			name  string
			setup func(m model) model
		}{
			{
				name: "snippets",
				setup: func(m model) model {
					u, _ := m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
					return u.(model)
				},
			},
			{
				name: "session note",
				setup: func(m model) model {
					u, _ := m.Update(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl})
					return u.(model)
				},
			},
			{
				name: "help",
				setup: func(m model) model {
					u, _ := m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
					return u.(model)
				},
			},
			{
				name: "commands",
				setup: func(m model) model {
					u, _ := m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
					return u.(model)
				},
			},
			{
				name: "cleanup confirm",
				setup: func(m model) model {
					u, _ := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModAlt})
					m = u.(model)
					u, _ = m.Update(itemsMsg{
						generation: m.loadGeneration,
						src:        srcCleanup,
						items:      []string{"old-1"},
						cleanups:   map[string]cleanupSession{"old-1": {entry: "old-1", name: "old-1", id: "$1", staleReason: "missing path"}},
					})
					m = u.(model)
					u, _ = m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
					return u.(model)
				},
			},
			{
				name: "files",
				setup: func(m model) model {
					u, _ := m.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
					return u.(model)
				},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				m := tc.setup(newNavTestModel(t, false))
				_, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
				assertQuitCmd(t, cmd, "ctrl+c in "+tc.name)
			})
		}
	})
}

func TestEscFromSubSourceRestoresSourceMetadata(t *testing.T) {
	m := newNavTestModel(t, false)
	info := map[string]sessionInfo{
		"alpha": {path: "/tmp/a/work"},
		"beta":  {path: "/tmp/b/work"},
	}
	updated, _ := m.Update(itemsMsg{generation: m.loadGeneration, src: srcConfigs, items: []string{"alpha", "beta"}, info: info, sourceTopology: "parent"})
	m = updated.(model)
	m.annots["alpha"] = "main"
	m.dirty["alpha"] = true

	updated, _ = m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	m = updated.(model)
	updated, _ = m.Update(itemsMsg{generation: m.loadGeneration, src: srcCommands, items: []string{"cmd"}, sourceTopology: "child"})
	m = updated.(model)
	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = updated.(model)

	if m.sessionPaths["beta"] != "/tmp/b/work" || m.sessionInfo["alpha"].path != "/tmp/a/work" {
		t.Errorf("session metadata not restored: paths=%v info=%v", m.sessionPaths, m.sessionInfo)
	}
	if m.annots["alpha"] != "main" || !m.dirty["alpha"] {
		t.Errorf("git annotations not restored: annots=%v dirty=%v", m.annots, m.dirty)
	}
	if len(m.entryHintPath) != 2 || !m.dupBasenames["work"] {
		t.Errorf("path hints not restored: hints=%v dup=%v", m.entryHintPath, m.dupBasenames)
	}
	if m.watchSourceTopology != "parent" {
		t.Errorf("watchSourceTopology = %q, want parent", m.watchSourceTopology)
	}
	if cmd == nil {
		t.Error("expected async refresh commands after returning to the parent source")
	}
}

func TestEscFromSubSourceRestartsInterruptedParentLoad(t *testing.T) {
	m := newNavTestModel(t, false)
	updated, _ := m.reload(srcPanes)
	m = updated.(model)
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	m = updated.(model)
	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = updated.(model)

	if m.src != srcPanes || !m.loading || cmd == nil {
		t.Fatalf("src=%v loading=%v cmd=%v, want the parent load restarted", m.src, m.loading, cmd != nil)
	}
}

func TestFailedSnippetPickerThenEscQuits(t *testing.T) {
	installFakeTmuxFormat(t, map[string]string{
		"session_name":         "alpha",
		"window_index":         "0",
		"pane_index":           "0",
		"pane_current_command": "less",
		"pane_current_path":    "/tmp/alpha",
		"pane_id":              "%42",
	})
	m := newNavTestModel(t, false)
	m.resolvedCfg.Snippets = []SnippetConfig{{Name: "Continue", Commands: []string{"claude", "codex"}, Text: "continue"}}
	m.resolvedCfg.DynamicSnippets = nil

	for _, key := range []tea.KeyPressMsg{{Code: tea.KeySpace, Text: " "}, {Code: 's', Mod: tea.ModCtrl}} {
		next, _ := m.Update(key)
		m = next.(model)
		if m.mode != modeList || !strings.Contains(m.errText, "no snippets") {
			t.Fatalf("mode=%v errText=%q, want a failed picker open", m.mode, m.errText)
		}
	}
	_, quit := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	assertQuitCmd(t, quit, "Esc after failed snippet open")
}

// openNoteThenLoad opens an overlay over the current list and lets a load of
// the same source finish underneath it, which returns the UI to the list.
func openNoteThenLoad(m model) model {
	src, items := m.src, m.items
	m.openSessionNote("alpha", tmuxServerSpec{})
	next, _ := m.Update(itemsMsg{generation: m.loadGeneration, src: src, items: items})
	return next.(model)
}

func TestSourceLoadUnderOverlayDropsItsReturnFrames(t *testing.T) {
	m := openNoteThenLoad(newNavTestModel(t, false))
	_, quit := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	assertQuitCmd(t, quit, "Esc after load replaced overlay")

	// The parent of a sub-source belongs to another source and must survive.
	m = newNavTestModel(t, false)
	next, _ := m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	m = next.(model)
	next, _ = m.Update(itemsMsg{generation: m.loadGeneration, src: srcCommands, items: []string{"cmd"}})
	m = openNoteThenLoad(next.(model))
	next, back := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(model)
	assertNotQuitCmd(t, back, "Esc from commands")
	if m.src != srcDefault {
		t.Fatalf("src = %v, want srcDefault", m.src)
	}
	_, quit = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	assertQuitCmd(t, quit, "outermost Esc")
}

func TestEscFromSideSourceReturnsHomeBeforeQuitting(t *testing.T) {
	isQuit := func(cmd tea.Cmd) bool {
		if cmd == nil {
			return false
		}
		_, ok := cmd().(tea.QuitMsg)
		return ok
	}
	for _, vim := range []bool{false, true} {
		for _, src := range []sourceKind{srcPanes, srcWaiting, srcConfigs} {
			withCleanCacheEnv(t)
			m := newModel()
			m.width, m.height = 100, 24
			if vim {
				m.vimEnabled, m.vimMode = true, vimNormal
			}
			opened, _ := m.activateSource(src)
			side := opened.(model)
			if side.src != src {
				t.Fatalf("activateSource(%v) left src=%v", src, side.src)
			}
			back, cmd := side.handleKey(tea.KeyPressMsg{Code: tea.KeyEsc})
			home := back.(model)
			if isQuit(cmd) || home.src != srcDefault || home.mode != modeList {
				t.Fatalf("vim=%v: Esc on %v: src=%v quit=%v, want Sessions without quitting", vim, src, home.src, isQuit(cmd))
			}
			if _, cmd := home.handleKey(tea.KeyPressMsg{Code: tea.KeyEsc}); !isQuit(cmd) {
				t.Fatalf("vim=%v: Esc on the home list should quit", vim)
			}
		}
	}

	// Sessions and All are one list: Esc on All exits.
	m := newModel()
	all, _ := m.activateSource(srcAll)
	if _, cmd := all.(model).handleKey(tea.KeyPressMsg{Code: tea.KeyEsc}); !isQuit(cmd) {
		t.Fatal("Esc on All should quit when the picker started on Sessions")
	}
	// A picker that started on another list exits from that list.
	m = newModel()
	m.src, m.homeSrc = srcPanes, srcPanes
	if _, cmd := m.handleKey(tea.KeyPressMsg{Code: tea.KeyEsc}); !isQuit(cmd) {
		t.Fatal("Esc on the list the picker started on should quit")
	}
}
