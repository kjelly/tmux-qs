package main

import "charm.land/lipgloss/v2"

// styleBundle holds the resolved lipgloss styles for the current
// theme. Rebuild it when the display mode or configuration changes.
type styleBundle struct {
	cursor    lipgloss.Style
	selected  lipgloss.Style
	branch    lipgloss.Style
	dim       lipgloss.Style
	err       lipgloss.Style
	warn      lipgloss.Style
	success   lipgloss.Style
	highlight lipgloss.Style
}

// einkStyleBundle uses the terminal's own foreground and text attributes only.
// Colors, including configured ones, turn into pale grays on e-ink.
func einkStyleBundle() styleBundle {
	plain := lipgloss.NewStyle()
	bold := plain.Bold(true)
	bar := bold.Reverse(true)
	return styleBundle{
		cursor: bar, selected: bar,
		branch: plain, dim: plain, success: plain,
		err: bold, warn: bold,
		highlight: bold.Underline(true),
	}
}

func newStyleBundle(s StyleConfig) styleBundle {
	if einkDisplay() {
		return einkStyleBundle()
	}
	lightDark := lipgloss.LightDark(darkBackground.Load())
	style := func(light, dark string) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(lightDark(lipgloss.Color(light), lipgloss.Color(dark)))
	}
	highlight := style("#111827", "#FACC15")
	// Older configs used the warning color for fuzzy matches.
	if override := firstNonEmpty(s.Highlight, s.Warn); override != "" {
		highlight = highlight.Foreground(lipgloss.Color(override))
	}
	return styleBundle{
		cursor:    style("#7C2D12", "#FDA4AF").Bold(true),
		selected:  style("#7C2D12", "#F9A8D4"),
		branch:    style("#0E7490", "#67E8F9"),
		dim:       style("#4B5563", "#9CA3AF"),
		err:       style("#991B1B", "#FCA5A5"),
		warn:      style("#92400E", "#FCD34D").Bold(true),
		success:   style("#065F46", "#6EE7B7"),
		highlight: highlight.Bold(true),
	}
}
