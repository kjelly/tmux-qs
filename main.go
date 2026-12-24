package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const (
	defaultPopupSpec  = "top,70%"
	defaultVimEnabled = false
)

// version is set at build time via -ldflags "-X main.version=vX.Y.Z".
// When unset (e.g. `go run` or a plain `go build`) it falls back to
// "dev" so --version is still useful for local development.
var version = "dev"

// vimEnabled determines if Vim mode is enabled.
var vimEnabled = defaultVimEnabled

const usage = `tmux-qs - tmux session quick switcher

Usage: tmux-qs [options] [session-name | %pane-id]

  tmux-qs %2789   Switch to the window containing pane %2789 and focus it.

Commands:
  theme apply     Apply terminal and tmux styles for all connected clients.
                  Light is selected only when client_width matches @eink-widths.
  eink            Manage e-ink widths or the current client override.
                  With no arguments, only list widths; use add to register a width.
	                  Use list, set WIDTHS, add [WIDTHS], remove [WIDTH], reset,
	                  WIDTHS is a comma-separated list (for example 140,150).
	                  force, unforce, or status.
  agent-event      Receive a Codex or Claude hook event on stdin (agent-event codex|claude).

Options:
  --popup[=OPTS]  Open in a tmux popup (default when inside tmux).
                  OPTS like fzf: [center|top|bottom|left|right][,SIZE[%]][,SIZE[%]]
                  (default: ` + defaultPopupSpec + `)
  --no-popup      Run inline in the current terminal
  -l, --list      List all active tmux sessions
  -k, --kill NAME Kill the specified tmux session
  --toggle        Open TUI, or if one is already open, close it and switch
                  to the previous or another active client's session.
                  Designed for binding to a single key.
  --last          Switch to the previous or another client's session (no TUI)
  --back          Go back one step in the visit stack (no TUI)
  --forward       Go forward one step in the visit stack (no TUI)
  --snippets      Open the snippet picker for the current session's active pane.
  --eink          Create/attach an -eink grouped session for the current session.
  --server=NAME   Target a specific tmux server (sets -L)
  --socket=PATH   Target a specific tmux socket (sets -S)
                  When omitted inside a tmux session, the active server
                  is inherited automatically.
  --all-servers   Scan every running tmux server and show their
                  sessions together, prefixed with the server name.
  -v, --version   Print version and exit
  --vim           Enable vim mode (Esc toggles insert↔normal mode)
  --print-config  Print the resolved (merged) config as TOML to stdout and exit.
                  Useful for validating config.toml syntax in CI / pre-commit.
                  Exits 0 on success, 2 on parse error.
  -h, --help      Show this help
`

