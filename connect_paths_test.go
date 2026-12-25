package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These tests drive the functions that actually change tmux state when the
// user confirms a row (connect, template application, pane switching) against
// a private tmux server with one control-mode client attached.

// connectTestClient starts the private server with a predictable shell and
// one attached client, and routes switch-client at that client.
func connectTestClient(t *testing.T) {
	t.Helper()
	withTestTmuxServer(t)
	resetConfigCache()
	t.Cleanup(resetConfigCache)
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatalf("tests need bash as the pane shell: %v", err)
	}
	// The caller's login shell may not be POSIX; the markers below are
	// written by commands typed into panes.
	if err := tmuxRun("set-option", "-g", "default-shell", bash); err != nil {
		t.Fatal(err)
	}
	client := startLastSessionTestClient(t, "qs-test-root")
	t.Setenv(popupClientEnv, client)
	t.Setenv("TMUX_QS_FLOATING", "")
}

func connectTestDir(t *testing.T, name string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func clientSession(t *testing.T) string {
	t.Helper()
	got, err := tmuxRunOut("list-clients", "-F", "#{client_session}")
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// sessionRootedAt returns the name of the one session whose path is dir.
func sessionRootedAt(t *testing.T, dir string) string {
	t.Helper()
	var names []string
	for name, path := range tmuxSessionPaths() {
		if filepath.Clean(path) == filepath.Clean(dir) {
			names = append(names, name)
		}
	}
	if len(names) != 1 {
		t.Fatalf("sessions rooted at %s = %v, want exactly one (all: %v)", dir, names, tmuxSessionPaths())
	}
	return names[0]
}

func windowCount(t *testing.T, session string) int {
	t.Helper()
	lines, err := tmuxRunLines("list-windows", "-t", "="+session, "-F", "#{window_id}")
	if err != nil {
		t.Fatal(err)
	}
	return len(lines)
}

// waitForFile waits for a marker written by a command typed into a pane.
func waitForFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s was never created by the pane command", path)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestConnectExistingSessionSwitchesClient(t *testing.T) {
	connectTestClient(t)
	dir := connectTestDir(t, "work")
	if err := tmuxRun("new-session", "-d", "-s", "work", "-c", dir); err != nil {
		t.Fatal(err)
	}
	if err := tmuxRun("split-window", "-d", "-t", "=work:", "-c", dir); err != nil {
		t.Fatal(err)
	}
	panes, err := tmuxRunLines("list-panes", "-t", "=work:", "-F", "#{pane_id}")
	if err != nil || len(panes) != 2 {
		t.Fatalf("panes = %v, %v", panes, err)
	}
	before := len(tmuxSessionPaths())

	// A pane row connects to its session and focuses that pane.
	if err := connect("work", panes[1], false, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := clientSession(t); got != "work" {
		t.Fatalf("client session = %q, want work", got)
	}
	active, err := tmuxRunOut("display-message", "-p", "-t", "=work:", "#{pane_id}")
	if err != nil || active != panes[1] {
		t.Fatalf("active pane = %q, %v, want %s", active, err, panes[1])
	}
	if after := len(tmuxSessionPaths()); after != before {
		t.Fatalf("connecting to an existing session changed the session count: %d -> %d", before, after)
	}
}

func TestConnectDirectoryCreatesThenReusesSession(t *testing.T) {
	connectTestClient(t)
	dir := connectTestDir(t, "project")

	if err := connect(dir, "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	name := sessionRootedAt(t, dir)
	if got := clientSession(t); got != name {
		t.Fatalf("client session = %q, want new session %q", got, name)
	}

	// Leave, then pick the same directory again: no second session.
	if err := tmuxRun("switch-client", "-t", "=qs-test-root"); err != nil {
		t.Fatal(err)
	}
	if err := connect(dir, "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	if again := sessionRootedAt(t, dir); again != name {
		t.Fatalf("second connect used session %q, want %q", again, name)
	}
	if got := clientSession(t); got != name {
		t.Fatalf("client session after reconnect = %q, want %q", got, name)
	}
}

// Two workspaces can share a session name candidate. The path the picker
// recorded for the row decides which one the user meant.
func TestConnectHintPathDisagreeingWithSessionCreatesNewOne(t *testing.T) {
	connectTestClient(t)
	old := connectTestDir(t, "old")
	wanted := connectTestDir(t, "wanted")
	if err := tmuxRun("new-session", "-d", "-s", "foo", "-c", old); err != nil {
		t.Fatal(err)
	}

	if err := connect("foo", "", false, "", wanted); err != nil {
		t.Fatal(err)
	}
	name := sessionRootedAt(t, wanted)
	if name == "foo" {
		t.Fatal("the session rooted elsewhere was reused for the hinted path")
	}
	if got := clientSession(t); got != name {
		t.Fatalf("client session = %q, want %q", got, name)
	}
	if got := sessionRootedAt(t, old); got != "foo" {
		t.Fatalf("original session = %q, want foo left in place", got)
	}

	// A matching hint goes to the existing session.
	if err := connect("foo", "", false, "", old); err != nil {
		t.Fatal(err)
	}
	if got := clientSession(t); got != "foo" {
		t.Fatalf("client session with matching hint = %q, want foo", got)
	}
}

func TestConnectFileOpensEditorInItsDirectory(t *testing.T) {
	connectTestClient(t)
	dir := connectTestDir(t, "docs")
	file := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// The "editor" leaves a marker in the pane's cwd, proving both the
	// directory the session was created in and the command that was typed.
	t.Setenv("EDITOR", "touch first-open")
	if err := connect(file, "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	name := sessionRootedAt(t, dir)
	if got := clientSession(t); got != name {
		t.Fatalf("client session = %q, want %q", got, name)
	}
	waitForFile(t, filepath.Join(dir, "first-open"))
	if n := windowCount(t, name); n != 1 {
		t.Fatalf("new session has %d windows, want 1", n)
	}

	// A second file in the same workspace opens in a new window there.
	t.Setenv("EDITOR", "touch second-open")
	if err := connect(file, "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	waitForFile(t, filepath.Join(dir, "second-open"))
	if n := windowCount(t, name); n != 2 {
		t.Fatalf("session has %d windows after the second file, want 2", n)
	}
	if again := sessionRootedAt(t, dir); again != name {
		t.Fatalf("second file created session %q, want reuse of %q", again, name)
	}
}

func TestConnectWithAgentStartsItInTheWorkspace(t *testing.T) {
	connectTestClient(t)
	dir := connectTestDir(t, "agentwork")

	if err := connect(dir, "", true, "touch agent-first", ""); err != nil {
		t.Fatal(err)
	}
	name := sessionRootedAt(t, dir)
	if got := clientSession(t); got != name {
		t.Fatalf("client session = %q, want %q", got, name)
	}
	waitForFile(t, filepath.Join(dir, "agent-first"))

	// The workspace already has a session: the agent gets its own window.
	if err := connect(name, "", true, "touch agent-second", ""); err != nil {
		t.Fatal(err)
	}
	waitForFile(t, filepath.Join(dir, "agent-second"))
	if n := windowCount(t, name); n != 2 {
		t.Fatalf("session has %d windows after the second agent, want 2", n)
	}
	if again := sessionRootedAt(t, dir); again != name {
		t.Fatalf("second agent created session %q, want reuse of %q", again, name)
	}
}

func TestApplyTemplateBuildsLayoutAndRunsCommands(t *testing.T) {
	connectTestClient(t)
	dir := connectTestDir(t, "tpl")
	if err := tmuxRun("new-session", "-d", "-s", "tpl", "-c", dir); err != nil {
		t.Fatal(err)
	}
	template := TemplateConfig{
		Name: "dev",
		Windows: []TemplateWindow{
			{Name: "edit", Command: "touch first-{session}"},
			{Split: "horizontal", Command: "touch second-{session}"},
		},
		Commands: []string{"touch {path}/command-{session}"},
	}

	applyTemplateOn(template, "tpl", dir, getTmuxServer())

	for _, marker := range []string{"first-tpl", "second-tpl", "command-tpl"} {
		waitForFile(t, filepath.Join(dir, marker))
	}
	panes, err := tmuxRunLines("list-panes", "-t", "=tpl:", "-F", "#{pane_current_path}")
	if err != nil || len(panes) != 2 {
		t.Fatalf("template panes = %v, %v, want 2", panes, err)
	}
	for _, path := range panes {
		if filepath.Clean(path) != dir {
			t.Fatalf("template pane cwd = %q, want %q", path, dir)
		}
	}
	if name, err := tmuxRunOut("display-message", "-p", "-t", "=tpl:", "#{window_name}"); err != nil || name != "edit" {
		t.Fatalf("window name = %q, %v, want edit", name, err)
	}
}

func TestPickPaneOrNewWindowReusesShellPaneInDirectory(t *testing.T) {
	connectTestClient(t)
	dir := connectTestDir(t, "attached")

	// No pane is in dir yet: a window is opened there.
	if err := pickPaneOrNewWindow(dir); err != nil {
		t.Fatal(err)
	}
	panesIn := func() []string {
		t.Helper()
		lines, err := tmuxRunLines("list-panes", "-s", "-t", "=qs-test-root", "-F", "#{pane_id}\t#{pane_current_path}")
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, line := range lines {
			id, path, _ := strings.Cut(line, "\t")
			if filepath.Clean(path) == dir {
				ids = append(ids, id)
			}
		}
		return ids
	}
	opened := panesIn()
	if len(opened) != 1 {
		t.Fatalf("panes in %s = %v, want one new window", dir, opened)
	}
	// The pane's foreground command becomes the shell once it has started.
	deadline := time.Now().Add(5 * time.Second)
	for {
		command, err := tmuxRunOut("display-message", "-p", "-t", opened[0], "#{pane_current_command}")
		if err == nil && command == "bash" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("pane command = %q, %v, want bash", command, err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Move away, then ask again: the existing shell pane is selected.
	if err := tmuxRun("select-window", "-t", "=qs-test-root:0"); err != nil {
		t.Fatal(err)
	}
	if err := pickPaneOrNewWindow(dir); err != nil {
		t.Fatal(err)
	}
	if again := panesIn(); len(again) != 1 {
		t.Fatalf("panes in %s after the second call = %v, want the first one reused", dir, again)
	}
	active, err := tmuxRunOut("display-message", "-p", "-t", "=qs-test-root:", "#{pane_id}")
	if err != nil || active != opened[0] {
		t.Fatalf("active pane = %q, %v, want %s", active, err, opened[0])
	}
}

func TestSwitchOrAttachPaneTargetsExactPane(t *testing.T) {
	connectTestClient(t)
	dir := connectTestDir(t, "panes")
	if err := tmuxRun("new-session", "-d", "-s", "panes", "-c", dir); err != nil {
		t.Fatal(err)
	}
	if err := tmuxRun("split-window", "-d", "-t", "=panes:", "-c", dir); err != nil {
		t.Fatal(err)
	}
	panes, err := tmuxRunLines("list-panes", "-t", "=panes:", "-F", "#{pane_id}")
	if err != nil || len(panes) != 2 {
		t.Fatalf("panes = %v, %v", panes, err)
	}

	target, err := paneSwitchTarget(getTmuxServer(), panes[1])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(target, "."+panes[1]) || !strings.HasPrefix(target, "$") {
		t.Fatalf("pane target = %q, want $session:@window.%s", target, panes[1])
	}
	if err := switchOrAttachPane(target); err != nil {
		t.Fatal(err)
	}
	if got := clientSession(t); got != "panes" {
		t.Fatalf("client session = %q, want panes", got)
	}
	active, err := tmuxRunOut("display-message", "-p", "-t", "=panes:", "#{pane_id}")
	if err != nil || active != panes[1] {
		t.Fatalf("active pane = %q, %v, want %s", active, err, panes[1])
	}

	if target, err := paneSwitchTarget(getTmuxServer(), "%999"); err == nil {
		t.Fatalf("missing pane resolved to %q, want an error", target)
	}
}

func TestListAndKillTmuxSessions(t *testing.T) {
	connectTestClient(t)
	if err := tmuxRun("new-session", "-d", "-s", "doomed"); err != nil {
		t.Fatal(err)
	}
	has := func(name string) bool {
		t.Helper()
		sessions, err := listTmuxSessions()
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range sessions {
			if s == name {
				return true
			}
		}
		return false
	}
	if !has("doomed") || !has("qs-test-root") {
		t.Fatal("listTmuxSessions missed a running session")
	}
	if err := killTmuxSession("doomed"); err != nil {
		t.Fatal(err)
	}
	if has("doomed") {
		t.Fatal("killed session is still listed")
	}
	if !has("qs-test-root") {
		t.Fatal("killing one session removed another")
	}
}

func TestSwitchBranchAndWorktreeBranches(t *testing.T) {
	repo := connectTestDir(t, "repo")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull,
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	tracked := filepath.Join(repo, "file.txt")
	if err := os.WriteFile(tracked, []byte("main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "file.txt")
	git("commit", "-q", "-m", "main")
	git("switch", "-q", "-c", "feature")
	if err := os.WriteFile(tracked, []byte("feature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("commit", "-q", "-am", "feature")
	linked := filepath.Join(filepath.Dir(repo), "linked")
	git("worktree", "add", "-q", "-b", "side", linked)

	branches := worktreeBranches(repo)
	if branches["feature"] != repo || branches["side"] != linked {
		t.Fatalf("worktree branches = %v, want feature at %s and side at %s", branches, repo, linked)
	}
	if _, ok := branches["main"]; ok {
		t.Fatalf("main is not checked out anywhere, got %v", branches)
	}

	if err := switchBranch(repo, "main"); err != nil {
		t.Fatal(err)
	}
	if got := branchOfDir(repo); got != "main" {
		t.Fatalf("branch after switch = %q, want main", got)
	}

	// Local changes that the switch would overwrite make it fail and stay put.
	if err := os.WriteFile(tracked, []byte("local edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := switchBranch(repo, "feature"); err == nil {
		t.Fatal("switch over conflicting local changes succeeded")
	}
	if got := branchOfDir(repo); got != "main" {
		t.Fatalf("branch after refused switch = %q, want main", got)
	}
	if data, err := os.ReadFile(tracked); err != nil || string(data) != "local edit\n" {
		t.Fatalf("local edit after refused switch = %q, %v", data, err)
	}
}
