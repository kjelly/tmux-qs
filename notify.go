package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
)

// waitNotice is one pane-level notification candidate: a pane that newly
// needs attention, or whose state got more urgent.
type waitNotice struct {
	key     string // server + pane, the ledger identity
	session string
	agent   string
	state   string
	detail  string // question, summary or task; may be empty
}

const (
	waitRankInfo   = 1 // finished or quiet: worth a look, not blocking
	waitRankUrgent = 2 // the agent cannot continue without the user
)

// waitStateRank orders states by urgency. A pane moving to a higher rank
// notifies again even though it was already waiting.
func waitStateRank(state string) int {
	switch state {
	case "approval needed", "error", "exited":
		return waitRankUrgent
	default:
		return waitRankInfo
	}
}

// waitNoticeCooldown is how long a pane stays quiet after a notification
// of the same rank. Urgent states only need to collapse duplicate reports
// of one prompt (Claude sends PermissionRequest and a permission
// Notification); a second approval half a minute later is a new request.
// Lower ranks use a longer window so a pane flapping in and out of
// "quiet" cannot ring repeatedly.
func waitNoticeCooldown(rank int) time.Duration {
	if rank >= waitRankUrgent {
		return 30 * time.Second
	}
	return 2 * time.Minute
}

func waitNoticeKey(server, paneID string) string {
	return server + "\x00" + paneID
}

// notifyChannels is the set of ways a waiting notification may be
// delivered, from the [waiting] notify list.
type notifyChannels struct {
	bell    bool // terminal bell
	osc     bool // OSC 9 / 99 / 777 terminal notifications (picker only)
	status  bool // tmux status-line message (agent-event hook only)
	desktop bool // notify-send / osascript
}

func parseNotifyChannels(names []string) notifyChannels {
	var c notifyChannels
	for _, name := range names {
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "bell":
			c.bell = true
		case "osc":
			c.osc = true
		case "status":
			c.status = true
		case "desktop":
			c.desktop = true
		default:
			log.Printf("tmux-qs: unknown waiting notify channel %q (ignored)", name)
		}
	}
	return c
}

// newlyWaitingPanes returns the panes in next that were not waiting in
// prev, or whose state rank increased. Panes the user is looking at (the
// active pane of an attached session's current window) are left out, the
// same rule the agent-event hook applies. It returns nil while primed is
// false: prev is then not a real baseline (the picker just started without
// a fresh cache), so nothing can be said to have changed.
func newlyWaitingPanes(prev, next waitingInfo, primed bool) []waitNotice {
	if !primed {
		return nil
	}
	id := func(p waitingPane) string {
		if p.paneID != "" {
			return p.paneID
		}
		return fmt.Sprintf("%s:%s.%d", p.session, p.window, p.index)
	}
	prevRank := make(map[string]int, len(prev.panes))
	for _, p := range prev.panes {
		prevRank[p.session+"\x00"+id(p)] = waitStateRank(p.state)
	}
	var out []waitNotice
	for _, p := range next.panes {
		if p.viewed {
			continue
		}
		if rank, ok := prevRank[p.session+"\x00"+id(p)]; ok && waitStateRank(p.state) <= rank {
			continue
		}
		detail := p.question
		if detail == "" {
			detail = p.summary
		}
		if detail == "" {
			detail = p.task
		}
		out = append(out, waitNotice{
			key:     waitNoticeKey(next.outputServer, id(p)),
			session: p.session,
			agent:   p.cmd,
			state:   p.state,
			detail:  detail,
		})
	}
	return out
}

const (
	notifyLedgerFile = "notified.json"
	notifyLedgerLock = "notified.lock"
	notifyLedgerKeep = 24 * time.Hour
)

