package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// finishLoad runs a source load and its follow-up work to completion, so the
// result does not depend on which background command finishes first.
func finishLoad(t *testing.T, m model, cmd tea.Cmd) model {
	t.Helper()
	if cmd == nil {
		t.Fatal("switching source started no load")
	}
	loaded, ok := cmd().(itemsMsg)
	if !ok {
		t.Fatal("source load failed")
	}
	next, _ := m.Update(loaded)
	m = next.(model)
	if !allServersMode {
		next, _ = m.Update(zoxideEnrichmentCmd(loaded.info, m.loadGeneration)())
		m = next.(model)
	}
	repos := repositoryCmd(m.items, m.sessionPaths, m.loadGeneration)().(repositoriesMsg)
	next, _ = m.Update(annotMsg{generation: repos.generation, entries: repos.entries, values: resolveBranchesByDir(repos.byDir)})
	return next.(model)
}

// fixtureRows drops rows of unrelated tmux servers, which --all-servers also
// finds on a developer machine.
func fixtureRows(m model, servers []string) []string {
	return slices.DeleteFunc(filteredEntries(m), func(row string) bool {
		server, _ := sessionServer(row)
		return server != "" && !slices.Contains(servers, server)
	})
}

func clickSourceTab(t *testing.T, m model, src sourceKind) (model, tea.Cmd) {
	t.Helper()
	for _, item := range m.sourceTabLayout() {
		if item.tab.src == src {
			return clickAt(m, item.x, m.inputPad+1+item.row)
		}
	}
	t.Fatalf("no tab for source %v", src)
	return m, nil
}

// aliasFixture prepares running sessions, a Config entry, a git directory on
// branch "topic-alias" and a plain directory. It returns the two directories.
func aliasFixture(t *testing.T) (gitDir, plainDir string) {
	t.Helper()
	// --all-servers scans TMPDIR but not TMUX_TMPDIR; start servers in both.
	sockets := t.TempDir()
	t.Setenv("TMPDIR", sockets)
	t.Setenv("TMUX_TMPDIR", sockets)
	withTestTmuxServer(t)
	root := t.TempDir()
	gitDir, plainDir = filepath.Join(root, "repo"), filepath.Join(root, "plain")
	docs := filepath.Join(root, "docs-dir")
	for _, dir := range []string{filepath.Join(gitDir, ".git"), plainDir, docs} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(gitDir, ".git", "HEAD"), []byte("ref: refs/heads/topic-alias\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"api", "web", "wait"} {
		if _, err := tmuxRunOut("new-session", "-d", "-s", name, "-c", root); err != nil {
			t.Fatal(err)
		}
	}
	cfg := filepath.Join(root, "config.toml")
	if err := os.WriteFile(cfg, []byte("[[session]]\nname = \"docs\"\npath = \""+docs+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMUX_QS_CONFIG", cfg)
	resetConfigCache()
	t.Cleanup(resetConfigCache)
	bin := t.TempDir()
	script := "#!/bin/sh\ncat <<'DATA'\n100 " + plainDir + "\n1 " + gitDir + "\nDATA\n"
	if err := os.WriteFile(filepath.Join(bin, "zoxide"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return gitDir, plainDir
}

// requireSameThroughEveryEntry switches between the two tabs through every
// entry point and checks rows, order and branch search each time.
func requireSameThroughEveryEntry(t *testing.T, m model, want []string, gitDir string, servers ...string) {
	t.Helper()
	key := func(msg tea.KeyMsg) func(model) (model, tea.Cmd) {
		return func(m model) (model, tea.Cmd) {
			next, cmd := m.Update(msg)
			return next.(model), cmd
		}
	}
	click := func(src sourceKind) func(model) (model, tea.Cmd) {
		return func(m model) (model, tea.Cmd) { return clickSourceTab(t, m, src) }
	}
	m = finishLoad(t, m, loadCmd(m.src, m.loadGeneration, m.currentSession, m.sessionInfo))
	for _, step := range []struct {
		name string
		do   func(model) (model, tea.Cmd)
		src  sourceKind
	}{
		{"startup", nil, srcDefault},
		{"Ctrl-a", key(tea.KeyMsg{Type: tea.KeyCtrlA}), srcAll},
		{"click Sessions", click(srcDefault), srcDefault},
		{"click All", click(srcAll), srcAll},
		{"[", key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'['}}), srcDefault},
		{"]", key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}}), srcAll},
	} {
		if step.do != nil {
			var cmd tea.Cmd
			m, cmd = step.do(m)
			m = finishLoad(t, m, cmd)
		}
		if m.src != step.src {
			t.Fatalf("%s: src = %v, want %v", step.name, m.src, step.src)
		}
		if got := fixtureRows(m, servers); !slices.Equal(got, want) {
			t.Fatalf("%s: rows = %q, want %q", step.name, got, want)
		}
		m.input.SetValue("topic-alias")
		m.refilter()
		if got := fixtureRows(m, servers); !slices.Equal(got, []string{gitDir}) {
			t.Fatalf("%s: branch search = %q, want %q", step.name, got, gitDir)
		}
		m.input.SetValue("")
		m.refilter()
	}
}

