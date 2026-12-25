package main

import (
	"slices"
	"testing"
)

// TestCompositeEntryText_AllModeIncludesBranch is the central
// invariant for the new branch-fuzzy feature: in srcAll /
// srcDefault, compositeEntryText appends "  " + branch so the
// fuzzy engine can match against either segment.
func TestCompositeEntryText_AllModeIncludesBranch(t *testing.T) {
	m := newModel()
	m.src = srcAll
	m.items = []string{"~/github/proj-a", "~/github/proj-b"}
	m.annots = map[string]string{
		"~/github/proj-a": "main",
		"~/github/proj-b": "feature-x",
	}

	if got, want := m.compositeEntryText(0), "~/github/proj-a  main"; got != want {
		t.Errorf("compositeEntryText(0) = %q, want %q", got, want)
	}
	if got, want := m.compositeEntryText(1), "~/github/proj-b  feature-x"; got != want {
		t.Errorf("compositeEntryText(1) = %q, want %q", got, want)
	}
}

// TestCompositeEntryText_OtherSourcesIgnoreBranch verifies the
// src-gating: only srcAll / srcDefault extend the text with
// branch. srcPanes / srcConfigs / srcZoxide / srcFind / etc.
// must NOT have branch data mixed into their fuzzy text.
func TestCompositeEntryText_OtherSourcesIgnoreBranch(t *testing.T) {
	cases := []sourceKind{
		srcPanes, srcConfigs, srcZoxide, srcFind,
		srcWaiting, srcFiles, srcPanes, srcWindows,
		srcSSH, srcCleanup, srcCommands,
	}
	for _, src := range cases {
		m := newModel()
		m.src = src
		m.items = []string{"some-entry"}
		m.annots = map[string]string{"some-entry": "main"}
		if got := m.compositeEntryText(0); got != "some-entry" {
			t.Errorf("src=%v: compositeEntryText = %q, want raw item only", src, got)
		}
	}
}

// TestCompositeEntryText_EmptyBranchFallsBackToItem: when
// m.annots has no entry for the item, compositeEntryText must
// return the item unchanged (not "item  "). This matches the
// "annotMsg hasn't arrived yet" / "not a git repo" cases.
func TestCompositeEntryText_EmptyBranchFallsBackToItem(t *testing.T) {
	m := newModel()
	m.src = srcDefault
	m.items = []string{"~/not-a-repo", "~/another"}
	m.annots = map[string]string{} // empty — annotMsg not yet populated

	for i, want := range m.items {
		if got := m.compositeEntryText(i); got != want {
			t.Errorf("compositeEntryText(%d) = %q, want %q", i, got, want)
		}
	}
}

// TestCompositeEntryText_ExplicitEmptyBranchString: if the
// annots map HAS the entry but with an empty string, the
// fallback still kicks in. (resolveBranches skips empty
// branches, but defensive coding here protects against future
// callers that might insert them.)
func TestCompositeEntryText_ExplicitEmptyBranchString(t *testing.T) {
	m := newModel()
	m.src = srcDefault
	m.items = []string{"~/x"}
	m.annots = map[string]string{"~/x": ""}
	if got := m.compositeEntryText(0); got != "~/x" {
		t.Errorf("empty branch should fall back, got %q", got)
	}
}

// TestSplitCompositeMatches: the indices produced by the fuzzy engine span
// both segments of the composite. Each must land in its own segment, and the
// two-space separator belongs to neither.
func TestSplitCompositeMatches(t *testing.T) {
	const n = len("my-project")
	item, branch := splitCompositeMatches(n, []int{0, n - 1, n, n + 1, n + 2, n + 3})
	if !slices.Equal(item, []int{0, n - 1}) || !slices.Equal(branch, []int{0, 1}) {
		t.Fatalf("split = %v / %v", item, branch)
	}
	if item, branch = splitCompositeMatches(n, nil); item != nil || branch != nil {
		t.Fatalf("no matches split = %v / %v", item, branch)
	}
}

