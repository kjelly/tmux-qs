package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func useDisplay(t *testing.T, eink bool) {
	t.Helper()
	dark, profile := lipgloss.HasDarkBackground(), lipgloss.ColorProfile()
	t.Cleanup(func() {
		lipgloss.SetHasDarkBackground(dark)
		lipgloss.SetColorProfile(profile)
		einkActive.Store(false)
	})
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(!eink)
	einkActive.Store(eink)
}

func displayModel(t *testing.T, eink bool) model {
	t.Helper()
	useDisplay(t, eink)
	isolatedPerformanceConfig(t)
	m := newModel()
	m.width, m.height = 167, 30
	m.items = make([]string, 20)
	m.sessionPaths = map[string]string{}
	m.sessionMeta = map[string]sessionMeta{}
	for i := range m.items {
		name := fmt.Sprintf("work-%02d", i)
		m.items[i] = name
		m.sessionPaths[name] = "/srv/" + name
		m.sessionMeta[name] = sessionMeta{lastActive: time.Now(), hasLastAct: true}
	}
	m.waiting = waitingInfo{}
	m.refilter()
	return m
}

func update(m model, msg tea.Msg) model {
	next, _ := m.Update(msg)
	return next.(model)
}

// settlePreview plays the debounce tick and the load it starts.
func settlePreview(m model) model {
	entry := m.previewEntry
	m = update(m, previewTickMsg{generation: m.loadGeneration, request: m.previewRequest, entry: entry})
	return update(m, previewMsg{generation: m.loadGeneration, request: m.previewRequest, entry: entry, content: "output of " + entry})
}