// claimWaitNotices filters notices through the cross-process ledger and
// records the ones that pass. The ledger is what keeps the picker and the
// agent-event hook (and two hooks racing on the same prompt) from each
// notifying about the same pane: a notice is dropped when that pane was
// already notified at the same rank within waitNoticeCooldown. Ranks are
// tracked separately, so an escalation or a later lower-rank event still
// gets through. Any ledger I/O failure lets the notices through.
func claimWaitNotices(notices []waitNotice, now time.Time) []waitNotice {
	if len(notices) == 0 {
		return nil
	}
	path, lockPath := xdgCachePath(notifyLedgerFile), xdgCachePath(notifyLedgerLock)
	if path == "" || os.MkdirAll(filepath.Dir(path), 0o755) != nil {
		return notices
	}
	lock, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return notices
	}
	defer func() { _ = lock.Close() }()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return notices
	}
	defer func() { _ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN) }()

	ledger := map[string]time.Time{}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &ledger)
	}
	for key, at := range ledger {
		if now.Sub(at) > notifyLedgerKeep {
			delete(ledger, key)
		}
	}
	var out []waitNotice
	for _, n := range notices {
		rank := waitStateRank(n.state)
		key := fmt.Sprintf("%s#%d", n.key, rank)
		if at, ok := ledger[key]; ok && now.Sub(at) >= 0 && now.Sub(at) < waitNoticeCooldown(rank) {
			continue
		}
		ledger[key] = now
		out = append(out, n)
	}
	if len(out) > 0 {
		if data, err := json.Marshal(ledger); err == nil {
			tmp := path + ".tmp"
			if os.WriteFile(tmp, data, 0o644) == nil {
				_ = os.Rename(tmp, path)
			}
		}
	}
	return out
}

