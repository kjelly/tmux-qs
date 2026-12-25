package main

// All metadata and output signals are retained. Only waiting-detection
// captures are restricted; a selected unpinned pane still has a live preview.
func watchCapturesPane(k paneKey, self paneKey, opts WatchingConfig, pinned map[string]bool) bool {
	return k != self && !isEinkSessionName(k.session) && (!opts.PinnedOnly || pinned[k.session])
}
