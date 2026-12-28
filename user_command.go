package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// Values for UserCommandConfig.Open.
const (
	commandOpenWindow     = "window"
	commandOpenSplit      = "split"
	commandOpenPopup      = "popup"
	commandOpenBackground = "background"
)

// runnable reports whether the entry can be listed in the Commands source.
func (c UserCommandConfig) runnable() bool {
	return c.Name != "" && (c.Cmd != "" || len(c.Argv) > 0)
}

// commandPlaceholders are the placeholders user commands and templates may
// reference, in the order they are tried at each position.
var commandPlaceholders = []string{"{session}", "{path}"}

// shellPlainValue reports whether a value can be inserted into a shell command
// line as is. Values that pass are left untouched so configs that worked
// before quoting was added keep producing the same command line.
func shellPlainValue(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune("_@%+=:,./~-", r):
		default:
			return false
		}
	}
	return true
}

// substituteShellPlaceholders replaces {session} and {path} in a POSIX shell
// command line so each value stays one word: a session path containing spaces
// or shell operators can neither split into extra arguments nor run as code.
// The quoting follows the context the placeholder was written in, so configs
// that already wrap a placeholder in single or double quotes stay correct.
func substituteShellPlaceholders(command, session, path string) string {
	values := map[string]string{"{session}": session, "{path}": path}
	const (
		unquoted = iota
		single
		double
	)
	state := unquoted
	var b strings.Builder
	for i := 0; i < len(command); {
		matched := false
		for _, name := range commandPlaceholders {
			if !strings.HasPrefix(command[i:], name) {
				continue
			}
			value := values[name]
			switch state {
			case single:
				b.WriteString(strings.ReplaceAll(value, "'", `'\''`))
			case double:
				for _, r := range value {
					if strings.ContainsRune("\\\"$`", r) {
						b.WriteByte('\\')
					}
					b.WriteRune(r)
				}
			default:
				if shellPlainValue(value) {
					b.WriteString(value)
				} else {
					b.WriteString(shellQuote(value))
				}
			}
			i += len(name)
			matched = true
			break
		}
		if matched {
			continue
		}
		ch := command[i]
		switch state {
		case single:
			if ch == '\'' {
				state = unquoted
			}
		case double:
			if ch == '\\' && i+1 < len(command) {
				b.WriteByte(ch)
				i++
				ch = command[i]
			} else if ch == '"' {
				state = unquoted
			}
		default:
			switch ch {
			case '\\':
				if i+1 < len(command) {
					b.WriteByte(ch)
					i++
					ch = command[i]
				}
			case '\'':
				state = single
			case '"':
				state = double
			}
		}
		b.WriteByte(ch)
		i++
	}
	return b.String()
}

// replacePlaceholders substitutes placeholders in a value that is never parsed
// by a shell (an argv element or a working directory), so no quoting applies.
func replacePlaceholders(value, session, path string) string {
	return strings.NewReplacer("{session}", session, "{path}", path).Replace(value)
}

// userProgram is a [[command]] argv entry with its placeholders resolved.
type userProgram struct {
	argv []string
	cwd  string
	open string
	keep bool
}

func resolveUserProgram(c UserCommandConfig, session, path string) (userProgram, error) {
	p := userProgram{keep: c.Keep}
	switch open := strings.ToLower(strings.TrimSpace(c.Open)); open {
	case "":
		p.open = commandOpenWindow
	case commandOpenWindow, commandOpenSplit, commandOpenPopup, commandOpenBackground:
		p.open = open
	default:
		return p, fmt.Errorf("command %q: unknown open %q (want window, split, popup or background)", c.Name, c.Open)
	}
	for _, arg := range c.Argv {
		p.argv = append(p.argv, replacePlaceholders(arg, session, path))
	}
	if len(p.argv) == 0 || strings.TrimSpace(p.argv[0]) == "" {
		return p, fmt.Errorf("command %q: argv needs a program name", c.Name)
	}
	p.argv[0] = expandPath(p.argv[0])
	cwd := c.Cwd
	if strings.TrimSpace(cwd) == "" {
		cwd = "{path}"
	}
	p.cwd = expandPath(replacePlaceholders(cwd, session, path))
	return p, nil
}