// TestRefilterFuzzyMatchesBranch_SrcAll is the end-to-end
// "what the user sees" test: in srcAll mode with annotMsg
// populating m.annots, typing "main" finds every entry whose
// branch is "main", even when the entry text doesn't contain
// "main" at all.
func TestRefilterFuzzyMatchesBranch_SrcAll(t *testing.T) {
	m := newModel()
	m.src = srcAll
	m.items = []string{"~/github/proj-a", "~/github/proj-b", "~/github/proj-c"}
	m.annots = map[string]string{
		"~/github/proj-a": "main",
		"~/github/proj-b": "feature-x",
		"~/github/proj-c": "main",
	}
	m.input.SetValue("main")
	m.refilter()

	// proj-a and proj-c should be in filtered (both have
	// branch=main). proj-b should NOT be in filtered
	// (branch=feature-x doesn't match "main").
	wantIn := map[string]bool{
		"~/github/proj-a": true,
		"~/github/proj-b": false,
		"~/github/proj-c": true,
	}
	for name, want := range wantIn {
		got := false
		for _, idx := range m.filtered {
			if m.items[idx] == name {
				got = true
				break
			}
		}
		if got != want {
			t.Errorf("item %q: in filtered = %v, want %v", name, got, want)
		}
	}
}

// TestRefilterFuzzyMatchesBranch_SrcDefault: srcDefault is an
// alias for srcAll in loadSource, but it's a different enum
// value, so we exercise it explicitly. The composite branch
// feature must work for both.
func TestRefilterFuzzyMatchesBranch_SrcDefault(t *testing.T) {
	m := newModel()
	m.src = srcDefault
	m.items = []string{"~/a", "~/b"}
	m.annots = map[string]string{
		"~/a": "develop",
		"~/b": "main",
	}
	m.input.SetValue("main")
	m.refilter()

	found := false
	for _, idx := range m.filtered {
		if m.items[idx] == "~/b" {
			found = true
		}
		if m.items[idx] == "~/a" {
			t.Errorf("~/a (branch=develop) should not match query 'main'")
		}
	}
	if !found {
		t.Errorf("expected ~/b in filtered, got %v", m.filtered)
	}
}

// TestRefilterIgnoresBranch_NonAllSources: in srcPanes (and
// other non-all sources), the user's branch annotations must
// NOT be mixed into the fuzzy text. This protects against a
// regression where compositeEntryText accidentally extends
// the text for sources that don't carry branch info.
func TestRefilterIgnoresBranch_NonAllSources(t *testing.T) {
	m := newModel()
	m.src = srcPanes
	m.items = []string{"alpha:1.0 [nu] ~/work 「nu」\twork\t%0"}
	// Even if m.annots has a "main" entry, srcPanes should
	// ignore it.
	m.annots = map[string]string{
		"alpha:1.0 [nu] ~/work 「nu」\twork\t%0": "main",
	}
	// Query "main" — should NOT match because srcPanes's
	// compositeEntryText returns just the item (the part
	// before \t), and "main" isn't a subsequence of
	// "alpha:1.0 [nu] ~/work 「nu」".
	m.input.SetValue("main")
	m.refilter()
	if len(m.filtered) > 0 {
		t.Errorf("srcPanes should not match against m.annots; filtered = %v", m.filtered)
	}
}

// TestCompositeEntryTextMemo_CachesResult: the memo wrapper
// must return the same string for repeated calls with the same
// index. This is exercised in the refilter hot path which
// calls et(i) twice per entry (once for the parallel path's
// fall-through is not used; once for the sequential path).
func TestCompositeEntryTextMemo_CachesResult(t *testing.T) {
	m := newModel()
	m.src = srcAll
	m.items = []string{"~/a"}
	m.annots = map[string]string{"~/a": "main"}
	et := m.compositeEntryTextMemo()
	first, second := et(0), et(0)
	if first != second {
		t.Errorf("memo wrapper should be stable for the same index")
	}
	if got, want := et(0), "~/a  main"; got != want {
		t.Errorf("compositeEntryText(0) via memo = %q, want %q", got, want)
	}
}
