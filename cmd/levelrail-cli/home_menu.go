package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/attention"
)

// Variables so tests can stand in for a person, the runner and the confirm prompt.
var (
	homeCanPick = func(stdout io.Writer) bool {
		return !ciMode && !errorsAsJSON && writerIsTTY(stdout) && stdinSourceIsTerminal()
	}
	homeConfirm = func(question string, stderr io.Writer) error {
		return confirmAction(stdinSource, stderr, question, false, "the command itself")
	}
	// homeRun is nil outside tests; naming run here would be an initialization cycle.
	homeRun func(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int
)

// homeReadOnly lists the commands that run without a confirm; anything else is treated as changing state.
var homeReadOnly = []struct {
	words string
	args  int
}{
	{"help", 0},
	{"ls", 0},
	{"attention", 0},
	{"doctor", 0},
	{"apps diagnose", 1},
	{"nodes get", 1},
	{"databases get", 1},
	{"domains diagnose", 1},
	{"errors causes", 0},
	{"mail delivery", 0},
	{"mail cert status", 0},
	{"tokens list", 0},
	{"invites list", 0},
	{"upgrade --check", 0},
}

// homeArgv turns a suggested command into a fixed argv. Commands can carry server names,
// so only plain words for a known verb pass: no quoting is ever interpreted.
func homeArgv(prog, command string) ([]string, bool) {
	// ref: f3ccac5db3b9
	fields := strings.Fields(command)
	if len(fields) < 2 || (fields[0] != prog && fields[0] != attention.ClientCommand) {
		return nil, false
	}
	args := fields[1:]
	for _, a := range args {
		if a != attention.ShellArg(a) && !strings.Contains(a, "=") {
			return nil, false
		}
		if strings.ContainsAny(a, "'\"\\`$;&|<>(){}*?!#") {
			return nil, false
		}
	}
	if args[0] != "help" && !isKnownVerb(args[0]) {
		return nil, false
	}
	return args, true
}

func homeIsReadOnly(args []string) bool {
	for _, r := range homeReadOnly {
		words := strings.Fields(r.words)
		if len(args) != len(words)+r.args || strings.Join(args[:len(words)], " ") != r.words {
			continue
		}
		flagged := false
		for _, a := range args[len(words):] {
			flagged = flagged || strings.HasPrefix(a, "-")
		}
		if !flagged {
			return true
		}
	}
	return false
}

// readHomeChoice reads one line without buffering, so a following confirm still sees its input.
func readHomeChoice(in io.Reader) string {
	var b strings.Builder
	one := make([]byte, 1)
	for b.Len() < 32 {
		n, err := in.Read(one)
		if n > 0 {
			if one[0] == '\n' {
				break
			}
			b.WriteByte(one[0])
		}
		if err != nil {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

// pickHomeNext asks for one of the numbered commands and runs it; empty Enter exits.
func pickHomeNext(prog string, commands []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	_, _ = fmt.Fprintf(stderr, "Run which one? [1-%d, Enter to exit] ", len(commands))
	choice := readHomeChoice(stdinSource)
	if choice == "" {
		return exitOK
	}
	n, err := strconv.Atoi(choice)
	if err != nil || n < 1 || n > len(commands) {
		_, _ = fmt.Fprintln(stderr, "Not one of the choices.")
		return exitOK
	}
	args, ok := homeArgv(prog, commands[n-1])
	if !ok {
		_, _ = fmt.Fprintln(stderr, "That one cannot be run from here; copy it and run it yourself.")
		return exitOK
	}
	if !homeIsReadOnly(args) {
		if err := homeConfirm("Run "+commands[n-1], stderr); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitOK
		}
	}
	if homeRun != nil {
		return homeRun(prog, args, stdout, stderr, lookupEnv)
	}
	return run(prog, args, stdout, stderr, lookupEnv)
}
