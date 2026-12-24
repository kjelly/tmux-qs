package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// paneTarget is the exact pane a snippet will be sent to. Keeping the pane ID
// rather than a session/window target avoids tmux's active-pane fallback
// changing between selection and confirmation.
type paneTarget struct {
	session     string
	window      string
	index       string
	paneID      string
	command     string
	path        string
	server      tmuxServerSpec
	serverLabel string
}

func (p paneTarget) label() string {
	var base string
	if p.session == "" {
		base = p.paneID
	} else if p.window == "" {
		base = p.session
	} else {
		base = fmt.Sprintf("%s:%s.%s", p.session, p.window, p.index)
	}
	if p.serverLabel != "" && base != "" {
		return fmt.Sprintf("[%s] %s", p.serverLabel, base)
	}
	return base
}

type snippetTargetKind int

const (
	snippetTargetCurrent snippetTargetKind = iota
	snippetTargetSelected
)

type snippetTargetOption struct {
	bare        string
	serverLabel string
	server      tmuxServerSpec
}

func (o snippetTargetOption) valid() bool {
	return strings.TrimSpace(o.bare) != ""
}

func (o snippetTargetOption) sameTarget(other snippetTargetOption) bool {
	return o.bare == other.bare && o.server.cacheKey() == other.server.cacheKey()
}

func (o snippetTargetOption) displayName() string {
	if o.serverLabel != "" {
		return fmt.Sprintf("[%s] %s", o.serverLabel, o.bare)
	}
	return o.bare
}

func (m model) hasSnippetTargetSwitch() bool {
	return m.snippetCurrentOpt.valid() && m.snippetSelectedOpt.valid() && !m.snippetCurrentOpt.sameTarget(m.snippetSelectedOpt)
}

// resolvePaneTarget turns a list row into the current concrete target pane.
// Pane/window/tmux rows carry a tab envelope whose third field is already a
// pane ID; session rows intentionally resolve to that session's active pane.
func resolvePaneTarget(selected string) (paneTarget, error) {
	return resolvePaneTargetOn(selected, getTmuxServer())
}

func resolvePaneTargetOn(selected string, server tmuxServerSpec) (paneTarget, error) {
	selected = strings.TrimSpace(selected)
	if selected == "" {
		return paneTarget{}, fmt.Errorf("no pane selected")
	}
	tmuxTarget := paneLookupTarget(selected)
	// pane_id is never empty, so it goes last: tmux reports no
	// pane_current_path until a new pane's child takes its terminal, and
	// trimming the output would drop that empty trailing field.
	format := "#{session_name}\t#{window_index}\t#{pane_index}\t#{pane_current_command}\t#{pane_current_path}\t#{pane_id}"
	out, err := tmuxRunOutOn(server, "display-message", "-p", "-t", tmuxTarget, format)
	if err != nil {
		return paneTarget{}, err
	}
	// Read pane_id from the last field so a tab inside the path stays in it.
	fields := strings.Split(out, "\t")
	last := len(fields) - 1
	if last < 5 || strings.TrimSpace(fields[last]) == "" {
		return paneTarget{}, fmt.Errorf("cannot resolve target pane")
	}
	return paneTarget{
		session: fields[0], window: fields[1], index: fields[2], paneID: fields[last],
		command: fields[3], path: strings.Join(fields[4:last], "\t"), server: server,
	}, nil
}

// paneLookupTarget extracts the exact pane ID embedded by pane/window/tmux
// sources. This is the critical distinction from the old send path, which
// accidentally passed the human-readable display text to tmux.
func paneLookupTarget(selected string) string {
	parts := strings.Split(selected, "\t")
	if len(parts) >= 3 && strings.TrimSpace(parts[2]) != "" {
		return strings.TrimSpace(parts[2])
	}
	return strings.TrimSpace(selected)
}

func hasPaneEnvelope(selected string) bool {
	parts := strings.Split(selected, "\t")
	return len(parts) >= 3 && strings.TrimSpace(parts[2]) != ""
}

func commandsMatch(command string, commands, setNames []string, commandSets map[string][]string) bool {
	if len(commands) == 0 && len(setNames) == 0 {
		return true
	}

	resolvedSets := make([][]string, 0, len(setNames))
	for _, name := range setNames {
		set, ok := commandSets[strings.TrimSpace(name)]
		if !ok {
			return false
		}
		resolvedSets = append(resolvedSets, set)
	}

	for _, candidate := range commands {
		if strings.EqualFold(strings.TrimSpace(candidate), strings.TrimSpace(command)) {
			return true
		}
	}
	for _, set := range resolvedSets {
		for _, candidate := range set {
			if strings.EqualFold(strings.TrimSpace(candidate), strings.TrimSpace(command)) {
				return true
			}
		}
	}
	return false
}

func snippetMatchesCommand(s SnippetConfig, command string, commandSets map[string][]string) bool {
	return commandsMatch(command, s.Commands, s.CommandSets, commandSets)
}

func snippetMatchesPath(s SnippetConfig, targetPath string) bool {
	if len(s.Paths) == 0 {
		return true
	}
	targetPath = filepath.Clean(strings.TrimSpace(targetPath))
	if targetPath == "." || targetPath == "" {
		return false
	}
	for _, configuredPath := range s.Paths {
		base := filepath.Clean(expandPath(configuredPath))
		if base == "." || base == "" {
			continue
		}
		rel, err := filepath.Rel(base, targetPath)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			return true
		}
	}
	return false
}

// snippetDisplayName returns the explicit label when present, otherwise a
// readable label derived from the action. Derivation never changes Text or
// Keys: trailing spaces and other payload details must still reach the pane.
func snippetDisplayName(s SnippetConfig) string {
	if strings.TrimSpace(s.Name) != "" {
		return s.Name
	}
	if len(s.Keys) > 0 {
		keys := make([]string, 0, len(s.Keys))
		for _, key := range s.Keys {
			if key = strings.TrimSpace(key); key != "" {
				keys = append(keys, key)
			}
		}
		return strings.Join(keys, " ")
	}
	return strings.Join(strings.Fields(s.Text), " ")
}

// snippetActionKey identifies the input a snippet sends, independent of its
// display name. A text snippet and a tmux key sequence are different actions
// even when their visible values happen to look alike.
const inspectApprovalSnippet = "Review approval request (open pane, no send)"

type snippetTargetState int

const (
	snippetStateShell snippetTargetState = iota
	snippetStateAgentRunning
	snippetStateAgentAnswer
	snippetStateAgentApproval
)

func (s snippetTargetState) label() string {
	switch s {
	case snippetStateAgentRunning:
		return "agent running"
	case snippetStateAgentAnswer:
		return "waiting for answer"
	case snippetStateAgentApproval:
		return "approval needed"
	default:
		return "shell"
	}
}

