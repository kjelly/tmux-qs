package main

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

// redrawingPane is an agent that writes to its pane every tick, the way an
// idle Codex or agy redraws its screen. text is what capture-pane reads.
type redrawingPane struct {
	fields []string
	text   string
}

func (p *redrawingPane) tick(t *testing.T, opts WatchingConfig, prev map[paneKey]paneCapture, now time.Time, saved map[string]screenState) (paneState, map[paneKey]paneCapture, waitingInfo) {
	t.Helper()
	generation, _ := strconv.Atoi(p.fields[18])
	p.fields[17], p.fields[18] = strconv.FormatInt(now.Unix(), 10), strconv.Itoa(generation+1)
	server := tmuxServerSpec{flag: "-L", value: "redraw"}
	runner := fakeCapabilityRunner{
		linesFunc: func(tmuxServerSpec, ...string) ([]string, error) {
			return []string{strings.Join(p.fields, "\t")}, nil
		},
		outFunc: func(tmuxServerSpec, ...string) (string, error) { return p.text, nil },
	}
	states, _, err := collectPanesWithRunner(server, opts, prev, now, TmuxCapabilities{NativeOutputState: true}, runner)
	if err != nil {
		t.Fatal(err)
	}
	restoreScreenStates(states, prev, saved)
	key := paneKey{session: "work", window: "@1"}
	prevText := map[paneKey]string{}
	for k, pc := range prev {
		prevText[k] = pc.buf
	}
	info := aggregateWaiting(states, paneKey{}, opts, nil, prevText, nil, now)
	return states[key], map[paneKey]paneCapture{key: states[key].captureSnapshot()}, info
}

func TestRedrawnUnchangedScreenCountsAsIdle(t *testing.T) {
	start := time.Unix(1700000100, 0)
	pane := &redrawingPane{fields: outputPaneFields(start), text: "› Ask Codex to do anything"}
	opts := WatchingConfig{Commands: []string{"codex"}, Idle: 30 * time.Second}

	var prev map[paneKey]paneCapture
	var info waitingInfo
	for elapsed := time.Duration(0); elapsed <= 25*time.Second; elapsed += 5 * time.Second {
		_, prev, info = pane.tick(t, opts, prev, start.Add(elapsed), nil)
		if len(info.panes) != 0 {
			t.Fatalf("waiting after %s of an unchanged screen: %+v", elapsed, info.panes)
		}
	}
	s, prev, info := pane.tick(t, opts, prev, start.Add(30*time.Second), nil)
	if len(info.panes) != 1 || info.panes[0].ttyIdle != 30*time.Second {
		t.Fatalf("unchanged screen for 30s: panes=%+v", info.panes)
	}
	if got := s.outputIdle(start.Add(30 * time.Second)); got != 0 {
		t.Fatalf("fixture must keep writing; output idle = %s", got)
	}

	pane.text = "• Working (3s • esc to interrupt)"
	_, prev, info = pane.tick(t, opts, prev, start.Add(35*time.Second), nil)
	if len(info.panes) != 0 {
		t.Fatalf("changed screen still waiting: %+v", info.panes)
	}
	pane.text = "• Working (33s • esc to interrupt)"
	if _, _, info = pane.tick(t, opts, prev, start.Add(65*time.Second), nil); len(info.panes) != 0 {
		t.Fatalf("screen that changes between ticks reported waiting: %+v", info.panes)
	}
}

func TestScreenStateSurvivesPickerRestart(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	start := time.Unix(1700000100, 0)
	pane := &redrawingPane{fields: outputPaneFields(start), text: "idle prompt"}
	opts := WatchingConfig{Commands: []string{"codex"}, Idle: 30 * time.Second}

	s, _, info := pane.tick(t, opts, nil, start, loadScreenStates())
	if len(info.panes) != 0 {
		t.Fatalf("first sight reported waiting: %+v", info.panes)
	}
	if err := writeScreenStates(mergeScreenStates(nil, map[paneKey]paneState{s.key: s}, start)); err != nil {
		t.Fatal(err)
	}

	// A new picker has no previous captures, only the saved record.
	later := start.Add(2 * time.Minute)
	if _, _, info = pane.tick(t, opts, nil, later, loadScreenStates()); len(info.panes) != 1 || info.panes[0].ttyIdle != 2*time.Minute {
		t.Fatalf("restart with the same screen: panes=%+v", info.panes)
	}
	pane.text = "new answer"
	if _, _, info = pane.tick(t, opts, nil, later, loadScreenStates()); len(info.panes) != 0 {
		t.Fatalf("restart with a changed screen reported waiting: %+v", info.panes)
	}
	// A restarted program in the same pane is a different process.
	pane.text, pane.fields[5] = "idle prompt", "202"
	if _, _, info = pane.tick(t, opts, nil, later, loadScreenStates()); len(info.panes) != 0 {
		t.Fatalf("record applied to another process: %+v", info.panes)
	}
}

func TestMergeScreenStatesDropsGonePanesAndOldServers(t *testing.T) {
	now := time.Unix(1700000100, 0)
	live := paneState{paneID: "%1", pid: 101, buf: "x", captureValid: true, contentSince: now.Add(-time.Minute)}
	live.output.serverIdentity = "500:1"
	saved := map[string]screenState{
		"500:1|%9|9": {Hash: "gone", Since: now, Seen: now},
		"600:1|%1|1": {Hash: "other", Since: now, Seen: now},
		"700:1|%1|1": {Hash: "old", Since: now, Seen: now.Add(-8 * 24 * time.Hour)},
	}
	got := mergeScreenStates(saved, map[paneKey]paneState{{session: "work"}: live}, now)
	if len(got) != 2 || got["500:1|%1|101"].Hash != screenHash("x") || got["600:1|%1|1"].Hash != "other" {
		t.Fatalf("merged = %+v", got)
	}
}
