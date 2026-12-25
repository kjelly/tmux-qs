package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// screenStateMaxAge drops records of panes on servers that no longer run.
const screenStateMaxAge = 7 * 24 * time.Hour

// screenState records since when a pane has shown the same text. It is kept
// on disk so a picker that has just opened knows how long an agent has been
// idle without watching it for the whole idle threshold first. Only a hash
// of the text is stored.
type screenState struct {
	Hash  string    `json:"hash"`
	Since time.Time `json:"since"`
	Seen  time.Time `json:"seen"`
}

func screenStatePath() string { return xdgCachePath("screen-state.json") }

func screenHash(buf string) string {
	sum := sha256.Sum256([]byte(buf))
	return hex.EncodeToString(sum[:16])
}

// screenStateKey is empty when the server cannot identify the pane's process.
func screenStateKey(s paneState) string {
	if s.output.serverIdentity == "" || s.paneID == "" || s.pid <= 0 {
		return ""
	}
	return s.output.serverIdentity + "|" + s.paneID + "|" + strconv.Itoa(s.pid)
}

func loadScreenStates() map[string]screenState {
	states := map[string]screenState{}
	path := screenStatePath()
	if path == "" {
		return states
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return states
	}
	if err := json.Unmarshal(data, &states); err != nil {
		return map[string]screenState{}
	}
	return states
}

func writeScreenStates(states map[string]screenState) error {
	path := screenStatePath()
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(states)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "screen-state-*.json")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// restoreScreenStates backdates panes this process has not captured before
// when their text still matches the record.
func restoreScreenStates(states map[paneKey]paneState, prev map[paneKey]paneCapture, saved map[string]screenState) {
	for k, s := range states {
		if !s.captureValid || s.contentSince.IsZero() || s.previousCapture(prev[k]).captureValid {
			continue
		}
		record, ok := saved[screenStateKey(s)]
		if !ok || record.Since.IsZero() || !record.Since.Before(s.contentSince) || record.Hash != screenHash(s.buf) {
			continue
		}
		s.contentSince = record.Since
		states[k] = s
	}
}

// mergeScreenStates returns saved updated with the panes captured now. It
// drops this server's panes that are gone and records not seen for a week.
func mergeScreenStates(saved map[string]screenState, states map[paneKey]paneState, now time.Time) map[string]screenState {
	out := make(map[string]screenState, len(saved)+len(states))
	servers := map[string]bool{}
	for _, s := range states {
		servers[s.output.serverIdentity] = true
		key := screenStateKey(s)
		if key == "" || !s.captureValid || s.contentSince.IsZero() {
			continue
		}
		out[key] = screenState{Hash: screenHash(s.buf), Since: s.contentSince, Seen: now}
	}
	for key, record := range saved {
		if _, ok := out[key]; ok || now.Sub(record.Seen) > screenStateMaxAge {
			continue
		}
		if server, _, _ := strings.Cut(key, "|"); servers[server] {
			continue
		}
		out[key] = record
	}
	return out
}
