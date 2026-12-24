package main

import (
	"bytes"
	"os"
	"runtime"
	"strconv"
	"strings"
)

// popupChildPIDs returns the PIDs of running tmux-qs processes that
// are tmux-qs popup children (i.e. have TMUX_QS_POPUP=1 in their
// environment) AND are not the current process. On Linux, when client is
// non-empty, only popup children belonging to that tmux client are returned,
// so one terminal cannot dismiss a picker open in another attached client.
//
// This is used by --toggle to kill the popup child (the TUI process
// spawned inside the tmux display-popup) without also killing the
// parent process that originally opened the popup. Killing the parent
// is harmless but pointless: the parent is already blocked in cmd.Run
// waiting for tmux's display-popup child to exit, and killing it can
// orphan the tmux display-popup machinery under system lag.
//
// On non-Linux platforms (macOS, BSD) we cannot read /proc, so we
// fall back to the conservative behavior of returning all tmux-qs
// PIDs that aren't us. The race window on those platforms is much
// smaller in practice (no fork-bomb-style system lag) so the original
// "kill everything" behavior is acceptable there.
func popupChildPIDs(client string) []int {
	all := allOtherTmuxQsPIDs()
	if runtime.GOOS != "linux" {
		return all
	}
	var children []int
	for _, pid := range all {
		if pidHasEnv(pid, popupEnv+"=1") &&
			(client == "" || pidHasEnv(pid, popupClientEnv+"="+client)) &&
			!popupTerminalDeleted(pid) {
			children = append(children, pid)
		}
	}
	return children
}

// A popup process can outlive its PTY. Linux marks the open slave as
// deleted when tmux closes the master, even if the PTY number is reused.
// Leave redirected input and unknown descriptor types alone.
func popupTerminalDeleted(pid int) bool {
	target, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/fd/0")
	return err == nil && strings.HasPrefix(target, "/dev/pts/") && strings.HasSuffix(target, " (deleted)")
}

// allOtherTmuxQsPIDs returns PIDs of running tmux-qs processes
// except the current one. Refactored out of the original
// otherInstancePIDs so both --toggle and any future code path can
// share the same enumeration.
//
// Returns an empty slice (not nil) on errors so callers can range
// over the result without a nil check.
func allOtherTmuxQsPIDs() []int {
	ourPID := os.Getpid()
	out, err := runLines("pgrep", "-x", "tmux-qs")
	if err != nil {
		return []int{}
	}
	pids := make([]int, 0, len(out))
	for _, line := range out {
		pid, err := strconv.Atoi(strings.TrimSpace(line))
		if err != nil || pid == ourPID {
			continue
		}
		pids = append(pids, pid)
	}
	return pids
}

// pidHasEnv reports whether the process with the given PID has an
// environment variable of the form key=value matching the given
// "key=value" string. Matches on exact byte equality (the env block
// is null-byte separated and the search string must match a single
// entry, so callers must include "=value" themselves).
//
// On Linux, an exited or inaccessible process cannot be identified as
// our popup and must not be signalled by --toggle.
func pidHasEnv(pid int, keyValue string) bool {
	if runtime.GOOS != "linux" {
		return true
	}
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return false
	}
	// The environ file uses NUL bytes as separators (not newlines).
	for entry := range bytes.SplitSeq(data, []byte{0}) {
		if bytes.Equal(entry, []byte(keyValue)) {
			return true
		}
	}
	return false
}