func isAgentTarget(target paneTarget, event agentEvent, watchOpt WatchingConfig) bool {
	if isAgentCommand(target.command, watchOpt) {
		return true
	}
	if event.Agent == "" {
		return false
	}
	switch target.command {
	case "node", "nodejs", "python", "python3":
		return true
	default:
		return false
	}
}

func previewLastNonEmptyLines(preview string, n int) string {
	if n <= 0 {
		return ""
	}
	var lines []string
	for _, line := range strings.Split(preview, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func previewHasYesNoPrompt(preview string) bool {
	lower := strings.ToLower(previewLastNonEmptyLines(preview, 5))
	return strings.Contains(lower, "[y/n]") || strings.Contains(lower, "(y/n)") || strings.Contains(lower, "[yes/no]")
}

func previewHasApprovalMenu(preview string) bool {
	return approvalMenuPattern.MatchString(strings.ToLower(previewLastNonEmptyLines(preview, 15)))
}

func previewHasApprovalPrompt(preview string) bool {
	if previewHasYesNoPrompt(preview) || previewHasApprovalMenu(preview) {
		return true
	}
	lower := strings.ToLower(previewLastNonEmptyLines(preview, 5))
	return approvalWordPattern.MatchString(lower)
}

// Codex and Claude Code ask with a numbered "1. Yes" menu that need not contain
// any of the words below. The menu is taller than a one-line prompt, hence the
// wider window.
var approvalMenuPattern = regexp.MustCompile(`(?m)^[\s│┃|›❯>*]*1\.\s+yes\b|do you want to proceed\?|would you like to (run the following command|make the following edits)\?|don['’]t ask again`)

// Whole words only: Claude Code's permanent "bypass permissions on" footer (or
// "allowed" in ordinary output) is not an approval request.
var approvalWordPattern = regexp.MustCompile(`\b(permission|approve|allow)\b`)

func classifySnippetTargetState(target paneTarget, preview string, event agentEvent, watchOpt WatchingConfig, src sourceKind) snippetTargetState {
	if !isAgentTarget(target, event, watchOpt) {
		return snippetStateShell
	}
	now := time.Now()
	activeEvent := event.State != "" && event.State != "reviewed" && !event.SnoozeUntil.After(now)
	if (activeEvent && event.State == "approval needed") || previewHasApprovalPrompt(preview) {
		return snippetStateAgentApproval
	}
	if (activeEvent && (event.State == "answer needed" || event.State == "turn complete" || event.State == "error")) ||
		matchesAnyAgentPrompt(preview, watchOpt.compiledPrompts()) ||
		src == srcWaiting {
		return snippetStateAgentAnswer
	}
	return snippetStateAgentRunning
}

// snippetHistoryForTarget returns history strictly isolated to the target
// directory and foreground command. When either is unavailable, no global
// fallback is returned so unrelated prompts never leak into the picker.
func snippetHistoryForTarget(target paneTarget) []string {
	if strings.TrimSpace(target.path) == "" || strings.TrimSpace(target.command) == "" {
		return nil
	}
	return scopedPromptHistory(target.path, target.command)
}

func isHighRiskApprovalSnippet(s SnippetConfig) bool {
	if s.Inspect || s.Note || s.Acknowledge || s.Snooze {
		return false
	}
	if len(s.Keys) > 0 {
		for _, key := range s.Keys {
			switch strings.ToLower(strings.TrimSpace(key)) {
			case "c-c", "c-d", "c-z", "enter":
				return true
			}
		}
		return false
	}
	switch strings.ToLower(strings.TrimSpace(s.Text)) {
	case "y", "yes", "allow", "approve", "always", "1":
		return true
	default:
		return false
	}
}

func inspectApprovalSnippetChoice() SnippetConfig {
	return SnippetConfig{Name: inspectApprovalSnippet, Inspect: true, NoHistory: true}
}

func snippetActionKey(s SnippetConfig) string {
	if s.Inspect {
		return "internal:inspect-approval"
	}
	if s.Note {
		return "internal:session-note"
	}
	if s.Acknowledge {
		return "internal:agent-acknowledge"
	}
	if s.Snooze {
		return "internal:agent-snooze"
	}
	if len(s.Keys) > 0 {
		keys := make([]string, len(s.Keys))
		for i, key := range s.Keys {
			keys[i] = strings.TrimSpace(key)
		}
		return "keys:" + strings.Join(keys, "\x00")
	}
	return "text:" + strings.TrimSpace(s.Text)
}

// dedupeSnippets keeps the first occurrence of each action. Callers can put
// higher-priority sources first (for example, context snippets before config
// snippets) to control which label and metadata survives.
func dedupeSnippets(snippets []SnippetConfig) []SnippetConfig {
	seen := make(map[string]bool, len(snippets))
	out := make([]SnippetConfig, 0, len(snippets))
	for _, snippet := range snippets {
		key := snippetActionKey(snippet)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, snippet)
	}
	return out
}

func matchingSnippets(snippets []SnippetConfig, command string, commandSets map[string][]string) []SnippetConfig {
	return matchingSnippetsForTarget(snippets, command, "", commandSets)
}

func matchingSnippetsForTarget(snippets []SnippetConfig, command, targetPath string, commandSets map[string][]string) []SnippetConfig {
	out := make([]SnippetConfig, 0, len(snippets))
	for _, snippet := range snippets {
		snippet.Name = snippetDisplayName(snippet)
		if snippet.Name == "" || (snippet.Text == "" && len(snippet.Keys) == 0) || !snippetMatchesCommand(snippet, command, commandSets) || !snippetMatchesPath(snippet, targetPath) {
			continue
		}
		out = append(out, snippet)
	}
	// Keep the user's declaration order within each group. Favorites are
	// intentionally first so a controller can reach common actions with only
	// stick navigation and the confirm button.
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Favorite && !out[j].Favorite
	})
	return dedupeSnippets(out)
}

// rankSnippets orders a picker without requiring fuzzy text input. Favorites
// form the first tier, then snippets are ordered by how often their literal
// text appears in the submitted input history. Stable sorting preserves the
// config order for equally-used actions.
func rankSnippets(snippets []SnippetConfig, history []string) []SnippetConfig {
	usage := make(map[string]int)
	for _, text := range history {
		text = strings.TrimSpace(text)
		if text != "" {
			usage[text]++
		}
	}
	out := append([]SnippetConfig(nil), snippets...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Favorite != out[j].Favorite {
			return out[i].Favorite
		}
		left := usage[strings.TrimSpace(out[i].Text)]
		right := usage[strings.TrimSpace(out[j].Text)]
		return left > right
	})
	return out
}

