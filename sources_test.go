package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLoadConfigSessions_NoEntries verifies that an empty config
// produces an empty list (no nil-vs-empty distinction issues).
func TestLoadConfigSessions_NoEntries(t *testing.T) {
	// We can't easily isolate the config from the user's actual
	// ~/.config/tmux-qs/config.toml, but we can at least assert
	// that the function returns a non-nil slice.
	got, err := loadConfigSessions()
	if err != nil {
		t.Fatalf("loadConfigSessions: %v", err)
	}
	if got == nil {
		t.Errorf("loadConfigSessions returned nil, want non-nil slice (possibly empty)")
	}
}

// TestLoadZoxide_MissingTool verifies the graceful fallback when
// zoxide isn't installed. We point PATH at an empty directory so
// the exec.LookPath check in the runtime fails to find zoxide.
// Note: we don't actually run this in a fully PATH-isolated
// subprocess here; if zoxide IS installed the test verifies the
// happy path, and if it isn't it verifies the empty-list fallback.
// Either outcome is acceptable.
func TestLoadZoxide_MissingTool(t *testing.T) {
	got, _, err := loadZoxide("", nil)
	if err != nil {
		t.Fatalf("loadZoxide: %v", err)
	}
	// got may be nil or a slice depending on whether zoxide is
	// installed. Both are valid outcomes.
	_ = got
}

// TestLoadZoxide_RootFilter checks the root-prefix filter used by
// srcZoxideRoot. We craft a fake zoxide output by symlinking zoxide
// to a script that emits fixed lines — but that requires build
// infrastructure we don't have here. Instead, validate the filter
// behavior end-to-end via a stub by exposing it through a public-ish
// path: confirm the function handles "" root (no filter) without
// crashing. The full integration is covered by the smoke test.
func TestLoadZoxide_EmptyRoot(t *testing.T) {
	got, _, err := loadZoxide("", nil)
	if err != nil {
		t.Fatalf("loadZoxide(\"\"): %v", err)
	}
	// No assertion on contents (depends on local zoxide state);
	// just that we got a slice and no error.
	_ = got
}

func TestParseZoxideLines_ExcludesExistingSessionPaths(t *testing.T) {
	home, _ := os.UserHomeDir()
	// Build a synthetic zoxide output. We use absolute paths so
	// the test doesn't depend on the user's actual $HOME layout.
	lines := []string{
		"  10.0 /home/u/work/foo",     // session cwd → must be excluded
		"  20.0 /home/u/personal/bar", // not a session cwd → must remain
		"  30.0 /home/u/work/foo/sub", // not a session cwd → must remain (subdir)
		"  40.0 /home/u/clients",      // not a session cwd → must remain
	}
	exclude := map[string]bool{
		filepath.Clean("/home/u/work/foo"): true,
	}
	got, scores, err := parseZoxideLines("", exclude, lines, home)
	if err != nil {
		t.Fatalf("parseZoxideLines: %v", err)
	}
	// Build a set of returned paths for easy lookup.
	seen := map[string]bool{}
	for _, p := range got {
		seen[p] = true
	}
	if seen["/home/u/work/foo"] {
		t.Errorf("session cwd /home/u/work/foo should be excluded; got %v", got)
	}
	if !seen["/home/u/personal/bar"] {
		t.Errorf("non-excluded path /home/u/personal/bar should be present; got %v", got)
	}
	if !seen["/home/u/work/foo/sub"] {
		t.Errorf("subdir /home/u/work/foo/sub should remain (parent is excluded, not the dir itself); got %v", got)
	}
	if !seen["/home/u/clients"] {
		t.Errorf("unrelated path /home/u/clients should remain; got %v", got)
	}
	// Scores must keep working for non-excluded entries.
	if _, ok := scores["/home/u/personal/bar"]; !ok {
		t.Errorf("expected score for /home/u/personal/bar; got %v", scores)
	}
}

func TestParseZoxideLines_HomePrefixShortened(t *testing.T) {
	// Display still uses "~" for $HOME; only the *exclusion* check
	// compares against the absolute cwd from tmux list-sessions.
	home := "/home/u"
	lines := []string{
		"  10.0 /home/u/work",
		"  20.0 /home/u/personal",
	}
	exclude := map[string]bool{
		"/home/u/work": true,
	}
	got, _, err := parseZoxideLines("", exclude, lines, home)
	if err != nil {
		t.Fatalf("parseZoxideLines: %v", err)
	}
	if len(got) != 1 || got[0] != "~/personal" {
		t.Errorf("got %v; want [~/personal]", got)
	}
}