// tmuxDirectArgv returns argv in the form tmux executes without a shell. tmux
// hands a single argument to the default shell as a command line, so a lone
// program name goes through env(1), which execs it unparsed.
func tmuxDirectArgv(argv []string) []string {
	if len(argv) == 1 {
		return []string{"env", argv[0]}
	}
	return argv
}

// userProgramTmuxArgs builds the tmux command that starts the program in a new
// window, split or popup. pane is the pane the picker was opened from, when it
// is known; a split must name it because a popup is not a pane.
func userProgramTmuxArgs(p userProgram, pane string) []string {
	var args []string
	switch p.open {
	case commandOpenSplit:
		args = []string{"split-window"}
		if pane != "" {
			args = append(args, "-t", pane)
		}
		if p.cwd != "" {
			args = append(args, "-c", p.cwd)
		}
	case commandOpenPopup:
		args = []string{"display-popup"}
		if !p.keep {
			args = append(args, "-E")
		}
		if p.cwd != "" {
			args = append(args, "-d", p.cwd)
		}
	default:
		args = []string{"new-window"}
		if p.cwd != "" {
			args = append(args, "-c", p.cwd)
		}
	}
	args = append(args, "--")
	args = append(args, tmuxDirectArgv(p.argv)...)
	if p.keep && p.open != commandOpenPopup {
		// Same tmux invocation, so the option is set before the server can
		// notice that a short-lived program has already exited.
		args = append(args, ";", "set-option", "-p", "remain-on-exit", "on")
	}
	return args
}

// launchUserProgram starts a [[command]] argv entry directly, without a shell.
func launchUserProgram(c UserCommandConfig, session, path string) error {
	p, err := resolveUserProgram(c, session, path)
	if err != nil {
		return err
	}
	if p.open == commandOpenBackground {
		return startDetached(p)
	}
	inTmux := os.Getenv("TMUX") != ""
	inPopup := os.Getenv(popupEnv) == "1"
	// Outside tmux there is nothing to open, and tmux refuses a second popup
	// while the picker's own popup is up: run on this terminal instead.
	if !inTmux || (p.open == commandOpenPopup && inPopup) {
		return runForeground(p, inTmux)
	}
	args := userProgramTmuxArgs(p, strings.TrimSpace(os.Getenv(popupPaneEnv)))
	if p.open == commandOpenPopup {
		full := append([]string{"tmux"}, tmuxArgs()...)
		cmd := exec.Command(full[0], append(full[1:], args...)...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return runTmuxPopup(cmd)
	}
	return tmuxRun(args...)
}

func userProgramCmd(p userProgram) *exec.Cmd {
	cmd := exec.Command(p.argv[0], p.argv[1:]...)
	if p.cwd != "" {
		if st, err := os.Stat(p.cwd); err == nil && st.IsDir() {
			cmd.Dir = p.cwd
		}
	}
	return cmd
}

func startDetached(p userProgram) error {
	cmd := userProgramCmd(p)
	// Own session: closing the picker's popup must not hang up the program.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return &cmdError{cmd: strings.Join(p.argv, " "), err: err}
	}
	return cmd.Process.Release()
}

func runForeground(p userProgram, pauseAfter bool) error {
	cmd := userProgramCmd(p)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	if p.keep && pauseAfter {
		// The picker's popup closes with this process; hold it so the
		// program's output can be read. Enter is the gamepad's A button.
		status := "done"
		if err != nil {
			status = err.Error()
		}
		fmt.Fprintf(os.Stderr, "\n[%s: %s — press Enter to close]", p.argv[0], status)
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		return nil
	}
	if err != nil {
		return &cmdError{cmd: strings.Join(p.argv, " "), err: err}
	}
	return nil
}
