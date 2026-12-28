package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSubstituteShellPlaceholders(t *testing.T) {
	tests := []struct {
		name, command, session, path, want string
	}{
		{"plain values stay as written", "tmux send-keys -t {session} -c {path}", "work", "/home/u/app", "tmux send-keys -t work -c /home/u/app"},
		{"unquoted value is quoted", "ls {path}", "s", "/a b", "ls '/a b'"},
		{"suffix joins the quoted word", "touch {path}/x-{session}", "s", "/a b", "touch '/a b'/x-s"},
		{"operators cannot run", "echo {path}", "s", "/a; rm -rf $(x)", "echo '/a; rm -rf $(x)'"},
		{"single quote in value", "echo {path}", "s", "/it's", `echo '/it'"'"'s'`},
		{"inside single quotes", "sh -c 'cd {path}'", "s", "/it's a", `sh -c 'cd /it'\''s a'`},
		{"inside double quotes", `cd "{path}/sub"`, "s", "/a \"b\" $c `d` \\e", "cd \"/a \\\"b\\\" \\$c \\`d\\` \\\\e/sub\""},
		{"escaped quote does not open a string", `echo \"{path}`, "s", "/a b", `echo \"'/a b'`},
		{"empty value stays an argument", "tmux new-window -c {path}", "s", "", "tmux new-window -c ''"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := substituteShellPlaceholders(tt.command, tt.session, tt.path); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

// The substituted command line must hand sh the original value as one word,
// whichever quoting context the config used.
func TestSubstituteShellPlaceholdersRoundTripsThroughSh(t *testing.T) {
	value := "/tmp/a b;'c'\"d\" $HOME `id` \\z *"
	for _, command := range []string{
		`printf %s {path}`,
		`printf %s '{path}'`,
		`printf %s "{path}"`,
	} {
		out, err := exec.Command("sh", "-c", substituteShellPlaceholders(command, "s", value)).Output()
		if err != nil {
			t.Fatalf("%s: %v", command, err)
		}
		if string(out) != value {
			t.Errorf("%s: sh saw %q, want %q", command, out, value)
		}
	}
}

func TestResolveUserProgram(t *testing.T) {
	p, err := resolveUserProgram(UserCommandConfig{
		Name: "x",
		Argv: []string{"tool", "--dir={path}", "{session}"},
	}, "my sess", "/a b")
	if err != nil {
		t.Fatal(err)
	}
	want := userProgram{argv: []string{"tool", "--dir=/a b", "my sess"}, cwd: "/a b", open: commandOpenWindow}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("got %+v, want %+v", p, want)
	}

	if _, err := resolveUserProgram(UserCommandConfig{Name: "x", Argv: []string{"tool"}, Open: "tab"}, "s", "/p"); err == nil {
		t.Error("unknown open should be rejected")
	}
	if _, err := resolveUserProgram(UserCommandConfig{Name: "x", Argv: []string{" "}}, "s", "/p"); err == nil {
		t.Error("blank program name should be rejected")
	}

	p, err = resolveUserProgram(UserCommandConfig{Name: "x", Argv: []string{"tool"}, Open: "Popup", Cwd: "{path}/sub"}, "s", "/p")
	if err != nil || p.open != commandOpenPopup || p.cwd != "/p/sub" {
		t.Errorf("got %+v, %v", p, err)
	}
}

func TestUserProgramTmuxArgs(t *testing.T) {
	tests := []struct {
		name string
		p    userProgram
		pane string
		want []string
	}{
		{"window", userProgram{argv: []string{"tool", "a b"}, cwd: "/d", open: commandOpenWindow}, "%1",
			[]string{"new-window", "-c", "/d", "--", "tool", "a b"}},
		{"single argument avoids the shell", userProgram{argv: []string{"/opt/my tool"}, open: commandOpenWindow}, "",
			[]string{"new-window", "--", "env", "/opt/my tool"}},
		{"split targets the caller pane", userProgram{argv: []string{"tool", "x"}, cwd: "/d", open: commandOpenSplit, keep: true}, "%7",
			[]string{"split-window", "-t", "%7", "-c", "/d", "--", "tool", "x", ";", "set-option", "-p", "remain-on-exit", "on"}},
		{"popup closes on exit", userProgram{argv: []string{"tool", "x"}, cwd: "/d", open: commandOpenPopup}, "%7",
			[]string{"display-popup", "-E", "-d", "/d", "--", "tool", "x"}},
		{"kept popup stays open", userProgram{argv: []string{"tool", "x"}, open: commandOpenPopup, keep: true}, "",
			[]string{"display-popup", "--", "tool", "x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := userProgramTmuxArgs(tt.p, tt.pane); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

// writeArgvProbe creates a program, in a directory with a space, that records
// its working directory and arguments one per line.
func writeArgvProbe(t *testing.T, dir string) (prog, out string) {
	t.Helper()
	prog = filepath.Join(dir, "probe tool")
	out = filepath.Join(dir, "out")
	script := "#!/bin/sh\n{ pwd; for a in \"$@\"; do printf '%s\\n' \"$a\"; done; } > " + shellQuote(out+".tmp") +
		" && mv " + shellQuote(out+".tmp") + " " + shellQuote(out) + "\n"
	if err := os.WriteFile(prog, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return prog, out
}

func installUserCommands(t *testing.T, commands ...UserCommandConfig) {
	t.Helper()
	configMu.Lock()
	prev := cachedConfig
	cachedConfig = &cachedConfigEntry{cfg: Config{Commands: commands}}
	configMu.Unlock()
	t.Cleanup(func() {
		configMu.Lock()
		cachedConfig = prev
		configMu.Unlock()
	})
}

func TestExecuteCommand_ArgvRunsWithoutShell(t *testing.T) {
	connectTestClient(t)
	t.Setenv("TMUX", "test")
	t.Setenv(popupEnv, "")
	t.Setenv(popupPaneEnv, "")
	hostile := "a b; touch injected $(touch injected)"

	for _, open := range []string{commandOpenWindow, commandOpenSplit, commandOpenBackground} {
		t.Run(open, func(t *testing.T) {
			dir := connectTestDir(t, "argv dir")
			prog, out := writeArgvProbe(t, dir)
			installUserCommands(t, UserCommandConfig{
				Name: "Probe", Argv: []string{prog, hostile, "{session}"}, Open: open, Cwd: dir, Keep: true,
			})
			if err := executeCommand("Probe"); err != nil {
				t.Fatal(err)
			}
			waitForFile(t, out)
			data, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			want := dir + "\n" + hostile + "\nqs-test-root\n"
			if string(data) != want {
				t.Errorf("program saw %q, want %q", data, want)
			}
			if _, err := os.Stat(filepath.Join(dir, "injected")); err == nil {
				t.Error("an argument was executed as shell code")
			}
		})
	}
}

func TestExecuteCommand_ArgvSingleProgramAndKeep(t *testing.T) {
	connectTestClient(t)
	t.Setenv("TMUX", "test")
	t.Setenv(popupEnv, "")
	t.Setenv(popupPaneEnv, "")
	dir := connectTestDir(t, "single dir")
	prog, out := writeArgvProbe(t, dir)
	installUserCommands(t, UserCommandConfig{Name: "Solo", Argv: []string{prog}, Cwd: dir, Keep: true})

	if err := executeCommand("Solo"); err != nil {
		t.Fatal(err)
	}
	waitForFile(t, out)
	// keep leaves the exited program's pane in place instead of closing it.
	panes, err := tmuxRunLines("list-panes", "-a", "-F", "#{pane_dead}\t#{pane_start_command}")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, line := range panes {
		if strings.Contains(line, "probe tool") {
			found = true
		}
	}
	if !found {
		t.Errorf("no pane kept for the program: %q", panes)
	}
}

func TestUserCommandRunnable(t *testing.T) {
	for _, tt := range []struct {
		c    UserCommandConfig
		want bool
	}{
		{UserCommandConfig{Name: "Shell", Cmd: "true"}, true},
		{UserCommandConfig{Name: "Direct", Argv: []string{"true"}}, true},
		{UserCommandConfig{Name: "Empty"}, false},
		{UserCommandConfig{Argv: []string{"true"}}, false},
	} {
		if got := tt.c.runnable(); got != tt.want {
			t.Errorf("%+v runnable = %v, want %v", tt.c, got, tt.want)
		}
	}
}