func main() {
	if len(os.Args) > 1 && os.Args[1] == "agent-event" {
		if len(os.Args) < 3 || len(os.Args) > 4 {
			fmt.Fprintln(os.Stderr, "tmux-qs: usage: agent-event codex|claude")
			os.Exit(2)
		}
		var input io.Reader = os.Stdin
		if len(os.Args) == 4 {
			input = strings.NewReader(os.Args[3])
		}
		if err := runAgentEvent(os.Args[2], input, os.Getenv("TMUX_PANE"), getTmuxServer()); err != nil {
			fmt.Fprintf(os.Stderr, "tmux-qs: %v\n", err)
			os.Exit(1)
		}
		return
	}
	closeOpeningPopup := os.Getenv(popupEnv) != "" && consumeToggleOpening(os.Getenv(popupClientEnv))
	if handled, err := runThemeSubcommand(os.Args[1:]); handled {
		if err != nil {
			fmt.Fprintf(os.Stderr, "tmux-qs: %v\n", err)
			os.Exit(1)
		}
		return
	}

	// Initialize fzf's fuzzy-matching scoring tables. Must be called
	// once before any fuzzyScore / fuzzyMatch call.
	initFuzzy()

	popupSpec := defaultPopupSpec
	tmuxUsable := tmuxEnvironmentUsable()
	popup := tmuxUsable && os.Getenv(popupEnv) == ""
	lastSession := false
	visitBack := false
	visitForward := false
	toggle := false
	allServers := false
	printConfig := false
	openSnippets := false
	listSessionsFlag := false
	killSessionTarget := ""
	targetSession := ""

	cliArgs := os.Args[1:]
	for i := 0; i < len(cliArgs); i++ {
		arg := cliArgs[i]
		switch {
		case arg == "--no-popup":
			popup = false
		case arg == "--popup":
			popup = os.Getenv(popupEnv) == ""
		case strings.HasPrefix(arg, "--popup="):
			popup = os.Getenv(popupEnv) == ""
			popupSpec = strings.TrimPrefix(arg, "--popup=")
		case arg == "--toggle":
			toggle = true
		case arg == "--last":
			lastSession = true
		case arg == "--back":
			visitBack = true
		case arg == "--forward":
			visitForward = true
		case arg == "--all-servers":
			allServers = true
		case arg == "--snippets":
			openSnippets = true
		case arg == "--eink":
			if err := createEinkSessionForCurrent(); err != nil {
				fmt.Fprintf(os.Stderr, "tmux-qs: %v\n", err)
				os.Exit(1)
			}
			return
		case arg == "-l" || arg == "--list":
			listSessionsFlag = true
		case arg == "-k" || arg == "--kill":
			if i+1 < len(cliArgs) && !strings.HasPrefix(cliArgs[i+1], "-") {
				i++
				killSessionTarget = cliArgs[i]
			} else {
				fmt.Fprintln(os.Stderr, "tmux-qs: -k/--kill requires a session name")
				os.Exit(2)
			}
		case strings.HasPrefix(arg, "-k=") || strings.HasPrefix(arg, "--kill="):
			parts := strings.SplitN(arg, "=", 2)
			killSessionTarget = parts[1]
		case strings.HasPrefix(arg, "--server="):
			setTmuxServer(tmuxServerSpec{flag: "-L", value: strings.TrimPrefix(arg, "--server=")})
		case strings.HasPrefix(arg, "--socket="):
			setTmuxServer(tmuxServerSpec{flag: "-S", value: strings.TrimPrefix(arg, "--socket=")})
		case arg == "-v" || arg == "--version":
			fmt.Printf("tmux-qs %s\n", version)
			return
		case arg == "--print-config":
			printConfig = true
		case arg == "--no-vim" || arg == "--no-vim-mode" || arg == "--vim=false" || arg == "--vim-mode=false":
			vimEnabled = false
		case arg == "--vim" || arg == "--vim-mode" || arg == "--vim=true" || arg == "--vim-mode=true":
			vimEnabled = true
		case arg == "-h" || arg == "--help":
			fmt.Printf("%s", usage)
			return
		default:
			if !strings.HasPrefix(arg, "-") {
				targetSession = arg
			} else {
				fmt.Fprintf(os.Stderr, "unknown option: %s\n%s", arg, usage)
				os.Exit(2)
			}
		}
	}

	if listSessionsFlag {
		sessions, err := listTmuxSessions()
		if err != nil {
			fmt.Fprintf(os.Stderr, "tmux-qs: %v\n", err)
			os.Exit(1)
		}
		for _, s := range sessions {
			fmt.Println(s)
		}
		return
	}

	if killSessionTarget != "" {
		if err := killTmuxSession(killSessionTarget); err != nil {
			fmt.Fprintf(os.Stderr, "tmux-qs: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if targetSession != "" {
		var err error
		if paneIDRegex.MatchString(targetSession) {
			if getTmuxServer().flag == "" {
				setTmuxServerFromEnv()
			}
			var paneTarget string
			paneTarget, err = paneSwitchTarget(getTmuxServer(), targetSession)
			if err == nil {
				err = switchOrAttachPane(paneTarget)
			}
		} else {
			err = switchOrAttach(targetSession)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "tmux-qs: %v\n", err)
			os.Exit(1)
		}
		return
	}

	// --print-config: dump the resolved config (after merging file + defaults)
	// as TOML to stdout. Parse errors are reported on stderr and exit with
	// code 2 so it slots into CI pipelines. The merged form is what the
	// running TUI actually uses, so this catches missing fields as well as
	// syntax errors.
	if printConfig {
		path := configFilePath()
		if path == "" {
			fmt.Fprintln(os.Stderr, "tmux-qs: no config file found (using built-in defaults)")
		}
		cfg, err := loadConfigForPrint()
		if err != nil {
			fmt.Fprintf(os.Stderr, "tmux-qs: %v\n", err)
			os.Exit(2)
		}
		if err := printResolvedConfig(cfg); err != nil {
			fmt.Fprintf(os.Stderr, "tmux-qs: %v\n", err)
			os.Exit(2)
		}
		return
	}

	// If we're inside tmux and no --server/--socket was passed
	// explicitly, inherit the active server so the picker can talk
	// to it. --all-servers overrides this — the user wants a union
	// view across every running server.
	if allServers {
		allServersMode = true
	} else if tmuxUsable && getTmuxServer().flag == "" {
		setTmuxServerFromEnv()
	}
	if handleOpeningPopupCloseRequest(closeOpeningPopup, lastSessionSwitch) {
		return
	}

	// --toggle: if a tmux-qs instance is already running (popup is open),
	// kill it and switch to the last session. Otherwise fall through to
	// the normal popup/TUI flow. Designed for binding to a single key
	// so the first press opens the picker and the second press dismisses
	// it and goes back to where you were.
	//
	// Four protections against double-press races (especially under
	// system lag, which widens every window in this code path):
	//   1. tryAcquireToggleLock serializes concurrent invocations —
	//      the second process sees the lock held and exits cleanly
	//      instead of racing the first.
	//   2. A client-scoped startup marker lets the popup child consume
	//      a close request that arrives before process discovery sees it.
	//   3. popupChildPIDs identifies the actual popup TUI child
	//      (via /proc/<pid>/environ reading TMUX_QS_POPUP=1) so we
	//      don't kill our own parent process and orphan the
	//      tmux display-popup machinery.
	//   4. If neither a previous session nor another client's session
	//      exists, keep the picker open instead of exiting with code 1.
	cfg := loadConfig()
	caps := getTmuxCapabilities(getTmuxServer())
	if toggle {
		if popup {
			backend := resolvePickerBackend(cfg, caps)
			res, err := backend.Toggle(PickerToggleRequest{
				Context:      currentPopupContext(),
				PopupSpec:    popupSpec,
				OpenSnippets: openSnippets,
				AllServers:   allServers,
			})
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			if res.Consumed {
				return
			}
		} else {
			if runToggle(popupSpec, popup) {
				return
			}
		}
		// decided to fall through to the normal picker flow
	}

	// Fast-path: --last, --back, --forward skip the TUI entirely.
	if lastSession {
		if err := lastSessionSwitch(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if visitBack {
		if err := visitStackBack(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if visitForward {
		if err := visitStackForward(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	// A plain invocation from an ordinary shell should return to the last
	// session directly. Keep explicit CLI invocations interactive so options
	// such as --no-popup and --all-servers retain their picker semantics. A
	// missing last-session cache falls through to the picker for first use.
	if shouldAutoAttachLastSession(os.Getenv("TMUX"), tmuxUsable, cliArgs) {
		if err := lastSessionSwitch(); err == nil {
			return
		}
	}

	// Mirror ~/bin/workspace guards: detach a leftover "popup" session and
	// bail out if this tmux client already owns a popup child. On Linux, popups
	// open in other attached clients are independent and do not block this one;
	// macOS/BSD retain the conservative process-wide fallback (see popup_child.go).
	if name, err := tmuxRunOut("display-message", "-p", "#S"); err == nil && name == "popup" {
		_ = tmuxRun("detach-client")
	}
	// The popup child skips the check: its parent already performed it and
	// may still be alive for a moment.
	if os.Getenv(popupEnv) == "" && len(popupChildPIDs(currentPopupClient())) > 0 {
		return
	}

	if popup {
		backend := resolvePickerBackend(cfg, caps)
		req := PickerOpenRequest{
			Context:      currentPopupContext(),
			PopupSpec:    popupSpec,
			OpenSnippets: openSnippets,
			AllServers:   allServers,
		}
		if err := backend.Open(req); err != nil {
			if errors.Is(err, errFallbackPopup) {
				if popErr := (&popupBackend{}).Open(req); popErr != nil {
					if !popupLaunchErrorIsRecoverable(popErr) {
						fmt.Fprintln(os.Stderr, popErr)
						os.Exit(1)
					}
				} else {
					return
				}
			} else if !popupLaunchErrorIsRecoverable(err) {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			// A stale/inaccessible tmux socket can pass the initial
			// probe but still reject display-popup. Keep the picker
			// usable in the current terminal in that case.
		} else {
			return
		}
	}

	// Detect the terminal background before Bubble Tea takes over stdin
	// (termenv in tmux never issues OSC queries, and lipgloss only does
	// its one-shot background probe lazily on first render — by then the
	// OSC 11 reply is unreadable). See theme.go.
	themeWatch := initTheme()

	// restoreLastView: when this is the default TUI invocation (no
	// fast-path flag and no explicit server/socket override), try to
	// resume the previous list state. We suppress restore when:
	//   - any fast-path flag is set (--last/--back/--forward/--toggle)
	//     — they skip the TUI entirely
	//   - --all-servers is set — last-view is single-server
	//   - --server/--socket is set — the user is targeting a different
	//     server than the one the cache was recorded against
	restoreLastView := !lastSession && !visitBack && !visitForward && !toggle && !allServers && !openSnippets && getTmuxServer().flag == ""

	// Bubble Tea owns terminal cursor positioning while the picker is open.
	// Background source loads log their timing, and writing those messages to
	// stderr moves the terminal cursor behind the renderer's back. In a tmux
	// popup this leaves stale rows on screen, which looks like duplicate list
	// entries. CLI errors are written explicitly above; discard diagnostic logs
	// only after the TUI is about to take over the terminal.
	silenceTUILogs()
	m := newModel(themeWatch, restoreLastView, vimEnabled, openSnippets)
	events := newWatchEventHub(context.Background())
	m.watchEvents = events
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	final, err := runPickerWithWatchEvents(p, events)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	// Persist the just-completed TUI's list state so a reopen within
	// 60s can resume it. We do this BEFORE the result handling below
	// so a successful save happens even when the user picks a
	// session (the picker is still "what they were looking at" up
	// until Enter). saveLastView is best-effort and swallows errors.
	if fm, ok := final.(model); ok {
		saveLastView(&fm)
	}

	resultCommand := final.(model).resultCommand
	resultServer := final.(model).resultServer
	if resultCommand != "" {
		if err := executeCommand(resultCommand); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if target := final.(model).resultEinkTarget; target != "" {
		oldSpec := getTmuxServer()
		if resultServer != "" {
			setTmuxServer(serverSpecForLabel(resultServer))
			defer func() { setTmuxServer(oldSpec) }()
		}
		if err := toggleEinkSession(target); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	target := final.(model).result
	paneID := final.(model).resultPaneID
	paneTarget := final.(model).resultPaneTarget
	openWithAgent := final.(model).openWithAgent
	selectedAgent := final.(model).selectedAgent
	resultHintPath := final.(model).resultHintPath
	if target == "" && paneTarget == "" {
		return
	}
	if final.(model).resultReadOnly {
		if err := viewReadOnlySession(target, serverSpecForLabel(resultServer), tmuxUsable); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	// In all-servers mode, the user picked a session from a
	// non-active server. Temporarily switch to it for the connect
	// call. Restored on exit via defer.
	if resultServer != "" {
		oldSpec := getTmuxServer()
		setTmuxServer(serverSpecForLabel(resultServer))
		defer func() { setTmuxServer(oldSpec) }()
	}
	var connectErr error
	if paneTarget != "" {
		connectErr = switchOrAttachPane(paneTarget)
	} else {
		connectErr = connect(target, paneID, openWithAgent, selectedAgent, resultHintPath)
	}
	if connectErr != nil {
		fmt.Fprintln(os.Stderr, connectErr)
		os.Exit(1)
	}
}

// shouldAutoAttachLastSession reports whether the default invocation should
// skip the picker when it starts outside a usable tmux client. A non-empty
// TMUX value is kept out of this path even when its socket is stale: those SSH
// sessions should retain the inline-picker fallback from tmuxEnvironmentUsable.
func shouldAutoAttachLastSession(tmuxEnv string, tmuxUsable bool, args []string) bool {
	return strings.TrimSpace(tmuxEnv) == "" && !tmuxUsable && len(args) == 0
}

// handleOpeningPopupCloseRequest handles a second toggle that arrives after
// display-popup starts but before its child is visible to process discovery.
// A brand-new tmux client has no previous session; switchLast then tries the
// most recently active other client's session. If neither exists, returning
// false keeps the popup child running as the picker instead of closing it.
func handleOpeningPopupCloseRequest(requested bool, switchLast func() error) bool {
	if !requested {
		return false
	}
	return switchLast() == nil
}

func silenceTUILogs() {
	log.SetOutput(io.Discard)
}

func popupLaunchErrorIsRecoverable(err error) bool {
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr)
}

// runToggle implements the --toggle behavior. It returns true when
// it consumed the toggle action (successfully closed an existing
// popup and either switched to the last session or decided to
// open the picker). It returns false when it explicitly wants the
// caller to fall through to the normal picker flow — either because
// no popup child was running, or because the switch-back failed and
// opening the picker is a better recovery than exiting 1.
//
// Four layers of defense against rapid M-q double-press under
// system lag:
//
//  1. tryAcquireToggleLock serializes invocations. The second
//     process sees the lock held and returns false, so the caller
//     opens the picker normally (which is the user's intent for
//     the second press anyway, given the picker is now gone).
//
//  2. A client-scoped startup marker lets the popup child consume a
//     close request that arrives before it is visible in the process list.
//     The first press never waits for PID discovery.
//
//  3. popupChildPIDs identifies the popup TUI child specifically
//     (via /proc/<pid>/environ reading TMUX_QS_POPUP=1) so we
//     don't kill our own parent process. Killing the parent
//     orphans the tmux display-popup machinery, leaving a
//     zombie popup window under lag.
//
//  4. lastSessionSwitch failure returns false instead of
//     os.Exit(1). Under lag the last-session file may not have
//     been written yet (the popup child is still being killed).
//     Falling through to open the picker is the right user
//     experience — pressing M-q again should still work.
func runToggle(popupSpec string, popup bool) bool {
	// Layer 1: flock. If another tmux-qs is already mid-toggle,
	// bail out and let the caller open the picker (or no-op if
	// it turns out the popup is still being torn down — the
	// next press will succeed).
	release, ok := tryAcquireToggleLock()
	if !ok {
		return false
	}
	defer release()

	// Layer 3: precise PID identification. On Linux we read
	// each candidate's environ to filter to popup children
	// only. On macOS/BSD we fall back to the unfiltered list
	// (the original behavior) since /proc isn't available.
	client := currentPopupClient()
	childPIDs := popupChildPIDs(client)
	if len(childPIDs) == 0 {
		// No popup child was running. Record the brief spawn window instead
		// of delaying every first press while polling for a PID. If a second
		// press arrives, the child consumes its close request on startup.
		if !beginToggleOpening(client) {
			return true
		}
		return false
	}

	// Send SIGTERM (default for `kill`) to each popup child.
	// We intentionally do NOT escalate to SIGKILL — Bubble
	// Tea's TUI exits on SIGTERM/SIGINT and writes
	// last-session and last-view caches on the way out. Sending
	// SIGKILL would skip that graceful shutdown and produce
	// the same stale-cache race we're trying to avoid.
	for _, pid := range childPIDs {
		_ = run("kill", strconv.Itoa(pid))
	}

	// Wait for the popup child to die so the last-session file
	// (if it existed) is finalized before we try to read it.
	// 200ms is enough for Bubble Tea's normal shutdown on a
	// healthy system; under lag we accept some staleness and
	// fall through.
	waitForPopupChildExit(childPIDs, 200*time.Millisecond)

	// Brief pause before reading the cache / falling through,
	// to let the OS finish reaping the zombie. 50ms is below
	// human perception but enough for the kernel.
	time.Sleep(50 * time.Millisecond)

	// Layer 4: graceful fallback. If the switch succeeds,
	// we're done. If it fails (no last-session, stale entry,
	// session was killed, etc.) we open the picker instead of
	// exiting 1 — the user's intent for the second press is
	// "give me the picker back", not "show me an error".
	if err := lastSessionSwitch(); err == nil {
		return true
	}
	// lastSessionSwitch failed. Fall through to the picker
	// so the user gets a working TUI rather than an error.
	// The picker's own alt+q handler can still close-and-
	// switch from there.
	_ = popupSpec
	_ = popup
	return false
}

// waitForPopupChildExit polls every 20ms (via `kill -0`) until
// every PID in childPIDs has exited or the deadline elapses. Uses
// `kill -0` rather than parsing /proc because it's the most
// portable signal: `kill -0 <pid>` returns 0 if the process is
// alive and non-zero if it has exited (or was never a process we
// could signal — both cases mean "we don't need to wait").
func waitForPopupChildExit(childPIDs []int, timeout time.Duration) {
	if len(childPIDs) == 0 {
		return
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		alive := false
		for _, pid := range childPIDs {
			err := syscall.Kill(pid, 0)
			if err == nil || errors.Is(err, syscall.EPERM) {
				alive = true
				break
			}
		}
		if !alive {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}
