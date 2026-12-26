package main

import (
	"strings"
	"sync/atomic"
	"time"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// The e-ink display mode follows the e-ink detection of the current tmux
// client (theme.go) and has no switch of its own. It draws in one color and
// repaints less often; an explicit TMUX_QS_THEME only selects colors.

const (
	// An e-ink panel needs a few hundred milliseconds per refresh, so skimming
	// must not start a preview that the next key press replaces.
	einkPreviewDebounce = 300 * time.Millisecond
	// einkHold is how long a preview, or a list refreshed in the background,
	// stays unchanged for reading. Waiting state changes ignore it.
	einkHold = 15 * time.Second

	confirmDuration     = 1500 * time.Millisecond
	einkConfirmDuration = 4 * time.Second
)

// einkActive is atomic because background loaders format ages and symbols.
var einkActive atomic.Bool

func einkDisplay() bool { return einkActive.Load() }

func einkOr[T any](eink, standard T) T {
	if einkDisplay() {
		return eink
	}
	return standard
}

// glyph returns plain text instead of an emoji or symbol on e-ink.
func glyph(standard, plain string) string { return einkOr(plain, standard) }

func previewDelay() time.Duration { return einkOr(einkPreviewDebounce, previewDebounce) }
func previewTTL() time.Duration   { return einkOr(einkHold, previewCacheTTL) }
func confirmDelay() time.Duration { return einkOr(einkConfirmDuration, confirmDuration) }

func inputStyles() textinput.Styles {
	if einkDisplay() {
		return textinput.Styles{}
	}
	return textinput.DefaultStyles(darkBackground.Load())
}

func clearLater(msg tea.Msg) tea.Cmd {
	return tea.Tick(confirmDelay(), func(time.Time) tea.Msg { return msg })
}

// clearSendLater extends the deadline, so the timer of an earlier message
// cannot cut a later one short.
func (m *model) clearSendLater() tea.Cmd {
	m.sendConfirmUntil = time.Now().Add(confirmDelay())
	return clearLater(sendClearMsg{})
}

// applyDisplayMode updates what was built for the previous display mode. The
// returned command restarts cursor blinking after leaving e-ink.
func (m *model) applyDisplayMode() tea.Cmd {
	m.styles = newStyleBundle(m.resolvedCfg.Style)
	styles := inputStyles()
	m.input.SetStyles(styles)
	m.actionInput.SetStyles(styles)
	m.styleHelpInput()
	note := textarea.DefaultStyles(darkBackground.Load())
	if einkDisplay() {
		note = textarea.Styles{}
	}
	m.noteEditor.SetStyles(note)
	if styles.Cursor.Blink {
		return textinput.Blink
	}
	return nil
}

// renderSelected draws the text of the cursor row. Styles inside the text
// would end the e-ink reverse bar early, so they are removed there.
func (m model) renderSelected(text string) string {
	if einkDisplay() {
		text = ansi.Strip(text)
	}
	return m.styles.selected.Render(text)
}

// previewSettling reports that the cursor moved and the preview waits.
func (m model) previewSettling() bool { return m.previewPending && einkDisplay() }

// coarseAge steps in ten minutes below an hour, so that an idle list does not
// repaint every minute.
func coarseAge(d time.Duration) string {
	if d < 10*time.Minute {
		return "<10m"
	}
	return strings.TrimSuffix(d.Truncate(10*time.Minute).String(), "0s")
}
