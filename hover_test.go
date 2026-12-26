package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func hoverAt(t *testing.T, m model, x, y int) model {
	t.Helper()
	next, cmd := m.Update(tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseNone})
	if cmd != nil {
		t.Fatal("pointer motion returned a command")
	}
	return next.(model)
}

// underlined returns the text between the hover escapes, or "" without them.
func underlined(view string) string {
	_, after, ok := strings.Cut(view, hoverOn)
	if !ok {
		return ""
	}
	// A reset inside the span restarts the underline; drop those restarts.
	end := strings.LastIndex(after, hoverOff)
	return ansi.Strip(strings.ReplaceAll(after[:end], hoverOn, ""))
}

func TestHoverUnderlinesClickTargetsWithoutChangingState(t *testing.T) {
	for _, width := range []int{48, 102} {
		m := newLayoutTestModel(t, width, 12)
		plain := m.View().Content
		if strings.Contains(plain, hoverOn) {
			t.Fatalf("width %d: underline without a pointer", width)
		}

		// Header button.
		button := m.headerButtons()[1]
		hover := hoverAt(t, m, button.x+1, m.listStartRow()-1)
		view := hover.View().Content
		if got := underlined(view); got != actionsButton {
			t.Fatalf("width %d: hover on %s underlines %q", width, actionsButton, got)
		}
		if ansi.Strip(view) != ansi.Strip(plain) || hover.cursor != m.cursor || hover.mode != m.mode {
			t.Fatalf("width %d: hover changed the text or the state", width)
		}

		// Source tab: the same cell a click would hit.
		tab := m.sourceTabLayout()[2]
		hover = hoverAt(t, m, tab.x, m.inputPad+1+tab.row)
		if got := underlined(hover.View().Content); got != tab.text {
			t.Fatalf("width %d: hover on tab underlines %q, want %q", width, got, tab.text)
		}

		// List row: the row text is underlined, the cursor stays.
		hover = hoverAt(t, m, 4, m.listStartRow()+2)
		got := underlined(hover.View().Content)
		line := strings.Split(ansi.Strip(plain), "\n")[m.listStartRow()+2]
		if m.wideLayout() {
			line = ansi.Truncate(line, m.listWidth(), "")
		}
		if want := strings.TrimRight(line, " ")[2:]; got != want || hover.cursor != m.cursor {
			t.Fatalf("width %d: hover on row underlines %q, want %q (cursor %d)", width, got, want, hover.cursor)
		}

		// Nothing clickable: gaps, the status line and the preview column.
		for _, cell := range [][2]int{{0, m.listStartRow() - 1}, {3, m.height - 1}, {width - 2, m.listStartRow() + 2}} {
			if cell[0] == width-2 && !m.wideLayout() {
				continue
			}
			if got := underlined(hoverAt(t, m, cell[0], cell[1]).View().Content); got != "" {
				t.Fatalf("width %d: cell %v underlines %q", width, cell, got)
			}
		}
	}
}

func TestHoverInActionsMenuAndOffOnEink(t *testing.T) {
	m := newLayoutTestModel(t, 102, 30)
	opened, _ := m.openActionsMenu()
	menu := opened.(model)
	disabled := -1
	for i, item := range menu.actionsMenu.items {
		if item.disabled {
			disabled = i
			break
		}
	}
	enabled := hoverAt(t, menu, 6, actionsItemRow(menu, 0))
	if got := underlined(enabled.View().Content); !strings.HasPrefix(got, menu.actionsMenu.items[0].label) || enabled.actionsMenu.cursor != menu.actionsMenu.cursor {
		t.Fatalf("hover on first item underlines %q", got)
	}
	if disabled >= 0 {
		if got := underlined(hoverAt(t, menu, 6, actionsItemRow(menu, disabled)).View().Content); got != "" {
			t.Fatalf("hover on a disabled item underlines %q", got)
		}
	}

	// E-ink redraws slowly: no hover there.
	einkActive.Store(true)
	defer einkActive.Store(false)
	if got := underlined(hoverAt(t, m, 4, m.listStartRow()+2).View().Content); got != "" {
		t.Fatalf("e-ink hover underlines %q", got)
	}
}

func TestClickOnSelectedRowActsLikeEnter(t *testing.T) {
	m := newLayoutTestModel(t, 102, 12)
	m.cursor = 0
	// First click on another row only selects it.
	selected, _ := clickAt(m, 4, m.listStartRow()+2)
	if selected.cursor != 2 || selected.result != "" {
		t.Fatalf("first click: cursor=%d result=%q, want row 2 selected only", selected.cursor, selected.result)
	}
	release, cmd := selected.Update(tea.MouseReleaseMsg{X: 4, Y: m.listStartRow() + 2, Button: tea.MouseLeft})
	if cmd != nil || release.(model).result != "" || release.(model).cursor != selected.cursor {
		t.Fatal("releasing the first click activated the selected row")
	}
	enterModel, _ := selected.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	clickModel, clickCmd := selected.handleMouse(tea.MouseClickMsg{X: 4, Y: m.listStartRow() + 2, Button: tea.MouseLeft})
	if want, got := enterModel.(model).result, clickModel.(model).result; got == "" || got != want || clickCmd == nil {
		t.Fatalf("second click: result=%q cmd=%v, want Enter's result %q", got, clickCmd != nil, want)
	}

	// Pickers that send text stay select-only.
	selected.mode = modeSnippetSelect
	if again, cmd := selected.handleMouse(tea.MouseClickMsg{X: 4, Y: selected.listStartRow() + 2, Button: tea.MouseLeft}); cmd != nil || again.(model).mode != modeSnippetSelect {
		t.Fatal("a click on the selected snippet row must not send it")
	}
}

func TestCompactTabsBracketTheActiveTab(t *testing.T) {
	m := newLayoutTestModel(t, 48, 12)
	line := ansi.Strip(m.sourceTabsLine())
	if !strings.Contains(line, "[Sessions]") || strings.Contains(line, "[Panes") {
		t.Fatalf("compact tabs = %q, want only the active tab bracketed", line)
	}
	m.src = srcPanes
	if line := ansi.Strip(m.sourceTabsLine()); !strings.Contains(line, "[Panes ") || strings.Contains(line, "[Sessions]") {
		t.Fatalf("compact tabs on Panes = %q", line)
	}
}
