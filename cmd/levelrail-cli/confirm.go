package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// nonInteractiveFlags are the global spellings of "never prompt": --no-input and its alias --non-interactive.
var nonInteractiveFlags = map[string]bool{"--no-input": true, "--non-interactive": true}

// hasNonInteractiveFlag reports a global --no-input or --non-interactive before any "--", for code that runs before run() parses flags.
func hasNonInteractiveFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if nonInteractiveFlags[a] {
			return true
		}
	}
	return false
}

// extractNoInputFlag strips the global --no-input (or --non-interactive), which turns on CI mode so nothing prompts.
func extractNoInputFlag(args []string) (remaining []string, set bool) {
	remaining = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			remaining = append(remaining, args[i:]...)
			break
		}
		if nonInteractiveFlags[args[i]] {
			set = true
			continue
		}
		remaining = append(remaining, args[i])
	}
	return remaining, set
}

// confirmOnTerminal asks before a delete only when someone can answer, so scripts
// that already run these commands without --yes keep working.
func confirmOnTerminal(stdin io.Reader, stderr io.Writer, question string, yes bool) error {
	f, ok := stdin.(*os.File)
	if yes || ciMode || !ok || !term.IsTerminal(int(f.Fd())) { //nolint:gosec // a terminal file descriptor always fits an int
		return nil
	}
	return confirmAction(stdin, stderr, question, false, "--yes")
}

// confirmAction is the one confirm rule: --yes skips it, CI mode or a non-terminal stdin
// fails fast naming the flag, otherwise the user is asked y/N on stderr.
func confirmAction(stdin io.Reader, stderr io.Writer, question string, yes bool, yesFlag string) error { //nolint:unparam // the flag name is part of the error message
	if yes {
		return nil
	}
	if f, ok := stdin.(*os.File); ciMode || !ok || !term.IsTerminal(int(f.Fd())) { //nolint:gosec // a terminal file descriptor always fits an int
		return newValidationError("%s needs confirmation but input is disabled: pass %s", question, yesFlag)
	}
	if !askYes(bufio.NewReader(stdin), stderr, question+"?") {
		return newValidationError("cancelled")
	}
	return nil
}

// typedLine reads an answer after showing everything the pager still holds.
func typedLine(in *bufio.Reader) (string, error) {
	activePager.release()
	return in.ReadString('\n')
}

// readTyped is typedLine for a reader that is not buffered yet.
func readTyped(r io.Reader) (string, error) { return typedLine(bufio.NewReader(r)) }

// readHidden reads a password after showing everything the pager still holds.
func readHidden(fd int) ([]byte, error) {
	activePager.release()
	return term.ReadPassword(fd)
}

// askYes writes the question and reads one answer, the default is no. Callers decide whether asking is allowed.
func askYes(in *bufio.Reader, stderr io.Writer, question string) bool {
	activePager.release()
	_, _ = fmt.Fprintf(stderr, "%s [y/N] ", question)
	line, _ := in.ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "y" || a == "yes"
}