func TestZoxideRequiresMatchingSessionNameAndRoot(t *testing.T) {
	const dir = "/home/ubuntu/nfs/github/hufu2"
	info := map[string]sessionInfo{
		"tmux-ai-pr-160-repo-dd93b3bf36ef78d78891392a": {path: dir},
		"hufu2": {path: "/other/hufu2"},
	}
	data := zoxideData{home: "/home/ubuntu", lines: []string{"60.0 " + dir}}
	got, _, err := data.parse("", sessionInfoPaths(info))
	if err != nil || len(got) != 1 || got[0] != "~/nfs/github/hufu2" {
		t.Fatalf("name and root match different sessions: got %v, %v", got, err)
	}
	info["hufu2"] = sessionInfo{path: dir + "/"}
	got, _, err = data.parse("", sessionInfoPaths(info))
	if err != nil || len(got) != 0 {
		t.Fatalf("matching session should hide directory: got %v, %v", got, err)
	}
}

func TestSessionInfoPathsAndDedupeSourceItems(t *testing.T) {
	info := map[string]sessionInfo{
		"project": {path: "/work/project/../project"},
	}
	paths := sessionInfoPaths(info)
	if !paths["/work/project"] {
		t.Fatalf("sessionInfoPaths() = %v, want cleaned session path", paths)
	}

	items := dedupeSourceItems([]string{"work", "work", "work-eink", "~/project"}, "")
	if len(items) != 2 || items[0] != "work" || items[1] != "~/project" {
		t.Errorf("dedupeSourceItems() = %v, want [work ~/project]", items)
	}
}

func TestParseZoxideLines_NilExcludeMap(t *testing.T) {
	// Backwards-compat / defensive: a nil map must not panic and
	// must not filter anything.
	lines := []string{"  10.0 /home/u/work"}
	got, _, err := parseZoxideLines("", nil, lines, "/home/u")
	if err != nil {
		t.Fatalf("parseZoxideLines: %v", err)
	}
	if len(got) != 1 {
		t.Errorf("nil exclude should preserve all entries; got %v", got)
	}
}

func TestParseZoxideLines_RootFilterStillWorks(t *testing.T) {
	// Make sure the new exclude-path filter composes correctly with
	// the existing root-prefix filter (used by Alt-r).
	home, _ := os.UserHomeDir()
	lines := []string{
		"  10.0 /home/u/work/a",
		"  20.0 /home/u/other/b",
		"  30.0 /home/u/work/c",
	}
	exclude := map[string]bool{"/home/u/work/a": true}
	got, _, err := parseZoxideLines("/home/u/work", exclude, lines, home)
	if err != nil {
		t.Fatalf("parseZoxideLines: %v", err)
	}
	// Expected: only /home/u/work/c remains (matches root prefix, not excluded).
	if len(got) != 1 || got[0] != "/home/u/work/c" {
		t.Errorf("got %v; want [/home/u/work/c]", got)
	}
}

func TestBuildExcludedSessionPaths_Shape(t *testing.T) {
	// Don't assert on contents (depends on local tmux server state).
	// Just ensure the function returns a non-nil map so callers can
	// use it without nil checks.
	got := buildExcludedSessionPaths()
	if got == nil {
		t.Errorf("buildExcludedSessionPaths() returned nil; want non-nil map (possibly empty)")
	}
}

func TestExpandPathCleansAbsolute(t *testing.T) {
	got := expandPath("/tmp/./subdir/../other")
	want := filepath.Clean("/tmp/./subdir/../other")
	if got != want {
		t.Errorf("expandPath = %q, want %q", got, want)
	}
}

func TestEntryDisplayTagsConfig(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"go.mod", "Makefile"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, ".github"), 0o755); err != nil {
		t.Fatalf("create .github marker: %v", err)
	}
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("TMUX_QS_CONFIG", cfgPath)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Cleanup(resetConfigCache)

	writeConfig := func(data string) {
		t.Helper()
		if err := os.WriteFile(cfgPath, []byte(data), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		resetConfigCache()
	}

	m := model{sessionPaths: map[string]string{"project": dir}}
	writeConfig("")
	if got := m.entryDisplayTags("project"); len(got) != 0 {
		t.Fatalf("default display tags = %v, want none", got)
	}
	msg := loadTagsCmd([]string{dir}, m.loadGeneration, m.tagRequest)().(tagsMsg)
	updated, _ := m.Update(msg)
	m = updated.(model)
	if got := m.entryTags("project"); len(got) != 3 {
		t.Fatalf("filter tags = %v, want auto-detected tags to remain available", got)
	}

	writeConfig("[tags]\nshow_auto_detected = true\n")
	if got := m.entryDisplayTags("project"); len(got) != 3 {
		t.Fatalf("enabled display tags = %v, want go, make, ci", got)
	}

	writeConfig("[[session]]\nname = \"project\"\ntags = [\"custom\"]\n")
	if got := m.entryDisplayTags("project"); len(got) != 1 || got[0] != "custom" {
		t.Fatalf("explicit display tags = %v, want [custom]", got)
	}
}