func assembleSnippetChoices(configured, recent, context []SnippetConfig, history []string) []SnippetConfig {
	choices := append([]SnippetConfig(nil), configured...)
	choices = append(choices, recent...)
	choices = append(context, choices...)
	seen := make(map[string]int, len(choices))
	merged := make([]SnippetConfig, 0, len(choices))
	for _, snippet := range choices {
		key := snippetActionKey(snippet)
		if index, ok := seen[key]; ok {
			// A configured favorite must not lose its favorite status (or
			// configured submit behavior/name) to an equivalent contextual
			// suggestion that happened to be assembled first.
			if snippet.Favorite && !merged[index].Favorite {
				merged[index] = snippet
			}
			continue
		}
		seen[key] = len(merged)
		merged = append(merged, snippet)
	}
	return rankSnippets(merged, history)
}

// recentSnippetChoices exposes recent free-form prompts as ordinary snippets
// so a controller can resend them without opening the text input. Newest
// unique entries are returned first.
func recentSnippetChoices(history []string, limit int) []SnippetConfig {
	if limit <= 0 {
		return nil
	}
	seen := make(map[string]bool)
	out := make([]SnippetConfig, 0, limit)
	for i := len(history) - 1; i >= 0 && len(out) < limit; i-- {
		text := strings.TrimSpace(history[i])
		if text == "" || seen[text] {
			continue
		}
		seen[text] = true
		out = append(out, SnippetConfig{Name: "Recent: " + text, Text: text, Submit: true})
	}
	return out
}

func resumeSnippetChoices(target paneTarget, event agentEvent) []SnippetConfig {
	if !isInteractiveShell(target.command) {
		return nil
	}
	commands := []string{target.command}
	makeChoice := func(name, command string) SnippetConfig {
		return SnippetConfig{Name: name, Commands: commands, Text: command, Submit: true, NoHistory: true}
	}
	choices := []SnippetConfig{
		makeChoice("Resume latest Codex in this directory", "codex resume --last"),
		makeChoice("Resume latest Claude in this directory", "claude --continue"),
	}
	if event.Conversation != "" && (event.Cwd == "" || event.Cwd == target.path) {
		switch event.Agent {
		case "codex":
			choices = append([]SnippetConfig{makeChoice("Resume this Codex conversation", shellCommandWithArg("codex resume", event.Conversation))}, choices...)
		case "claude":
			choices = append([]SnippetConfig{makeChoice("Resume this Claude conversation", shellCommandWithArg("claude --resume", event.Conversation))}, choices...)
		}
	}
	return choices
}

func isInteractiveShell(command string) bool {
	switch command {
	case "bash", "zsh", "fish", "nu", "sh", "dash", "ksh":
		return true
	default:
		return false
	}
}

func extractContextSnippets(preview string, clipboard string, command string, rules []DynamicSnippetConfig, commandSets map[string][]string) []SnippetConfig {
	var out []SnippetConfig
	seen := make(map[string]bool)

	// Combine default rules with custom user rules
	defaultRules := defaultDynamicSnippetRules()
	defaultCount := len(defaultRules)
	allRules := append(defaultRules, rules...)

	lines := strings.Split(preview, "\n")
	for ruleIdx, rule := range allRules {
		if rule.Disabled {
			continue
		}
		if !commandsMatch(command, rule.Commands, rule.CommandSets, commandSets) {
			continue
		}
		for _, pat := range rule.Matches {
			if strings.TrimSpace(pat) == "" {
				continue
			}
			re, err := regexp.Compile(pat)
			isRegex := err == nil

			for _, line := range lines {
				lineTrim := strings.TrimSpace(line)
				if lineTrim == "" {
					continue
				}

				matched := false
				var name, text string

				if isRegex {
					loc := re.FindStringSubmatchIndex(lineTrim)
					if loc != nil {
						matched = true
						name = string(re.ExpandString(nil, rule.Name, lineTrim, loc))
						text = string(re.ExpandString(nil, rule.Text, lineTrim, loc))
					}
				} else if strings.Contains(strings.ToLower(lineTrim), strings.ToLower(pat)) {
					matched = true
					name = rule.Name
					text = rule.Text
				}

				if matched {
					snippet := SnippetConfig{
						Name:     name,
						Text:     text,
						Submit:   rule.Submit,
						Favorite: rule.Favorite,
						BuiltIn:  ruleIdx < defaultCount,
					}
					snippet.Name = snippetDisplayName(snippet)
					if snippet.Name == "" {
						continue
					}
					key := snippetActionKey(snippet)
					if !seen[key] {
						seen[key] = true
						out = append(out, snippet)
					}
				}
			}
		}
	}

	if clipboard = strings.TrimSpace(clipboard); clipboard != "" && len(clipboard) < 100 {
		disp := clipboard
		if len(disp) > 30 {
			disp = disp[:27] + "..."
		}
		out = append(out, SnippetConfig{
			Name:   "Paste Clipboard: " + disp,
			Text:   clipboard,
			Submit: false,
		})
	}

	return dedupeSnippets(out)
}

func defaultDynamicSnippetRules() []DynamicSnippetConfig {
	return []DynamicSnippetConfig{
		{
			Name:    "Quick Response: y",
			Matches: []string{"(?i)\\[y/n\\]", "(?i)\\(y/n\\)", "(?i)\\[yes/no\\]"},
			Text:    "y",
			Submit:  true,
		},
		{
			Name:    "Quick Response: n",
			Matches: []string{"(?i)\\[y/n\\]", "(?i)\\(y/n\\)", "(?i)\\[yes/no\\]"},
			Text:    "n",
			Submit:  true,
		},
		{
			Name:    "Fix: $1",
			Matches: []string{`FAIL:\s+(\w+)`, `FAILED:\s+(\w+)`},
			Text:    "fix failing test $1 and rerun tests",
			Submit:  true, Favorite: true,
		},
	}
}

func filterSnippetsByCategory(snippets []SnippetConfig, category string) []SnippetConfig {
	if category == "" || category == "All" {
		return snippets
	}
	var out []SnippetConfig
	for _, s := range snippets {
		switch category {
		case "Quick":
			if s.Inspect || strings.HasPrefix(s.Name, "Quick Response:") || strings.HasPrefix(s.Name, "Fix:") || strings.HasPrefix(s.Name, "Paste Clipboard:") {
				out = append(out, s)
			}
		case "Blocks":
			if strings.HasPrefix(s.Name, "Block:") {
				out = append(out, s)
			}
		case "Agent":
			if s.Inspect || s.Acknowledge || s.Snooze || ((len(s.Commands) > 0 || len(s.CommandSets) > 0) && !strings.HasPrefix(s.Name, "Block:")) {
				out = append(out, s)
			}
		}
	}
	return out
}

