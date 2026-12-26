package main

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

func (m *model) refreshPreviewIfStaleCmd() tea.Cmd {
	if m.mode != modeList || m.previewEntry == "" {
		return nil
	}
	if cached, ok := m.previewCache[m.previewEntry]; ok && time.Since(cached.at) < previewTTL() {
		return nil
	}
	return m.updatePreviewCmd()
}
