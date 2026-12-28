//go:build linux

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
)

func TestPTYDirectPaneID(t *testing.T) {
	withTestTmuxServer(t)
	binary := buildTestBinary(t)
	if err := tmuxRun("new-session", "-d", "-s", "dest"); err != nil {
		t.Fatal(err)
	}
	window, err := tmuxRunOut("new-window", "-d", "-t", "dest:", "-P", "-F", "#{window_id}")
	if err != nil {
		t.Fatal(err)
	}
	pane, err := tmuxRunOut("split-window", "-d", "-t", window, "-P", "-F", "#{pane_id}")
	if err != nil {
		t.Fatal(err)
	}
	server := "--server=" + getTmuxServer().value
	env := append(isolatedPTYEnv(t), "TMUX_TMPDIR="+os.Getenv("TMUX_TMPDIR"))
	invalid := exec.Command(binary, server, "%2789")
	invalid.Env = env
	if output, err := invalid.CombinedOutput(); err == nil || !strings.Contains(string(output), "pane %2789 not found") {
		t.Fatalf("missing pane returned %v with output %q", err, output)
	}
	if err := tmuxRun("has-session", "-t", "=%2789"); err == nil {
		t.Fatal("missing pane created a session")
	}

	proc := startPTY(t, binary, env, 30, 100, server, pane)
	format := "#{client_pid}\t#{client_name}\t#{session_name}\t#{window_id}\t#{pane_id}"
	suffix := "\tdest\t" + window + "\t" + pane
	prefix := fmt.Sprintf("%d\t", proc.cmd.Process.Pid)
	var client string
	deadline := time.Now().Add(5 * time.Second)
	for client == "" && time.Now().Before(deadline) {
		lines, _ := tmuxRunLines("list-clients", "-F", format)
		for _, line := range lines {
			if strings.HasPrefix(line, prefix) && strings.HasSuffix(line, suffix) {
				client = strings.TrimSuffix(strings.TrimPrefix(line, prefix), suffix)
			}
		}
		if client == "" {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if client == "" {
		t.Fatalf("CLI did not attach to %s/%s\n%s", window, pane, sanitizeTranscript(proc.output.String()))
	}

	if err := tmuxRun("switch-client", "-c", client, "-t", "qs-test-root"); err != nil {
		t.Fatal(err)
	}
	if err := tmuxRun("select-window", "-t", "dest:0"); err != nil {
		t.Fatal(err)
	}
	switchPane := exec.Command(binary, pane)
	switchPane.Env = append(env, "TMUX="+os.Getenv("TMUX"), "TMUX_QS_CLIENT="+client)
	if output, err := switchPane.CombinedOutput(); err != nil {
		t.Fatalf("switch pane: %v\n%s", err, output)
	}
	lines, err := tmuxRunLines("list-clients", "-F", format)
	if err != nil || !slices.Contains(lines, prefix+client+suffix) {
		t.Fatalf("CLI did not switch to %s/%s: clients=%q, err=%v", window, pane, lines, err)
	}
}

func TestPTYStartupCachedSession(t *testing.T) {
	binary := buildTestBinary(t)
	for _, tc := range []struct {
		name       string
		session    string
		closed     bool
		lastWindow bool
		prefix     bool
	}{
		{name: "closed session", session: "closed", closed: true},
		{name: "last window closes server", session: "closed", closed: true, lastWindow: true},
		{name: "closed name matches live prefix", session: "closed", closed: true, prefix: true},
		{name: "detached session", session: "work"},
		{name: "detached eink session without base", session: "work-eink"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withTestTmuxServer(t)
			if err := tmuxRun("new-session", "-d", "-s", tc.session); err != nil {
				t.Fatal(err)
			}
			if tc.prefix {
				if err := tmuxRun("new-session", "-d", "-s", tc.session+"-extra"); err != nil {
					t.Fatal(err)
				}
			}
			if tc.lastWindow {
				if err := tmuxRun("kill-session", "-t", "=qs-test-root"); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.MkdirAll(filepath.Dir(xdgCachePath(lastSessionFile)), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(xdgCachePath(lastSessionFile), []byte(tc.session), 0644); err != nil {
				t.Fatal(err)
			}
			if tc.closed {
				if err := tmuxRun("kill-window", "-t", "="+tc.session+":"); err != nil {
					t.Fatal(err)
				}
			}

			// A plain invocation has no server flag. Route its tmux executable
			// to the private server while retaining the real startup path.
			tmuxBin, err := exec.LookPath("tmux")
			if err != nil {
				t.Fatal(err)
			}
			binDir := t.TempDir()
			wrapper := "#!/bin/sh\nexec " + shellQuote(tmuxBin) + " -L " + shellQuote(getTmuxServer().value) + " \"$@\"\n"
			if err := os.WriteFile(filepath.Join(binDir, "tmux"), []byte(wrapper), 0755); err != nil {
				t.Fatal(err)
			}
			env := append(isolatedPTYEnv(t),
				"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
				"TMPDIR="+os.Getenv("TMPDIR"),
				"TMUX_TMPDIR="+os.Getenv("TMUX_TMPDIR"),
				"XDG_CACHE_HOME="+os.Getenv("XDG_CACHE_HOME"))
			proc := startPTY(t, binary, env, 30, 100)
			if tc.closed {
				waitForPTYOutput(t, proc, 10*time.Second, func(s string) bool {
					return containsVisible(s, "[Sessions]")
				})
				if err := tmuxRun("has-session", "-t", "="+tc.session); err == nil {
					t.Fatal("startup recreated the closed session")
				}
				writePTY(t, proc, "\x03")
			} else {
				want := fmt.Sprintf("%d\t%s", proc.cmd.Process.Pid, tc.session)
				deadline := time.Now().Add(10 * time.Second)
				for {
					clients, err := tmuxRunLines("list-clients", "-F", "#{client_pid}\t#{client_session}")
					if err == nil && slices.Contains(clients, want) {
						break
					}
					if time.Now().After(deadline) {
						t.Fatalf("startup did not attach to %q: clients=%q, err=%v\n%s", tc.session, clients, err, sanitizeTranscript(proc.output.String()))
					}
					time.Sleep(10 * time.Millisecond)
				}
				if err := tmuxRun("detach-client", "-s", "="+tc.session); err != nil {
					t.Fatal(err)
				}
			}
			state, err := waitProcess(proc.cmd, 5*time.Second)
			if err != nil || state == nil || !state.Success() {
				t.Fatalf("startup process did not exit cleanly: state=%v, err=%v\n%s", state, err, sanitizeTranscript(proc.output.String()))
			}
		})
	}
}

func TestPTYLastWithoutTargetOpensPicker(t *testing.T) {
	withTestTmuxServer(t)
	binary := buildTestBinary(t)
	cmd := "TMUX_QS_CLIENT=#{q:client_name} exec " + shellQuote(binary) + " --last"
	if err := tmuxRun("bind-key", "-n", "C-q", "run-shell", "-b", cmd); err != nil {
		t.Fatal(err)
	}
	if err := tmuxRun("set-option", "status-left", "ready"); err != nil {
		t.Fatal(err)
	}
	env := append(isolatedPTYEnv(t), "TMUX_TMPDIR="+os.Getenv("TMUX_TMPDIR"))
	proc := startPTY(t, "tmux", env, 35, 120, "-L", getTmuxServer().value, "attach", "-t", "qs-test-root")
	waitForPTYOutput(t, proc, 5*time.Second, func(s string) bool {
		return containsVisible(s, "ready")
	})
	writePTY(t, proc, "\x11")
	out := waitForPTYOutput(t, proc, 10*time.Second, func(s string) bool {
		return containsVisible(s, "[Sessions]") || containsVisible(s, "returned 1")
	})
	if !containsVisible(out, "[Sessions]") {
		t.Fatal("Ctrl-q returned 1 instead of opening the session picker")
	}
	writePTY(t, proc, "\x1b")
}