// defaultSnippets mirrors the useful pane inputs from ~/bin/fzf-send-keys.nu:
// shared terminal controls plus foreground-program-specific commands. The
// script's assist.nu entry deliberately is not included: it runs a local
// program rather than sending an input to the selected pane.
func defaultSnippets() []SnippetConfig {
	key := func(name, value string, commands ...string) SnippetConfig {
		return SnippetConfig{Name: name, Commands: commands, Keys: []string{value}}
	}
	text := func(name, value string, commands ...string) SnippetConfig {
		return SnippetConfig{Name: name, Commands: commands, Text: value}
	}
	all := []SnippetConfig{
		key("Ctrl-A", "C-a"), key("Ctrl-C", "C-c"), key("Ctrl-D", "C-d"),
		key("Ctrl-N", "C-n"), key("Ctrl-P", "C-p"), key("Ctrl-Q", "C-q"),
		key("Ctrl-Z", "C-z"), key("Alt-Z", "M-z"),
	}
	addText := func(command string, values ...string) {
		for _, value := range values {
			all = append(all, text(command+": "+value, value, command))
		}
	}
	addKey := func(command string, values ...string) {
		for _, value := range values {
			all = append(all, key(command+": "+value, value, command))
		}
	}
	agentText := func(name, value string, commands ...string) SnippetConfig {
		return SnippetConfig{
			Name: name, Commands: commands, Text: value,
			Submit: true, Favorite: true,
		}
	}
	addKey("nvim", "ZZ", "M-h", "M-j", "M-k", "M-l", "M-;")
	addText("opencode", "do it")
	addKey("opencode", "C-p")
	addText("ollama", "do it")
	addKey("ollama", "C-p")
	for _, command := range []string{"codex", "claude", "crush"} {
		agentCommands := []string{command}
		all = append(all,
			agentText("Continue", "continue", agentCommands...),
			agentText("Review changes", "review the current changes and report any issues", agentCommands...),
			agentText("Review and fix", "review the current changes and fix any issues", agentCommands...),
			agentText("Run tests", "run the relevant tests and report any failures", agentCommands...),
			agentText("Run and fix tests", "run the relevant tests and fix failures", agentCommands...),
			agentText("Explain status", "summarize the current status and next step", agentCommands...),
			agentText("Inspect error", "inspect the current error and propose a fix", agentCommands...),
		)
		values := []string{"/help", "/model", "/compact", "/clear", "/status"}
		if command == "codex" {
			values = []string{"/help", "/model", "/review", "/status", "/new", "/compact", "/diff", "/side"}
		}
		if command == "claude" {
			values = append(values, "/config", "/memory")
		}
		if command == "crush" {
			values = []string{"/help", "/model", "/provider", "/new", "/clear", "/compact", "/status"}
		}
		addText(command, values...)
		addKey(command, "C-c", "C-l")
	}
	block := func(name, value string, commands ...string) SnippetConfig {
		return SnippetConfig{Name: "Block: " + name, Commands: commands, Text: value, Submit: false}
	}
	all = append(all,
		block("Prefix: Fix", "Fix "),
		block("Prefix: Explain", "Explain "),
		block("Prefix: Review", "Review "),
		block("Subject: Recent error", "the recent error and logs "),
		block("Subject: Failing tests", "the failing test suite "),
		block("Subject: Git diff", "the current git diff changes "),
		block("Suffix: and run tests", "and run the test suite"),
	)
	for i := range all {
		all[i].BuiltIn = true
	}
	return all
}

type snippetCandidateKind int

const (
	candConfigured snippetCandidateKind = iota
	candAgentAction
	candResume
	candRecent
	candContext
	candClipboard
	candNote
	candInspect
)

type snippetCandidate struct {
	snippet     SnippetConfig
	kind        snippetCandidateKind
	origOrder   int
	primaryRank int
}

func primaryActionRank(state snippetTargetState, eventState string, cand snippetCandidate) (int, bool) {
	s := cand.snippet
	switch state {
	case snippetStateShell:
		if cand.kind == candResume {
			return 0, true
		}
		if cand.kind == candContext && strings.HasPrefix(s.Name, "Fix:") {
			return 1, true
		}
	case snippetStateAgentRunning:
		if s.BuiltIn && s.Submit && len(s.Keys) == 0 {
			switch s.Name {
			case "Explain status":
				return 0, true
			case "Inspect error":
				return 1, true
			case "Review changes":
				return 2, true
			case "Run tests":
				return 3, true
			case "Continue":
				return 4, true
			case "Review and fix":
				return 5, true
			case "Run and fix tests":
				return 6, true
			}
		}
	case snippetStateAgentAnswer:
		if cand.kind == candContext && strings.HasPrefix(s.Name, "Fix:") {
			return 0, true
		}
		if s.BuiltIn && s.Submit && len(s.Keys) == 0 {
			if eventState == "error" {
				switch s.Name {
				case "Inspect error":
					return 1, true
				case "Explain status":
					return 2, true
				case "Run tests":
					return 3, true
				case "Run and fix tests":
					return 4, true
				case "Continue":
					return 5, true
				case "Review changes":
					return 6, true
				case "Review and fix":
					return 7, true
				}
			} else {
				switch s.Name {
				case "Continue":
					return 1, true
				case "Review changes":
					return 2, true
				case "Run tests":
					return 3, true
				case "Explain status":
					return 4, true
				case "Inspect error":
					return 5, true
				case "Review and fix":
					return 6, true
				case "Run and fix tests":
					return 7, true
				}
			}
		}
		if s.Acknowledge {
			return 8, true
		}
		if s.Snooze {
			return 9, true
		}
	case snippetStateAgentApproval:
		if s.Acknowledge {
			return 0, true
		}
		if s.Snooze {
			return 1, true
		}
		if s.BuiltIn && s.Submit && len(s.Keys) == 0 {
			switch s.Name {
			case "Explain status":
				return 2, true
			case "Inspect error":
				return 3, true
			}
		}
		if strings.HasPrefix(s.Name, "Quick Response:") && strings.EqualFold(strings.TrimSpace(s.Text), "n") {
			return 4, true
		}
	}
	return 0, false
}