// notificationText is safe to embed in OSC sequences and status lines:
// whitespace is collapsed and control characters are dropped.
func notificationText(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func (n waitNotice) label() string {
	return notificationText(fmt.Sprintf("%s · %s %s", n.session, n.agent, n.state))
}

// waitNoticeMessage renders notices as a (summary, body) pair. A single
// pane is named in the summary with its question or last reply as the
// body; several panes are counted and listed.
func waitNoticeMessage(notices []waitNotice) (string, string) {
	if len(notices) == 1 {
		body := notificationText(notices[0].detail)
		if body == "" {
			body = notices[0].label()
		}
		return "tmux-qs: " + notices[0].label(), body
	}
	labels := make([]string, 0, len(notices))
	for _, n := range notices {
		labels = append(labels, n.label())
	}
	return fmt.Sprintf("tmux-qs: %d panes waiting", len(notices)), strings.Join(labels, ", ")
}

func sendDesktopNotification(summary, body string) {
	_ = run("notify-send", "-a", "tmux-qs", "--", summary, body)
	quote := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace
	_ = run("osascript", "-e",
		`display notification "`+quote(body)+`" with title "`+quote(summary)+`"`)
}

// notifyWaitingCmd emits a terminal bell, OSC terminal notification
// sequences, and (if available) a desktop notification for panes that
// newly need attention while the picker is open. Notices already
// delivered by the agent-event hook are dropped by the ledger.
//
// Failures are silent: a missing `notify-send` on a headless server is
// normal, not an error.
func notifyWaitingCmd(notices []waitNotice, channels notifyChannels) tea.Cmd {
	return func() tea.Msg {
		if !channels.bell && !channels.osc && !channels.desktop {
			return nil
		}
		notices = claimWaitNotices(notices, time.Now())
		if len(notices) == 0 {
			return nil
		}
		summary, body := waitNoticeMessage(notices)
		if channels.bell {
			_, _ = os.Stdout.WriteString("\a")
		}
		if channels.osc {
			sendTerminalNotification(summary, body)
		}
		if channels.desktop {
			sendDesktopNotification(summary, body)
		}
		return nil
	}
}

// agentEventNotice decides whether a hook event on pane deserves a
// notification. The hook runs whether or not the picker is open, so this
// is the path that reaches a user who is working elsewhere. It stays
// quiet when the pane is out of the watcher's scope (unpinned under
// pinned_only, e-ink mirror sessions) or when the user is already looking
// at it: the active pane of the current window of an attached session.
func agentEventNotice(server tmuxServerSpec, pane string, event agentEvent, opts WatchingConfig, pinned map[string]bool) (waitNotice, bool) {
	if event.State == "" || event.State == "reviewed" {
		return waitNotice{}, false
	}
	raw, err := tmuxRunOutOn(server, "display-message", "-p", "-t", pane, "#{pane_active}\t#{window_active}\t#{session_attached}\t#{session_name}")
	parts := strings.SplitN(raw, "\t", 4)
	if err != nil || len(parts) != 4 || parts[3] == "" {
		return waitNotice{}, false
	}
	session := parts[3]
	if isEinkSessionName(session) || (opts.PinnedOnly && !pinned[session]) {
		return waitNotice{}, false
	}
	if parts[0] == "1" && parts[1] == "1" && parts[2] != "0" && parts[2] != "" {
		return waitNotice{}, false
	}
	detail := event.Summary
	if detail == "" {
		detail = event.Task
	}
	return waitNotice{
		key:     waitNoticeKey(server.cacheKey(), pane),
		session: session,
		agent:   event.Agent,
		state:   event.State,
		detail:  detail,
	}, true
}

// deliverHookNotice is swapped out in tests.
var deliverHookNotice = sendHookNotification

// notifyAgentEvent is best-effort: a notification problem must never fail
// the agent's hook.
func notifyAgentEvent(server tmuxServerSpec, pane string, event agentEvent, now time.Time) {
	opts := loadConfig().toWatchingConfig()
	if !opts.Notify.bell && !opts.Notify.status && !opts.Notify.desktop {
		return
	}
	notice, ok := agentEventNotice(server, pane, event, opts, loadPinned())
	if !ok || len(claimWaitNotices([]waitNotice{notice}, now)) == 0 {
		return
	}
	deliverHookNotice(server, notice, opts.Notify)
}

// sendHookNotification notifies from a hook process. Its stdout belongs
// to the agent CLI (Claude parses hook output), so nothing is printed.
// Each attached client instead gets a tmux status-line message and a bell
// written to its terminal, which reaches the outer terminal without DCS
// passthrough and works over SSH; a desktop notification is attempted too.
func sendHookNotification(server tmuxServerSpec, notice waitNotice, channels notifyChannels) {
	summary, body := waitNoticeMessage([]waitNotice{notice})
	line := summary
	if body != "" && body != notice.label() {
		line += " — " + body
	}
	clients := ""
	if channels.status || channels.bell {
		clients, _ = tmuxRunOutOn(server, "list-clients", "-F", "#{client_tty}")
	}
	for tty := range strings.SplitSeq(clients, "\n") {
		tty = strings.TrimSpace(tty)
		if tty == "" {
			continue
		}
		if channels.status {
			_ = tmuxRunOn(server, "display-message", "-l", "-d", "5000", "-c", tty, line)
		}
		if !channels.bell {
			continue
		}
		if f, err := os.OpenFile(tty, os.O_WRONLY|syscall.O_NOCTTY|syscall.O_NONBLOCK, 0); err == nil {
			_, _ = f.WriteString("\a")
			_ = f.Close()
		}
	}
	if channels.desktop {
		sendDesktopNotification(summary, body)
	}
}

// sendTerminalNotification emits OSC escape sequences that modern
// terminal emulators interpret as in-window notifications. Three
// variants are sent to maximize compatibility:
//
//	OSC 9   — iTerm2 native
//	OSC 99  — kitty desktop-notification protocol (title, then body)
//	OSC 777 — rxvt-unicode extension, also WezTerm, Ghostty, foot
//
// When running inside tmux ($TMUX is set), each sequence is wrapped
// with tmux's DCS passthrough protocol so it reaches the outer
// terminal.
func sendTerminalNotification(title, msg string) {
	title, msg = notificationText(title), notificationText(msg)
	sequences := []string{
		fmt.Sprintf("\x1b]9;%s: %s\x07", title, msg),
		// One notification in two chunks sharing an id: d=0 holds the
		// title open until the body chunk (d=1) completes it.
		fmt.Sprintf("\x1b]99;i=tmux-qs:d=0;%s\x1b\\", title),
		fmt.Sprintf("\x1b]99;i=tmux-qs:d=1:p=body;%s\x1b\\", msg),
		// OSC 777 separates title and body with ';'.
		fmt.Sprintf("\x1b]777;notify;%s;%s\x07", strings.ReplaceAll(title, ";", ","), msg),
	}
	inTmux := os.Getenv("TMUX") != ""
	for _, seq := range sequences {
		if inTmux {
			seq = wrapTmuxPassthrough(seq)
		}
		fmt.Print(seq)
	}
}

// wrapTmuxPassthrough wraps an escape sequence for tmux's DCS
// passthrough protocol. Inside the DCS wrapper, every \x1b is
// doubled so tmux forwards it correctly to the outer terminal.
func wrapTmuxPassthrough(seq string) string {
	escaped := strings.ReplaceAll(seq, "\x1b", "\x1b\x1b")
	return "\x1bPtmux;" + escaped + "\x1b\\"
}
