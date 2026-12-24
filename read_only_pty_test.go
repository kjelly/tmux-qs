//go:build linux

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPTYReadOnlySession(t *testing.T) {
	binary := buildTestBinary(t)
	tmuxBin, err := exec.LookPath("tmux")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"popup", "inline", "floating", "standalone"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			withTestTmuxServer(t)
			const target = "monitor-session"
			const feed = "LIVE-READ-ONLY-FEED"
			const blocked = "INPUT-MUST-STAY-OUT"
			if err := tmuxRun("new-session", "-d", "-s", target, "/bin/cat"); err != nil {
				t.Fatal(err)
			}
			env := append(isolatedPTYEnv(t), "TMUX_TMPDIR="+os.Getenv("TMUX_TMPDIR"))
			server := getTmuxServer().value
			writer := startPTY(t, tmuxBin, env, 25, 80, "-L", server, "attach-session", "-t", target)
			waitForPTYOutput(t, writer, 5*time.Second, func(s string) bool { return strings.Contains(s, "[monitor-s") })
			const windowSize = "#{window_width}x#{window_height}"
			size, err := tmuxRunOut("display-message", "-p", "-t", target, windowSize)
			if err != nil {
				t.Fatal(err)
			}
			var proc *ptyProcess
			if mode == "standalone" {
				proc = startPTY(t, binary, env, 30, 100, "--no-popup", "--server="+server)
			} else {
				const ready = "ORIGINAL-WORKSPACE-READY"
				if err := tmuxRun("respawn-pane", "-k", "-t", "qs-test-root", "/bin/sh", "-c", "printf '%s\\n' "+ready+"; exec /bin/sh -i"); err != nil {
					t.Fatal(err)
				}
				if mode == "floating" {
					requireTmux38Capability(t, getTmuxCapabilities(getTmuxServer()).FloatingModal, "modal floating panes")
					cfg := filepath.Join(t.TempDir(), "config.toml")
					if err := os.WriteFile(cfg, []byte("[ui]\nbackend = \"floating\"\nfloating_modal = true\n"), 0600); err != nil {
						t.Fatal(err)
					}
					if err := tmuxRun("set-environment", "-g", "TMUX_QS_CONFIG", cfg); err != nil {
						t.Fatal(err)
					}
				}
				if mode != "inline" {
					launch := shellQuote(binary) + " --popup=center,100%,100%"
					if err := tmuxRun("bind-key", "-n", "F6", "run-shell", "-b", launch); err != nil {
						t.Fatal(err)
					}
				}
				proc = startPTY(t, tmuxBin, env, 30, 100, "-L", server, "attach-session", "-t", "qs-test-root")
				waitForPTYOutput(t, proc, 5*time.Second, func(s string) bool { return strings.Contains(s, ready) })
				if mode != "inline" {
					writePTY(t, proc, "\x1b[17~") // F6 through the outer tmux client.
				} else {
					writePTY(t, proc, shellQuote(binary)+" --no-popup\r")
				}
			}
			waitForPTYOutput(t, proc, 5*time.Second, func(s string) bool {
				return strings.Contains(s, "Read-only")
			})
			writePTY(t, proc, "\x14") // Ctrl-t lists existing sessions even when attached.
			waitForPTYOutput(t, proc, 5*time.Second, func(s string) bool { return strings.Contains(s, target+":") })
			writePTY(t, proc, target+"\x1bl")
			const clientFormat = "#{session_name}\t#{client_flags}"
			waitForReadOnlyTestClients(t, clientFormat, func(clients []string) bool {
				viewer, original := false, false
				for _, client := range clients {
					session, flags, _ := strings.Cut(client, "\t")
					if session == target {
						viewer = viewer || strings.Contains(flags, "read-only") && strings.Contains(flags, "ignore-size")
					}
					if session == "qs-test-root" {
						original = !strings.Contains(flags, "read-only")
					}
				}
				return viewer && original == (mode != "standalone")
			})
			if got, err := tmuxRunOut("display-message", "-p", "-t", target, windowSize); err != nil || got != size {
				t.Fatalf("window size = %q, %v, want %q", got, err, size)
			}
			writePTY(t, writer, feed+"\r")
			waitForPTYOutput(t, proc, 5*time.Second, func(s string) bool { return strings.Contains(s, feed) })

			writePTY(t, proc, blocked+"\r")
			if mode == "standalone" {
				writePTY(t, proc, "\x02d")
				if _, err := waitProcess(proc.cmd, 5*time.Second); err != nil {
					t.Fatalf("detach did not return to terminal: %v", err)
				}
			} else {
				writePTY(t, proc, "\x1b")
				waitForReadOnlyTestClients(t, clientFormat, func(clients []string) bool {
					if len(clients) != 2 || strings.Contains(strings.Join(clients, "\n"), "read-only") {
						return false
					}
					// The floating picker exits after its popup child closes.
					modal, err := tmuxRunOut("display-message", "-p", "-t", "qs-test-root", "#{pane_modal_flag}")
					return err == nil && modal == "0"
				})
				writePTY(t, proc, "printf 'BACK-%s\\n' 'IN-WORKSPACE'\r")
				waitForPTYOutput(t, proc, 5*time.Second, func(s string) bool { return strings.Contains(s, "BACK-IN-WORKSPACE") })
			}
			screen, err := tmuxRunOut("capture-pane", "-p", "-t", target)
			if err != nil || strings.Contains(screen, blocked) {
				t.Fatalf("target pane after typing in read-only viewer: %q, %v", screen, err)
			}
		})
	}
}

func waitForReadOnlyTestClients(t *testing.T, format string, ready func([]string) bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var clients []string
	var err error
	for time.Now().Before(deadline) {
		clients, err = tmuxRunLines("list-clients", "-F", format)
		if err == nil && ready(clients) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for clients: %q, %v", clients, err)
}