func buildSnippetChoices(target paneTarget, preview string, paneEvent agentEvent, src sourceKind, cfg Config, watchOpt WatchingConfig, clipSnippet *SnippetConfig) ([]SnippetConfig, snippetTargetState) {
	state := classifySnippetTargetState(target, preview, paneEvent, watchOpt, src)
	approvalGuard := state == snippetStateAgentApproval || previewHasYesNoPrompt(preview)
	history := snippetHistoryForTarget(target)

	configured := matchingSnippetsForTarget(cfg.Snippets, target.command, target.path, cfg.SnippetCommandSets)
	resumes := resumeSnippetChoices(target, paneEvent)
	var agentActions []SnippetConfig
	if src == srcWaiting || paneEvent.Agent != "" {
		agentActions = append(agentActions, SnippetConfig{Name: "Mark agent reviewed", Acknowledge: true, NoHistory: true, Favorite: src == srcWaiting})
		agentActions = append(agentActions, SnippetConfig{Name: "Snooze agent 10m", Snooze: true, NoHistory: true})
	}
	recent := recentSnippetChoices(history, 6)
	ctxSnippets := extractContextSnippets(preview, "", target.command, cfg.DynamicSnippets, cfg.SnippetCommandSets)
	if clipSnippet != nil && strings.TrimSpace(clipSnippet.Text) != "" {
		ctxSnippets = append(ctxSnippets, *clipSnippet)
	}

	addAll := func(dst []snippetCandidate, items []SnippetConfig, kind snippetCandidateKind) []snippetCandidate {
		for _, item := range items {
			k := kind
			if k == candContext && strings.HasPrefix(item.Name, "Paste Clipboard:") {
				k = candClipboard
			}
			dst = append(dst, snippetCandidate{snippet: item, kind: k, origOrder: len(dst)})
		}
		return dst
	}

	raw := make([]snippetCandidate, 0, len(configured)+len(agentActions)+len(resumes)+len(recent)+len(ctxSnippets)+2)
	raw = addAll(raw, configured, candConfigured)
	raw = addAll(raw, agentActions, candAgentAction)
	raw = addAll(raw, resumes, candResume)
	raw = addAll(raw, recent, candRecent)
	raw = addAll(raw, ctxSnippets, candContext)

	seen := make(map[string]int, len(raw))
	merged := make([]snippetCandidate, 0, len(raw))
	for _, c := range raw {
		key := snippetActionKey(c.snippet)
		if index, ok := seen[key]; ok {
			existing := merged[index].snippet
			if !c.snippet.BuiltIn && c.snippet.Favorite && (existing.BuiltIn || !existing.Favorite) {
				merged[index] = snippetCandidate{
					snippet:   c.snippet,
					kind:      c.kind,
					origOrder: merged[index].origOrder,
				}
			}
			continue
		}
		seen[key] = len(merged)
		merged = append(merged, c)
	}

	if len(merged) == 0 && !approvalGuard {
		return nil, state
	}

	if approvalGuard {
		merged = append(merged, snippetCandidate{
			snippet:   inspectApprovalSnippetChoice(),
			kind:      candInspect,
			origOrder: len(merged),
		})
	}
	if strings.TrimSpace(target.session) != "" {
		merged = append(merged, snippetCandidate{
			snippet:   sessionNoteSnippetChoice(),
			kind:      candNote,
			origOrder: len(merged),
		})
	}

	usage := make(map[string]int, len(history))
	for _, text := range history {
		text = strings.TrimSpace(text)
		if text != "" {
			usage[text]++
		}
	}
	snippetUsage := func(s SnippetConfig) int {
		if len(s.Keys) > 0 || s.Note || s.Inspect || s.Acknowledge || s.Snooze {
			return 0
		}
		return usage[strings.TrimSpace(s.Text)]
	}

	tierOf := func(c *snippetCandidate) int {
		s := c.snippet
		if s.Inspect {
			return 0
		}
		if approvalGuard && isHighRiskApprovalSnippet(s) {
			return 6
		}
		if s.Note {
			return 4
		}
		if !s.BuiltIn && s.Favorite && !s.Acknowledge && !s.Snooze {
			return 1
		}
		if rank, ok := primaryActionRank(state, paneEvent.State, *c); ok {
			c.primaryRank = rank
			return 2
		}
		if c.kind == candRecent || c.kind == candClipboard || c.kind == candContext {
			return 3
		}
		return 5
	}

	tiers := make([]int, len(merged))
	for i := range merged {
		tiers[i] = tierOf(&merged[i])
	}

	indices := make([]int, len(merged))
	for i := range indices {
		indices[i] = i
	}
	sort.SliceStable(indices, func(i, j int) bool {
		a, b := indices[i], indices[j]
		if tiers[a] != tiers[b] {
			return tiers[a] < tiers[b]
		}
		ca, cb := merged[a], merged[b]
		if tiers[a] == 0 || tiers[a] == 4 {
			return ca.origOrder < cb.origOrder
		}
		ua, ub := snippetUsage(ca.snippet), snippetUsage(cb.snippet)
		if ua != ub {
			return ua > ub
		}
		if tiers[a] == 2 && ca.primaryRank != cb.primaryRank {
			return ca.primaryRank < cb.primaryRank
		}
		return ca.origOrder < cb.origOrder
	})

	out := make([]SnippetConfig, len(indices))
	for i, idx := range indices {
		out[i] = merged[idx].snippet
	}
	return out, state
}

// sendTextToPane uses -l so a snippet that happens to resemble a tmux key
// name (for example "Enter") is inserted as text. Submit is a separate,
// explicit keypress so text-only snippets never execute accidentally.
func sendTextToPane(target, text string, submit bool) error {
	return sendTextToPaneOn(getTmuxServer(), target, text, submit)
}

func sendTextToPaneOn(server tmuxServerSpec, target, text string, submit bool) error {
	if err := tmuxRunOn(server, "send-keys", "-l", "-t", target, text); err != nil {
		return err
	}
	if submit {
		return tmuxRunOn(server, "send-keys", "-t", target, "Enter")
	}
	return nil
}

func sendSnippetToPane(server tmuxServerSpec, target string, snippet SnippetConfig) error {
	if len(snippet.Keys) > 0 {
		args := append([]string{"send-keys", "-t", target}, snippet.Keys...)
		if err := tmuxRunOn(server, args...); err != nil {
			return err
		}
	} else if err := sendTextToPaneOn(server, target, snippet.Text, false); err != nil {
		return err
	}
	if snippet.Submit {
		return tmuxRunOn(server, "send-keys", "-t", target, "Enter")
	}
	return nil
}

// A picker may remain open while an agent exits and leaves a shell behind.
// Resolve the pane again immediately before sending so Submit cannot execute
// a prompt in a different foreground program.
func sendSnippetToTarget(target paneTarget, snippet SnippetConfig) error {
	current, err := resolvePaneTargetOn(target.paneID, target.server)
	if err != nil {
		return fmt.Errorf("target pane is no longer available: %w", err)
	}
	if current.paneID != target.paneID || current.session != target.session || current.command != target.command {
		return fmt.Errorf("target pane changed; reopen snippets before sending")
	}
	return sendSnippetToPane(target.server, target.paneID, snippet)
}

type snippetSendMsg struct {
	generation uint64
	target     paneTarget
	snippet    SnippetConfig
	err        error
	closeAfter bool
}

// approvalAppeared re-reads the pane for a picker that opened without the
// approval guard: Space keeps the list open, so a request can arrive between
// two presses and the next Enter would answer it.
func approvalAppeared(target paneTarget, watchOpt WatchingConfig) bool {
	preview, err := tmuxRunOutOn(target.server, "capture-pane", "-p", "-t", target.paneID, "-S", "-20")
	if err != nil {
		return false // the send itself reports an unreachable pane
	}
	preview = sanitizePanePreview(preview)
	event := readPaneAgentEvent(target.server, target.paneID)
	return previewHasYesNoPrompt(preview) ||
		classifySnippetTargetState(target, preview, event, watchOpt, srcDefault) == snippetStateAgentApproval
}