func TestEinkViewIsMonochromeText(t *testing.T) {
	m := displayModel(t, true)
	m.pinned = map[string]bool{"work-01": true}
	m.sessionNotes = map[string]string{sessionNoteKey("work-02", tmuxServerSpec{}): "note"}
	m.marked = map[int]bool{m.filtered[3]: true}
	m.waiting = waitingInfo{totalWaiting: 1, bySession: map[string][]procCount{"work-04": {{name: "claude", count: 1}}}}
	m.input.SetValue("work")
	m.refilter()
	view := m.View()

	if sgr := regexp.MustCompile(`\x1b\[(?:\d+;)*(?:3[0-8]|4[0-8]|9\d|10\d)[;m]`).FindString(view); sgr != "" {
		t.Errorf("view uses color %q", sgr)
	}
	plain := ansi.Strip(view)
	for _, want := range []string{"Search: work", "> ", "[pin] work-01", "[x] ", "[!] 1 waiting"} {
		if !strings.Contains(plain, want) {
			t.Errorf("missing %q in:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "[!] waiting") {
		t.Errorf("session row shows waiting state in:\n%s", plain)
	}
	if found := regexp.MustCompile(`[\x{1F000}-\x{1FAFF}\x{2600}-\x{27BF}]`).FindString(plain); found != "" {
		t.Errorf("view uses symbol %q", found)
	}
	// The matched characters must not cut the reverse bar short.
	name, _ := m.selected()
	if !strings.Contains(view, m.styles.selected.Render("[pin] "+name)) || !m.styles.selected.GetReverse() {
		t.Errorf("cursor row %q is not one reverse bar", name)
	}
}

func TestEinkStatusWords(t *testing.T) {
	m := displayModel(t, true)
	m.sendConfirm = "sent"
	if text, _ := m.statusState(); text != "[OK] sent" {
		t.Errorf("success = %q", text)
	}
	m.sendConfirm, m.errText = "", "boom"
	if text, _ := m.statusState(); text != "[ERROR] boom" {
		t.Errorf("error = %q", text)
	}
	m.pendingKill = "work-00"
	if text, _ := m.statusState(); text != "[!] boom" {
		t.Errorf("warning = %q", text)
	}
}

func TestEinkPreviewWaitsForCursorToRest(t *testing.T) {
	m := displayModel(t, true)
	for _, name := range m.items {
		m.previewCache[name] = previewCacheEntry{content: "cached " + name, at: time.Now()}
	}
	m.updatePreviewCmd()
	m = update(m, tea.KeyMsg{Type: tea.KeyDown})
	stale := previewTickMsg{generation: m.loadGeneration, request: m.previewRequest, entry: m.previewEntry}
	m = update(m, tea.KeyMsg{Type: tea.KeyDown})
	m = update(m, stale)
	if view := m.View(); strings.Contains(view, "cached") || strings.Contains(view, "Path: ") {
		t.Fatal("preview was drawn while the cursor moved")
	}
	m = update(m, previewTickMsg{generation: m.loadGeneration, request: m.previewRequest, entry: m.previewEntry})
	view := m.View()
	if !strings.Contains(view, "cached "+m.previewEntry) || !strings.Contains(view, "/srv/"+m.previewEntry) {
		t.Fatal("preview did not appear after the cursor rested")
	}
}

func TestEinkOutputHoldsPreviewButWaitingStateDoesNot(t *testing.T) {
	m := displayModel(t, true)
	m.updatePreviewCmd()
	m = settlePreview(m)
	entry, request := m.previewEntry, m.previewRequest
	info := func(stamp string) waitingInfo {
		return waitingInfo{activePanes: map[string]string{entry: "%1"}, outputSignals: map[string]string{"%1": stamp}, outputServer: tmuxServerSpec{}.cacheKey()}
	}
	m.waiting = info("a")
	m = update(m, watchMsg{info: info("b")})
	if m.previewRequest != request {
		t.Fatal("new output refreshed the preview before the hold ended")
	}
	if m.refreshPreviewIfStaleCmd() != nil {
		t.Fatal("periodic refresh ignored the hold")
	}
	waiting := info("b")
	waiting.panes = []waitingPane{{session: entry, paneID: "%1", state: "approval needed"}}
	m = update(m, watchMsg{info: waiting})
	if m.previewRequest == request {
		t.Fatal("waiting state change did not refresh the preview")
	}
	m.previewCache[entry] = previewCacheEntry{at: time.Now().Add(-einkHold)}
	if m.refreshPreviewIfStaleCmd() == nil {
		t.Fatal("preview never refreshes after the hold")
	}
}

func TestEinkAgeIsCoarse(t *testing.T) {
	useDisplay(t, true)
	for d, want := range map[time.Duration]string{
		0: "<10m", 9 * time.Minute: "<10m", 10 * time.Minute: "10m",
		59*time.Minute + 59*time.Second: "50m", time.Hour: "1h", 48 * time.Hour: "2d",
	} {
		if got := formatAge(d); got != want {
			t.Errorf("formatAge(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestSendConfirmationKeepsItsOwnReadingTime(t *testing.T) {
	m := displayModel(t, true)
	m.sendConfirm = "second"
	m.clearSendLater()
	if m = update(m, sendClearMsg{}); m.sendConfirm != "second" {
		t.Fatal("an earlier timer cleared a later message")
	}
	m.sendConfirmUntil = time.Now()
	if m = update(m, sendClearMsg{}); m.sendConfirm != "" {
		t.Fatal("the message was not cleared")
	}
}

func TestThemeChangeSwitchesDisplayMode(t *testing.T) {
	m := displayModel(t, false)
	m = update(m, msgThemeChecked{dark: false, ok: true})
	if !einkDisplay() || !m.styles.selected.GetReverse() || m.input.Cursor.Mode() != cursor.CursorStatic {
		t.Fatal("e-ink client did not switch the display mode on")
	}
	m = update(m, msgThemeChecked{dark: true, ok: true})
	if einkDisplay() || m.styles.selected.GetReverse() || m.input.Cursor.Mode() != cursor.CursorBlink {
		t.Fatal("ordinary client did not switch the display mode off")
	}
	if m.applyDisplayMode() == nil {
		t.Fatal("leaving e-ink must restart cursor blinking")
	}
}

func TestExplicitLightThemeKeepsStandardDisplay(t *testing.T) {
	useDisplay(t, true)
	t.Setenv("TMUX_QS_THEME", "light")
	initTheme()
	if einkDisplay() || lipgloss.HasDarkBackground() {
		t.Fatal("TMUX_QS_THEME=light must only select the light colors")
	}
}

type redraws struct{ frames, lines int }

// playSequence runs one fixed operation sequence and counts the frames and
// lines that differ, which is what the Bubble Tea renderer writes.
func playSequence(t *testing.T, eink bool) (count redraws, selected string) {
	m := displayModel(t, eink)
	m.updatePreviewCmd()
	m = settlePreview(m)
	last := strings.Split(m.View(), "\n")
	step := func(next model) {
		m = next
		lines, changed := strings.Split(m.View(), "\n"), 0
		for i, line := range lines {
			if i >= len(last) || line != last[i] {
				changed++
			}
		}
		if changed > 0 {
			count.frames++
			count.lines += changed
		}
		last = lines
	}
	// Visit five rows, then skim back and forth over them.
	for range 5 {
		step(update(m, tea.KeyMsg{Type: tea.KeyDown}))
		step(settlePreview(m))
	}
	for _, key := range []tea.KeyType{tea.KeyUp, tea.KeyDown} {
		for range 4 {
			step(update(m, tea.KeyMsg{Type: key}))
		}
	}
	step(settlePreview(m))
	want, _ := m.selected()

	// Rest for five minutes while the selected pane keeps printing.
	entry := m.previewEntry
	for i := range 5 {
		for name, meta := range m.sessionMeta {
			meta.lastActive = meta.lastActive.Add(-time.Minute)
			m.sessionMeta[name] = meta
		}
		info := waitingInfo{activePanes: map[string]string{entry: "%1"}, outputSignals: map[string]string{"%1": fmt.Sprint(i)}, outputServer: tmuxServerSpec{}.cacheKey()}
		request := m.previewRequest
		step(update(m, watchMsg{info: info}))
		if m.previewRequest != request {
			step(update(m, previewMsg{generation: m.loadGeneration, request: m.previewRequest, entry: entry, content: fmt.Sprintf("output %d", i)}))
		}
	}
	if got, _ := m.selected(); got != want {
		t.Errorf("eink=%v: selection moved from %q to %q", eink, want, got)
	}
	return count, want
}

func TestEinkRedrawsLessForTheSameOperations(t *testing.T) {
	var standard, eink redraws
	var a, b string
	t.Run("standard", func(t *testing.T) { standard, a = playSequence(t, false) })
	t.Run("eink", func(t *testing.T) { eink, b = playSequence(t, true) })
	t.Logf("standard %+v, eink %+v", standard, eink)
	if a != b {
		t.Errorf("same keys selected %q and %q", a, b)
	}
	if eink.frames >= standard.frames || eink.lines >= standard.lines {
		t.Errorf("e-ink redraws %+v, standard %+v", eink, standard)
	}
}