func newAliasTestModel() model {
	m := newModel()
	m.width, m.height = 120, 30
	m.currentSession = "qs-test-root"
	return m
}

func TestSessionsAndAllSameList(t *testing.T) {
	gitDir, plainDir := aliasFixture(t)
	m := newAliasTestModel()
	m.pinned = map[string]bool{"web": true}
	m.waiting = waitingInfo{bySession: map[string][]procCount{"wait": {{name: "claude", count: 1}}}}
	want := []string{"web", "api", "wait", gitDir, plainDir, "docs", "qs-test-root"}
	// Distinct visit times, so that ties do not decide the order: the
	// waiting session must not float above the more recently visited one.
	m.recentCache = recentFile{entries: map[string]recentEntry{
		"api":  {Last: now().Unix(), Count: 1},
		"wait": {Last: now().Unix() - 60, Count: 1},
	}}
	requireSameThroughEveryEntry(t, m, want, gitDir)
}

func TestSessionsAndAllSameServers(t *testing.T) {
	gitDir, plainDir := aliasFixture(t)
	second, _ := startSecondTestTmuxServer(t, "b")
	withAllServerTestEndpoints(t, nil)
	first := getTmuxServer().value
	m := newAliasTestModel()
	// Distinct visit times, so that ties do not decide the order.
	m.currentSession = ""
	want := []string{
		"[" + first + "] api", "[" + first + "] qs-test-root", "[" + first + "] wait", "[" + first + "] web",
		"[" + second + "] qs-test-root-2",
		// This mode loads no zoxide scores: git first, then source order.
		gitDir, "docs", plainDir,
	}
	m.recentCache = recentFile{entries: map[string]recentEntry{}}
	for i, row := range want[:5] {
		m.recentCache.entries[row] = recentEntry{Last: now().Unix() - int64(i)*60, Count: 1}
	}
	requireSameThroughEveryEntry(t, m, want, gitDir, first, second)
}

func TestSessionsAndAllLabelsAndEmptyView(t *testing.T) {
	const note = "same list as Sessions"
	for _, width := range layoutWidths {
		m := newLayoutTestModel(t, width, 12)
		m.currentSession = "api"
		m.src = srcDefault
		if view := requireViewFits(t, m); !strings.Contains(view, "Current: api") || strings.Contains(view, note) {
			t.Fatalf("width %d Sessions header:\n%s", width, view)
		}
		m.src = srcAll
		want := "Current: api · " + note
		if width == 48 {
			want = "Current: api · same" // clipped, never wrapped
		}
		if view := requireViewFits(t, m); !strings.Contains(view, want) {
			t.Fatalf("width %d All header missing %q:\n%s", width, want, view)
		}
		requireClicksMatchText(t, m)

		m.currentSession, m.items = "", nil
		m.refilter()
		var empty [][]string
		for _, src := range []sourceKind{srcDefault, srcAll} {
			m.src = src
			view := requireViewFits(t, m)
			for _, line := range []string{"[Sessions]", "[All ^a]", "No sessions, Config entries or", "Alt-m: create workspace"} {
				if width < 102 {
					line = strings.Trim(line, "[]") // compact tabs
				}
				if !strings.Contains(view, line) {
					t.Fatalf("width %d source %v missing %q:\n%s", width, src, line, view)
				}
			}
			if strings.Contains(view, note) != (src == srcAll) {
				t.Fatalf("width %d source %v note:\n%s", width, src, view)
			}
			empty = append(empty, m.emptyListLines())
		}
		if !slices.Equal(empty[0], empty[1]) {
			t.Fatalf("empty views differ: %q", empty)
		}
	}
}