func snippetSendCmd(generation uint64, target paneTarget, snippet SnippetConfig, closeAfter, guarded bool, watchOpt WatchingConfig) tea.Cmd {
	return func() tea.Msg {
		msg := snippetSendMsg{
			generation: generation,
			target:     target,
			snippet:    snippet,
			closeAfter: closeAfter,
		}
		if snippet.Acknowledge {
			msg.err = acknowledgePaneAgent(target)
			return msg
		}
		if snippet.Snooze {
			msg.err = snoozePaneAgent(target, 10*time.Minute)
			return msg
		}
		if !guarded && approvalAppeared(target, watchOpt) {
			msg.err = fmt.Errorf("approval request appeared; reopen snippets before sending")
			return msg
		}
		msg.err = sendSnippetToTarget(target, snippet)
		return msg
	}
}

type snippetTargetLoadData struct {
	target           paneTarget
	state            snippetTargetState
	preview          string
	choices          []SnippetConfig
	clipboardPending bool
}

type snippetTargetLoadedMsg struct {
	generation       uint64
	kind             snippetTargetKind
	target           paneTarget
	state            snippetTargetState
	preview          string
	choices          []SnippetConfig
	clipboardPending bool
	err              error
}

func inspectSnippetTarget(opt snippetTargetOption, src sourceKind, cfg Config, watchOpt WatchingConfig, _ []string) (snippetTargetLoadData, error) {
	target, err := resolvePaneTargetOn(opt.bare, opt.server)
	if err != nil {
		return snippetTargetLoadData{}, fmt.Errorf("cannot inspect target pane: %w", err)
	}
	target.serverLabel = opt.serverLabel

	// Capture once when the picker opens or switches. This is intentionally a
	// snapshot: it makes the target visible without adding a polling fork while
	// the user browses snippets, and the pane ID remains pinned through confirm.
	previewText := "(pane preview unavailable)"
	if preview, err := tmuxRunOutOn(target.server, "capture-pane", "-p", "-t", target.paneID, "-S", "-20"); err == nil {
		previewText = sanitizePanePreview(preview)
	}

	paneEvent := readPaneAgentEvent(target.server, target.paneID)
	var clipSnippet *SnippetConfig
	clipboardSource := cfg.Clipboard.ParsedSource()
	if clipboardSource == "tmux-buffer" {
		caps := getTmuxCapabilities(target.server)
		reader := getActiveClipboardReader(cfg.Clipboard, caps)
		ctx, cancel := context.WithTimeout(context.Background(), cfg.Clipboard.ParsedTimeout())
		rawClip, _ := reader.Read(ctx, ClipboardReadRequest{Server: target.server, Client: currentPopupClient()})
		cancel()
		sanitized := sanitizeClipboardText(rawClip, cfg.Clipboard.ValidatedMaxBytes())
		if sanitized != "" {
			clip := SnippetConfig{
				Name:      "Paste Clipboard: " + runeSafePreview(sanitized, 30),
				Text:      sanitized,
				Submit:    false,
				NoHistory: true,
			}
			clipSnippet = &clip
		}
	}

	choices, state := buildSnippetChoices(target, previewText, paneEvent, src, cfg, watchOpt, clipSnippet)
	if len(choices) == 0 {
		if clipboardSource != "terminal" {
			return snippetTargetLoadData{}, fmt.Errorf("no snippets for %s", target.command)
		}
		return snippetTargetLoadData{
			target:           target,
			state:            state,
			preview:          previewText,
			choices:          nil,
			clipboardPending: true,
		}, nil
	}
	return snippetTargetLoadData{
		target:           target,
		state:            state,
		preview:          previewText,
		choices:          choices,
		clipboardPending: clipboardSource == "terminal",
	}, nil
}

func loadSnippetTargetCmd(generation uint64, kind snippetTargetKind, opt snippetTargetOption, src sourceKind, cfg Config, watchOpt WatchingConfig, inputHistory []string) tea.Cmd {
	return func() tea.Msg {
		data, err := inspectSnippetTarget(opt, src, cfg, watchOpt, inputHistory)
		return snippetTargetLoadedMsg{
			generation:       generation,
			kind:             kind,
			target:           data.target,
			state:            data.state,
			preview:          data.preview,
			choices:          data.choices,
			clipboardPending: data.clipboardPending,
			err:              err,
		}
	}
}

func (m *model) switchSnippetTarget(kind snippetTargetKind) (tea.Model, tea.Cmd) {
	if !m.hasSnippetTargetSwitch() || m.loading {
		return *m, nil
	}
	if kind == m.snippetTargetKind && !m.snippetTargetLoading {
		return *m, nil
	}
	opt := m.snippetCurrentOpt
	if kind == snippetTargetSelected {
		opt = m.snippetSelectedOpt
	}
	m.snippetGeneration++
	m.snippetTargetLoading = true
	m.errText = ""
	return *m, loadSnippetTargetCmd(m.snippetGeneration, kind, opt, m.src, m.cfg(), m.watchOpt, slices.Clone(m.inputHistory))
}

// sendSelectedSnippet starts delivery from the snippet list. Enter closes the
// picker after a successful send; Space keeps it open for repeated sends.
func (m model) sendSelectedSnippet(idx int, closeAfter bool) (tea.Model, tea.Cmd) {
	if m.loading || m.snippetTargetLoading || idx < 0 || idx >= len(m.snippetChoices) {
		return m, nil
	}
	m.selectedSnippet = m.snippetChoices[idx]
	if m.selectedSnippet.Inspect {
		if closeAfter && strings.TrimSpace(m.snippetTarget.session) != "" {
			m.result = m.snippetTarget.session
			m.resultPaneID = m.snippetTarget.paneID
			m.resultServer = m.snippetTarget.serverLabel
			return m, tea.Quit
		}
		m.previewOffset = 0
		m.errText = ""
		m.sendConfirm = "inspecting approval request — select a response explicitly"
		return m, tea.Tick(1500*time.Millisecond, func(time.Time) tea.Msg { return sendClearMsg{} })
	}
	if m.selectedSnippet.Note {
		if !m.openSelectedSessionNote() {
			m.errText = "notes require a running tmux session"
		}
		return m, nil
	}
	m.loading = true
	m.errText = ""
	guarded := m.snippetState == snippetStateAgentApproval || previewHasYesNoPrompt(m.snippetPreview)
	return m, snippetSendCmd(m.snippetGeneration, m.snippetTarget, m.selectedSnippet, closeAfter, guarded, m.watchOpt)
}

