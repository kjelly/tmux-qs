package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// Keep a popup child alive after tmux closes the master end of its terminal.
func TestPopupChildIgnoresDisconnectedTerminal(t *testing.T) {
	master, path := openPTY(t)
	defer func() { _ = master.Close() }()
	slave, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = slave.Close() }()

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	client := t.TempDir()
	binary := filepath.Join(client, "tmux-qs")
	if err := os.Symlink(executable, binary); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), binary, "-test.run=^TestPopupChildHelper$")
	cmd.Env = []string{"TMUX_QS_TEST_CHILD=1", popupEnv + "=1", popupClientEnv + "=" + client}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	pid := cmd.Process.Pid
	if !slices.Contains(popupChildPIDs(client), pid) {
		t.Fatal("live popup was ignored")
	}
	if slices.Contains(popupChildPIDs(client+"-other"), pid) {
		t.Error("popup matched a different client")
	}
	if err := master.Close(); err != nil {
		t.Fatal(err)
	}
	if !pidHasEnv(pid, popupEnv+"=1") {
		t.Fatal("expected the popup process to survive terminal closure")
	}
	for _, scope := range []string{client, ""} {
		if slices.Contains(popupChildPIDs(scope), pid) {
			t.Errorf("disconnected popup still blocks client %q", scope)
		}
	}
}

func TestPopupChildHelper(t *testing.T) {
	if os.Getenv("TMUX_QS_TEST_CHILD") == "1" {
		time.Sleep(30 * time.Second)
	}
}
