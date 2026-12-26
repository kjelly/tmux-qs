package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

// NamingConfig controls how new tmux session names are derived from
// the target directory. See deriveSessionName for the per-strategy
// behavior.
type NamingConfig struct {
	// Strategy picks the collision-resolution rule. One of:
	//   "parent-basename" (default): prefix with parent dir
	//   "suffix":                    legacy "-1", "-2" suffix
	//   "hash6":                     append a 6-char path hash
	Strategy string `toml:"strategy"`

	// ShowPathWhenDuplicate enables short path labels: on session rows
	// whose name differs from the directory name, and on Panes rows for
	// distinct directories with the same basename. Default true.
	ShowPathWhenDuplicate *bool `toml:"show_path_when_duplicate"`
}

// defaultNamingStrategy is the out-of-the-box collision strategy.
// "parent-basename" keeps names short and recognizable for the common
// case (e.g. ~/work/foo, ~/personal/foo → "work-foo") and only kicks
// in when the basename alone would collide.
const defaultNamingStrategy = "parent-basename"

var defaultShowPathWhenDuplicate = true

// deriveSessionName returns a tmux session name for the given path.
// It takes the existing session names so it can pick a non-colliding
// name, and the strategy from cfg.Naming.Strategy.
//
// Strategies:
//
//   - "parent-basename" (default): if filepath.Base(path) is unique,
//     return it. Otherwise prefix with the immediate parent dir,
//     joining with "-" (e.g. "work-foo"). If that still collides,
//     fall through to the numeric suffix below. If the path has no
//     usable parent (e.g. "/foo"), the numeric suffix is the first
//     fallback.
//   - "suffix": on collision, append "-1", "-2", ...
//   - "hash6": on collision, append "-<6-char sha256 prefix>"
//
// The returned name is always sanitizeSessionName'd.
func deriveSessionName(path string, existing map[string]bool, strategy string) string {
	if path == "" {
		return ""
	}
	if strategy == "" {
		strategy = defaultNamingStrategy
	}
	base := filepath.Base(path)
	candidate := base
	if !existing[candidate] {
		return sanitizeSessionName(candidate)
	}

	// Build collision-resolved candidates in order of preference.
	var candidates []string
	switch strategy {
	case "suffix":
		// legacy: skip — handled by numeric fallback below
	case "hash6":
		sum := sha256.Sum256([]byte(path))
		candidates = []string{base + "-" + hex.EncodeToString(sum[:])[:6]}
	default:
		// "parent-basename" (and unknown values): prefix the basename
		// with the immediate parent directory. If that still collides
		// (rare — only happens when the user already has a session
		// called "<parent>-<basename>"), fall through to the numeric
		// suffix below.
		parent := filepath.Base(filepath.Dir(path))
		if parent != "" && parent != "." && parent != "/" {
			candidates = []string{parent + "-" + base}
		}
	}

	// Try collected candidates first.
	for _, c := range candidates {
		if !existing[c] {
			return sanitizeSessionName(c)
		}
	}

	// Final fallback: numeric suffix.
	for i := 1; i < 10000; i++ {
		c := base + "-" + itoa(i)
		if !existing[c] {
			return sanitizeSessionName(c)
		}
	}
	return sanitizeSessionName(base + "-overflow")
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var buf [20]byte
	n := len(buf)
	for i > 0 {
		n--
		buf[n] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		n--
		buf[n] = '-'
	}
	return string(buf[n:])
}

// findDuplicateBasenames flags names shared by distinct workspace roots.
// Several sessions in one directory only need a single path for comparison.
func findDuplicateBasenames(info map[string]sessionInfo) map[string]bool {
	first := make(map[string]string)
	duplicates := make(map[string]bool)
	for _, si := range info {
		if si.path == "" {
			continue
		}
		path := filepath.Clean(si.path)
		base := filepath.Base(path)
		if previous, ok := first[base]; !ok {
			first[base] = path
		} else if previous != path {
			duplicates[base] = true
		}
	}
	return duplicates
}

// sessionPathLabel is the parent/directory label of a session row. It is
// shown whenever the session name does not already name its directory, so
// a session such as "ai-issue-344-foo" in ~/src/foo reads "src/foo". A name
// derived from the directory (tmux-safe form included) needs no label.
func sessionPathLabel(session, path string) string {
	if path == "" {
		return ""
	}
	path = filepath.Clean(path)
	base := filepath.Base(path)
	if session == base || session == sanitizeSessionName(base) {
		return ""
	}
	return shortDisambiguator(path)
}

// paneDuplicateBasenames is findDuplicateBasenames for Panes rows
// (display \t session \t paneID \t cwd): directory names used by more than
// one distinct pane directory.
func paneDuplicateBasenames(items []string) map[string]bool {
	info := make(map[string]sessionInfo, len(items))
	for _, item := range items {
		if f := strings.Split(item, "\t"); len(f) >= 4 {
			info[f[3]] = sessionInfo{path: f[3]}
		}
	}
	return findDuplicateBasenames(info)
}

// panePathLabel is the path label of a Panes row. Unlike session rows, the
// parent/directory label appears only when another directory in the list has
// the same name and the session name does not already match it; pane
// directories vary too much to label every row.
func panePathLabel(item string, duplicates map[string]bool) string {
	f := strings.Split(item, "\t")
	if len(f) < 4 || f[3] == "" {
		return ""
	}
	path := filepath.Clean(f[3])
	base := filepath.Base(path)
	if f[1] == base || !duplicates[base] {
		return ""
	}
	return shortDisambiguator(path)
}

// entryDisplayName strips any "\t<path>" hint suffix from an entry
// string. In the current picker the hint lives in a separate map
// (model.entryHintPath) instead of being concatenated onto the
// entry, but this helper is still useful as a public utility and
// mirrors the same tab convention used by srcPanes.
func entryDisplayName(entry string) string {
	if i := strings.IndexByte(entry, '\t'); i >= 0 {
		return entry[:i]
	}
	return entry
}

// splitEntryWithPath splits a "displayName\thintPath" picker entry,
// returning (name, hintPath). hintPath is "" when no hint is
// present. As with entryDisplayName, production paths now use
// model.entryHintPath; this helper remains as a public utility
// for callers that prefer the tab-suffix convention.
func splitEntryWithPath(entry string) (name, hintPath string) {
	if i := strings.IndexByte(entry, '\t'); i >= 0 {
		return entry[:i], entry[i+1:]
	}
	return entry, ""
}

func showPathWhenDuplicate(cfg Config) bool {
	if cfg.Naming.ShowPathWhenDuplicate == nil {
		return defaultShowPathWhenDuplicate
	}
	return *cfg.Naming.ShowPathWhenDuplicate
}

// shortDisambiguator shows the parent and basename of a workspace root.
func shortDisambiguator(path string) string {
	home, err := os.UserHomeDir()
	if err == nil && home != "" && strings.HasPrefix(path, home) {
		path = "~" + strings.TrimPrefix(path, home)
	}
	dir := filepath.Dir(path)
	if dir == "" || dir == "." || dir == "/" {
		return path
	}
	parent := filepath.Base(dir)
	if parent == "" || parent == "." || parent == "/" {
		return path
	}
	return parent + "/" + filepath.Base(path)
}