// startSnippetPicker opens snippets for either the current workspace (Space)
// or the cursor's explicit destination (Ctrl-s).
func (m *model) startSnippetPicker(useSelectedTarget bool) (tea.Cmd, error) {
	selected, ok := m.selected()
	if !ok {
		return nil, fmt.Errorf("select a session or pane first")
	}
	if hasPaneEnvelope(selected) {
		bare, label, server := m.tmuxContextForEntry(selected)
		return m.startSnippetPickerWithOptions(
			snippetTargetOption{bare: bare, serverLabel: label, server: server},
			snippetTargetSelected,
			snippetTargetOption{},
			snippetTargetOption{},
		)
	}
	bare, label, server := m.tmuxContextForEntry(selected)
	selectedOpt := snippetTargetOption{bare: bare, serverLabel: label, server: server}
	var currentOpt snippetTargetOption
	if m.currentSession != "" {
		currentOpt = snippetTargetOption{bare: m.currentSession, server: getTmuxServer()}
	}
	if currentOpt.valid() && selectedOpt.valid() {
		if currentOpt.server.cacheKey() != selectedOpt.server.cacheKey() || selectedOpt.serverLabel != "" {
			if currentOpt.serverLabel == "" {
				currentOpt.serverLabel = serverLabelForSpec(currentOpt.server)
			}
			if selectedOpt.serverLabel == "" {
				selectedOpt.serverLabel = serverLabelForSpec(selectedOpt.server)
			}
		}
	}
	initialOpt := selectedOpt
	initialKind := snippetTargetSelected
	if !useSelectedTarget && currentOpt.valid() {
		initialOpt = currentOpt
		initialKind = snippetTargetCurrent
	}
	var switchCurrent, switchSelected snippetTargetOption
	if currentOpt.valid() && selectedOpt.valid() && !currentOpt.sameTarget(selectedOpt) && (m.src == srcDefault || m.src == srcAll || useSelectedTarget) {
		switchCurrent = currentOpt
		switchSelected = selectedOpt
	}
	return m.startSnippetPickerWithOptions(initialOpt, initialKind, switchCurrent, switchSelected)
}

// startCurrentSnippetPicker opens snippets for the current session's active
// pane, regardless of a restored list cursor or selected pane row.
func (m *model) startCurrentSnippetPicker() (tea.Cmd, error) {
	if callerPane := strings.TrimSpace(os.Getenv(popupPaneEnv)); callerPane != "" {
		return m.startSnippetPickerForTarget(callerPane)
	}
	if m.currentSession == "" {
		return nil, fmt.Errorf("cannot determine current tmux session")
	}
	return m.startSnippetPickerForTarget(m.currentSession)
}

func (m *model) startSnippetPickerForTarget(targetEntry string) (tea.Cmd, error) {
	bare, label, server := m.tmuxContextForEntry(targetEntry)
	return m.startSnippetPickerWithOptions(
		snippetTargetOption{bare: bare, serverLabel: label, server: server},
		snippetTargetCurrent,
		snippetTargetOption{},
		snippetTargetOption{},
	)
}

func (m *model) startSnippetPickerWithOptions(initial snippetTargetOption, kind snippetTargetKind, currentOpt, selectedOpt snippetTargetOption) (tea.Cmd, error) {
	data, err := inspectSnippetTarget(initial, m.src, m.cfg(), m.watchOpt, m.inputHistory)
	if err != nil {
		return nil, err
	}
	m.snippetGeneration++
	m.snippetClipboardPending = data.clipboardPending
	m.snippetEmptyUnavailable = false
	m.snippetTargetLoading = false
	m.snippetTargetKind = kind
	m.snippetCurrentOpt = currentOpt
	m.snippetSelectedOpt = selectedOpt
	m.pushReturnFrame()
	m.savedItems = m.items
	m.snippetTarget = data.target
	m.snippetState = data.state
	m.snippetPreview = data.preview
	m.allSnippetChoices = data.choices
	m.snippetCategory = "All"
	if len(data.choices) == 0 {
		m.snippetChoices = nil
		m.items = nil
		m.mode = modeSnippetSelect
		m.input.SetValue("")
		m.errText = ""
		m.refilter()
		return asyncClipboardCmd(m.snippetGeneration, data.target, m.cfg().Clipboard), nil
	}
	m.applySnippetCategory()
	m.mode = modeSnippetSelect
	m.input.SetValue("")
	m.errText = ""
	m.refilter()
	if data.clipboardPending {
		return asyncClipboardCmd(m.snippetGeneration, data.target, m.cfg().Clipboard), nil
	}
	return nil, nil
}

func (m *model) applySnippetCategory() {
	m.snippetChoices = filterSnippetsByCategory(m.allSnippetChoices, m.snippetCategory)
	m.items = make([]string, len(m.snippetChoices))
	for i, snippet := range m.snippetChoices {
		m.items[i] = snippet.Name
	}
	m.cursor = 0
	m.offset = 0
	m.refilter()
}

var snippetCategories = []string{"All", "Quick", "Blocks", "Agent"}

type positionedSnippetCategory struct {
	name string
	text string
	x    int
	row  int
}

func (m model) activeSnippetCategory() string {
	if m.snippetCategory == "" {
		return "All"
	}
	return m.snippetCategory
}

func (m *model) setSnippetCategory(category string) {
	if category == "" || category == m.activeSnippetCategory() {
		return
	}
	m.snippetCategory = category
	m.applySnippetCategory()
}

func (m *model) cycleSnippetCategory(delta int) {
	active := m.activeSnippetCategory()
	index := 0
	for i, category := range snippetCategories {
		if category == active {
			index = i
			break
		}
	}
	index = (index + delta + len(snippetCategories)) % len(snippetCategories)
	m.snippetCategory = snippetCategories[index]
	m.applySnippetCategory()
}

func snippetCategoryText(name, active string) string {
	if name == active {
		return "[" + name + "]"
	}
	return name
}

func snippetCategoryLayout(active string, width int) []positionedSnippetCategory {
	if active == "" {
		active = "All"
	}
	if width < 1 {
		width = 80
	}
	const firstPrefix = "  Categories: "
	const contPrefix = "  "
	const sep = " · "
	prefixWidth := lipgloss.Width(firstPrefix)
	contWidth := lipgloss.Width(contPrefix)
	sepWidth := lipgloss.Width(sep)

	pos, row := prefixWidth, 0
	onRow := 0
	layout := make([]positionedSnippetCategory, 0, len(snippetCategories))
	for _, name := range snippetCategories {
		text := snippetCategoryText(name, active)
		textWidth := lipgloss.Width(text)
		nextPos := pos
		if onRow > 0 {
			nextPos += sepWidth
		}
		if onRow > 0 && nextPos+textWidth > width {
			row++
			pos = contWidth
			nextPos = pos
			onRow = 0
		}
		layout = append(layout, positionedSnippetCategory{name: name, text: text, x: nextPos, row: row})
		pos = nextPos + textWidth
		onRow++
	}
	return layout
}

func snippetCategoryRowCount(active string, width int) int {
	layout := snippetCategoryLayout(active, width)
	if len(layout) == 0 {
		return 1
	}
	return layout[len(layout)-1].row + 1
}

func snippetCategoryAtPosition(x, row int, active string, width int) (string, bool) {
	for _, item := range snippetCategoryLayout(active, width) {
		if item.row == row && x >= item.x && x < item.x+lipgloss.Width(item.text) {
			return item.name, true
		}
	}
	return "", false
}

