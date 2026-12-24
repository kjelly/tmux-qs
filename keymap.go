package main

import (
	"log"
	"slices"
	"strings"
)

// Keybindings are configurable via the [keybindings] config table, which
// maps an action name to one or more keys. The dispatch in keybindings.go
// still switches on a fixed canonical key per action (e.g. the "waiting"
// action is the "ctrl+w" case). To support rebinding without rewriting
// that switch, we translate the *pressed* key to its canonical key before
// the switch runs (see model.remapKey). A default key omitted from the
// configured keys is disabled when the action is reassigned.

// keyDisabled is the sentinel a remapped-away default key translates to.
// It matches no case in handleKey, so the key becomes inert (its KeyMsg
// falls through to the textinput, which ignores control/alt chords).
const keyDisabled = "\x00disabled"

// defaultActionKeys maps each rebindable action name to the canonical key
// the handleKey switch dispatches on. Only actions listed here can be
// rebound; core navigation (up/down/enter/esc/help/quit) is intentionally
// fixed so a bad config can't make the picker unusable.
var defaultActionKeys = map[string]string{
	// source switches
	"all":         "ctrl+a",
	"tmux":        "ctrl+t",
	"configs":     "ctrl+g",
	"zoxide":      "ctrl+x",
	"zoxide-root": "alt+r",
	"find":        "alt+f",
	"panes":       "ctrl+e",
	"windows":     "ctrl+v",
	"ssh":         "ctrl+h",
	"commands":    "ctrl+o",
	"waiting":     "ctrl+w",
	"cleanup":     "alt+c",
	// operations
	"copy":         "ctrl+y",
	"rename":       "ctrl+r",
	"kill":         "ctrl+d",
	"branch":       "ctrl+b",
	"pin":          "alt+i",
	"agent":        "alt+v",
	"template":     "alt+t",
	"files":        "ctrl+f",
	"new-session":  "alt+m",
	"open-remote":  "alt+o",
	"toggle-eink":  "alt+e",
	"read-only":    "alt+l",
	"send":         "alt+enter",
	"snippets":     "ctrl+s",
	"note":         "ctrl+l",
	"toggle-close": "alt+q",
	"tag-filter":   "ctrl+,",
	"group-filter": "ctrl+;",
	"detail":       "ctrl+@",
	"undo":         "alt+u",
	"jump-next":    "alt+j",
	"jump-prev":    "alt+k",
	"visit-back":   "alt+left",
	"visit-fwd":    "alt+right",
	"preview-up":   "alt+up",
	"preview-down": "alt+down",
}

// buildKeymap turns the user's [keybindings] overrides into a
// pressed-key → canonical-key translation table. Unknown action names are
// warned about and ignored. A default key that has been reassigned to a
// different key (and not itself claimed as someone's custom key) is mapped
// to keyDisabled so it no longer triggers its old action.
func buildKeymap(cfg Config) map[string]string {
	if len(cfg.Keybindings) == 0 {
		return nil
	}
	remap := map[string]string{}
	var freed []string
	for action, keys := range cfg.Keybindings {
		def, ok := defaultActionKeys[action]
		if !ok {
			log.Printf("tmux-qs: unknown keybinding action %q (ignored)", action)
			continue
		}
		rebound, keepsDefault := false, false
		for _, key := range keys {
			switch key := normalizeKey(key); key {
			case "":
				continue
			case def:
				keepsDefault = true
			default:
				remap[key] = def
				rebound = true
			}
		}
		if rebound && !keepsDefault {
			freed = append(freed, def)
		}
	}
	// Disable freed default keys unless some other binding re-claimed them.
	for _, def := range freed {
		if _, claimed := remap[def]; !claimed {
			remap[def] = keyDisabled
		}
	}
	if len(remap) == 0 {
		return nil
	}
	return remap
}

// remapKey translates a pressed key through the model's keymap. Returns
// the key unchanged when there is no override.
func (m model) remapKey(pressed string) string {
	if m.keymap == nil {
		return pressed
	}
	if canon, ok := m.keymap[pressed]; ok {
		return canon
	}
	return pressed
}

// keysForAction lists the keys that really trigger an action: the configured
// keys, or the default key. A key claimed by another action is left out, so
// an action whose only key was taken has none.
func (m model) keysForAction(action string) []string {
	def, ok := defaultActionKeys[action]
	if !ok {
		return nil
	}
	var keys []string
	for _, raw := range m.resolvedCfg.Keybindings[action] {
		if key := normalizeKey(raw); key != "" && !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		keys = []string{def}
	}
	return slices.DeleteFunc(keys, func(key string) bool { return m.remapKey(key) != def })
}

func (m model) firstKeyForAction(action string) string {
	if keys := m.keysForAction(action); len(keys) > 0 {
		return formatShortcutKey(keys[0])
	}
	return ""
}

// shortcutForAction labels every key bound to an action, or returns "" when
// it has none.
func (m model) shortcutForAction(action string) string {
	keys := m.keysForAction(action)
	for i, key := range keys {
		keys[i] = formatShortcutKey(key)
	}
	return strings.Join(keys, "/")
}

// fixedKey labels a key that has no action name, or returns "" when the user
// bound that key to an action.
func (m model) fixedKey(raw string) string {
	key := normalizeKey(raw)
	if m.remapKey(key) != key {
		return ""
	}
	return formatShortcutKey(key)
}

// compactKey shortens "Ctrl-w" to "^w" for one-line hints.
func compactKey(label string) string {
	return strings.ReplaceAll(label, "Ctrl-", "^")
}

// normalizeKey canonicalizes a user-supplied key string into Bubble Tea's
// notation: lowercased, with a few friendly prefix aliases (c-/m-/a-/s-)
// and "space" accepted.
func normalizeKey(k string) string {
	k = strings.ToLower(strings.TrimSpace(k))
	if k == "" {
		return ""
	}
	if k == "space" {
		return " "
	}
	// Translate prefix aliases on the final chord segment, e.g. "c-w",
	// "m-enter". Bubble Tea expects "ctrl+"/"alt+"/"shift+".
	repl := strings.NewReplacer(
		"ctrl-", "ctrl+",
		"c-", "ctrl+",
		"alt-", "alt+",
		"meta-", "alt+",
		"m-", "alt+",
		"a-", "alt+",
		"shift-", "shift+",
		"s-", "shift+",
	)
	return repl.Replace(k)
}