func (m model) snippetCategoriesLine() string {
	active := m.activeSnippetCategory()
	layout := snippetCategoryLayout(active, m.width)
	rowCount := 1
	if len(layout) > 0 {
		rowCount = layout[len(layout)-1].row + 1
	}
	rows := make([][]string, rowCount)
	for _, item := range layout {
		text := item.text
		if item.name == active {
			text = m.styles.selected.Render(text)
		} else {
			text = m.styles.dim.Render(text)
		}
		rows[item.row] = append(rows[item.row], text)
	}
	sep := m.styles.dim.Render(" · ")
	lines := make([]string, 0, len(rows))
	for i, row := range rows {
		prefix := "  "
		if i == 0 {
			prefix = m.styles.dim.Render("  Categories: ")
		}
		lines = append(lines, prefix+strings.Join(row, sep))
	}
	return strings.Join(lines, "\n")
}

type positionedSnippetTarget struct {
	kind snippetTargetKind
	text string
	x    int
	row  int
}

func truncateDisplayName(name string, maxWidth int) string {
	if maxWidth <= 0 || lipgloss.Width(name) <= maxWidth {
		return name
	}
	if maxWidth == 1 {
		return "…"
	}
	var b strings.Builder
	w := 0
	for _, r := range name {
		rw := lipgloss.Width(string(r))
		if w+rw > maxWidth-1 {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	return b.String() + "…"
}

func snippetTargetButtonText(kind snippetTargetKind, opt snippetTargetOption, active snippetTargetKind, maxWidth int) string {
	label := "Current: "
	if kind == snippetTargetSelected {
		label = "Selected: "
	}
	openBracket, closeBracket := "", ""
	if kind == active {
		openBracket, closeBracket = "[", "]"
	}
	fixedWidth := lipgloss.Width(openBracket) + lipgloss.Width(label) + lipgloss.Width(closeBracket)
	avail := maxWidth - fixedWidth
	if avail < 1 {
		avail = 1
	}
	name := truncateDisplayName(opt.displayName(), avail)
	return openBracket + label + name + closeBracket
}

func snippetTargetLayout(current, selected snippetTargetOption, active snippetTargetKind, width int) []positionedSnippetTarget {
	if !current.valid() || !selected.valid() || current.sameTarget(selected) {
		return nil
	}
	if width < 1 {
		width = 80
	}
	const firstPrefix = "  Target: "
	const contPrefix = "  "
	const sep = " · "
	prefixWidth := lipgloss.Width(firstPrefix)
	contWidth := lipgloss.Width(contPrefix)
	sepWidth := lipgloss.Width(sep)

	items := []struct {
		kind snippetTargetKind
		opt  snippetTargetOption
	}{
		{kind: snippetTargetCurrent, opt: current},
		{kind: snippetTargetSelected, opt: selected},
	}

	pos, row := prefixWidth, 0
	onRow := 0
	layout := make([]positionedSnippetTarget, 0, len(items))
	for _, item := range items {
		linePrefix := contWidth
		if row == 0 && onRow == 0 {
			linePrefix = prefixWidth
		}
		maxBtnWidth := max(12, width-linePrefix)
		text := snippetTargetButtonText(item.kind, item.opt, active, maxBtnWidth)
		textWidth := lipgloss.Width(text)
		nextPos := pos
		if onRow > 0 {
			nextPos += sepWidth
		}
		if onRow > 0 && nextPos+textWidth > width {
			row++
			pos = contWidth
			nextPos = pos
			onRow = 0
			maxBtnWidth = max(12, width-contWidth)
			text = snippetTargetButtonText(item.kind, item.opt, active, maxBtnWidth)
			textWidth = lipgloss.Width(text)
		}
		layout = append(layout, positionedSnippetTarget{kind: item.kind, text: text, x: nextPos, row: row})
		pos = nextPos + textWidth
		onRow++
	}
	return layout
}

func (m model) snippetTargetRowCount() int {
	if !m.hasSnippetTargetSwitch() {
		return 0
	}
	layout := snippetTargetLayout(m.snippetCurrentOpt, m.snippetSelectedOpt, m.snippetTargetKind, m.width)
	if len(layout) == 0 {
		return 0
	}
	return layout[len(layout)-1].row + 1
}

func snippetTargetAtPosition(x, row int, current, selected snippetTargetOption, active snippetTargetKind, width int) (snippetTargetKind, bool) {
	for _, item := range snippetTargetLayout(current, selected, active, width) {
		if item.row == row && x >= item.x && x < item.x+lipgloss.Width(item.text) {
			return item.kind, true
		}
	}
	return snippetTargetCurrent, false
}

func (m model) snippetTargetBarLine() string {
	layout := snippetTargetLayout(m.snippetCurrentOpt, m.snippetSelectedOpt, m.snippetTargetKind, m.width)
	if len(layout) == 0 {
		return ""
	}
	rowCount := layout[len(layout)-1].row + 1
	rows := make([][]string, rowCount)
	for _, item := range layout {
		text := item.text
		if item.kind == m.snippetTargetKind {
			text = m.styles.selected.Render(text)
		} else {
			text = m.styles.dim.Render(text)
		}
		rows[item.row] = append(rows[item.row], text)
	}
	sep := m.styles.dim.Render(" · ")
	lines := make([]string, 0, len(rows))
	for i, row := range rows {
		prefix := "  "
		if i == 0 {
			prefix = m.styles.dim.Render("  Target: ")
		}
		lines = append(lines, prefix+strings.Join(row, sep))
	}
	return strings.Join(lines, "\n")
}

// snippetTargetEntry separates navigation from delivery. In ordinary session
// lists the cursor is a prospective switch destination, while snippets should
// continue to reach the workspace the user is currently working in. Pane rows
// are explicit delivery targets and therefore always win.
func (m model) snippetTargetEntry(selected string) string {
	if hasPaneEnvelope(selected) {
		return selected
	}
	if m.currentSession != "" {
		return m.currentSession
	}
	return selected
}

func (m *model) leaveSnippetPicker() tea.Cmd {
	m.snippetGeneration++
	m.snippetClipboardPending = false
	m.snippetEmptyUnavailable = false
	m.snippetTargetLoading = false
	m.snippetTarget = paneTarget{}
	m.snippetState = snippetStateShell
	m.snippetTargetKind = snippetTargetCurrent
	m.snippetCurrentOpt = snippetTargetOption{}
	m.snippetSelectedOpt = snippetTargetOption{}
	m.snippetChoices = nil
	m.allSnippetChoices = nil
	m.selectedSnippet = SnippetConfig{}
	m.snippetPreview = ""
	if cmd, ok := m.restoreReturnFrame(); ok {
		return cmd
	}
	m.items = m.savedItems
	m.mode = modeList
	m.input.SetValue("")
	m.refilter()
	return nil
}
