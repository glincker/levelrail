package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/clitree"
	"golang.org/x/term"
)

// contextConfirmFlag holds the value of the global --context-confirm flag for this run.
var contextConfirmFlag string

// contextGuardIsTTY is a variable so tests can fake a terminal on a plain reader.
var contextGuardIsTTY = func(r io.Reader) bool {
	f, ok := r.(*os.File)
	return ok && term.IsTerminal(int(f.Fd())) //nolint:gosec // a terminal file descriptor always fits an int
}

// localOnlyVerbs only edit files on this machine, so a protected context never gates them.
var localOnlyVerbs = map[string]bool{"config": true, "context": true, "profile": true, "alias": true, "theme": true, "bundle": true}

// readTopVerbs are the only first words that never change a server; every other command is guarded.
var readTopVerbs = map[string]bool{
	"list": true, "ls": true, "ps": true, "show": true, "get": true, "status": true, "logs": true, "doctor": true,
	"version": true, "help": true, "explain": true, "docs": true, "whoami": true, "completion": true, "prompt": true, "commands": true,
}

// readSubVerbs mark a read-only command inside a group; anything else in a group is guarded.
var readSubVerbs = map[string]bool{
	"list": true, "ls": true, "get": true, "show": true, "status": true, "logs": true, "describe": true, "history": true,
	"search": true, "inspect": true, "tree": true, "health": true, "metrics": true, "events": true, "usage": true,
	"lock-status": true, "fleet": true,
}

// leadingValueFlags take a value and may precede the verb; a leading flag not listed here is guarded.
var leadingValueFlags = map[string]bool{"--profile": true, "--context": true, "--api-url": true, "--token": true}

var leadingBoolFlags = map[string]bool{"--json": true, "--yes": true, "-y": true}

// extractContextConfirmFlag strips the global --context-confirm <name> (or =name) before dispatch.
func extractContextConfirmFlag(args []string) (remaining []string, name string) {
	remaining = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			remaining = append(remaining, args[i:]...)
			break
		}
		switch {
		case a == "--context-confirm" && i+1 < len(args):
			name = args[i+1]
			i++
		case strings.HasPrefix(a, "--context-confirm="):
			name = strings.TrimPrefix(a, "--context-confirm=")
		default:
			remaining = append(remaining, a)
		}
	}
	return remaining, name
}

// leadingScan skips the global flags before the verb. ok is false when one is unknown, because an
// unknown value flag could swallow the real verb and make a mutating command look like a read.
func leadingScan(args []string) (rest, profiles []string, ok bool) {
	i := 0
	for i < len(args) && strings.HasPrefix(args[i], "-") && args[i] != "-h" && args[i] != "--help" {
		name, val, inline := strings.Cut(args[i], "=")
		switch {
		case leadingValueFlags[name]:
			if !inline {
				if i+1 >= len(args) {
					return nil, profiles, false
				}
				i++
				val = args[i]
			}
			if name == "--profile" || name == "--context" {
				profiles = append(profiles, val)
			}
		case leadingBoolFlags[name] && !inline:
		default:
			return nil, profiles, false
		}
		i++
	}
	return args[i:], profiles, true
}

// isReadOnly walks the command tree from the verb: only an allow-listed verb, or an allow-listed
// sub-verb in a known group, is read-only. Anything the tree does not know is not.
func isReadOnly(words []string) bool {
	if len(words) == 0 {
		return false
	}
	if readTopVerbs[words[0]] {
		return true
	}
	cur, ok := clitree.Tree[words[0]]
	if !ok || cur == nil || len(cur.Subs) == 0 {
		return false
	}
	last := ""
	for cur != nil && len(cur.Subs) > 0 {
		words = words[1:]
		if len(words) == 0 || strings.HasPrefix(words[0], "-") {
			return false
		}
		next, known := cur.Subs[words[0]]
		if !known {
			return false
		}
		last, cur = words[0], next
	}
	return readSubVerbs[last]
}

// isGuardedInvocation fails closed: every command is guarded unless it is explicitly read-only or local.
func isGuardedInvocation(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "-h" || a == "--help" || a == "--dry-run" || a == "--dry-run=true" {
			return false
		}
	}
	rest, _, ok := leadingScan(args)
	if !ok {
		return true
	}
	if len(rest) == 0 || localOnlyVerbs[rest[0]] {
		return false
	}
	return !isReadOnly(rest)
}

func hasYesArg(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		switch a {
		case "--yes", "-y", "-yes", "--yes=true":
			return true
		}
	}
	return false
}

// activeContextNames lists every profile this run may target: leading --profile or --context, any
// --profile later on, else the env or saved current context. Guarding all of them survives flag order.
func activeContextNames(args []string, lookupEnv func(string) (string, bool)) []string {
	_, names, _ := leadingScan(args)
	for i, a := range args {
		if a == "--" {
			break
		}
		if a == "--profile" && i+1 < len(args) {
			names = append(names, args[i+1])
		} else if v, ok := strings.CutPrefix(a, "--profile="); ok {
			names = append(names, v)
		}
	}
	if len(names) == 0 {
		names = append(names, resolveProfile("", lookupEnv))
	}
	return names
}

// guardProtectedContext refuses any command that is not read-only on a protected context unless the user types its name,
// or a script passes --yes with --context-confirm <name>. Unprotected contexts are never touched.
func guardProtectedContext(prog string, args []string, confirm string, lookupEnv func(string) (string, bool), stdin io.Reader, stderr io.Writer) error {
	if !isGuardedInvocation(args) || wantsHelp(args) {
		return nil
	}
	name := ""
	for _, n := range activeContextNames(args, lookupEnv) {
		if sc, _ := apiclient.ReadContext(prog, n); sc.Protected {
			name = n
			break
		}
	}
	if name == "" {
		return nil
	}
	interactive := !ciMode && contextGuardIsTTY(stdin)
	if confirm != "" {
		if confirm != name {
			return newValidationError("--context-confirm %q does not match the active context %q", confirm, name)
		}
		if interactive || hasYesArg(args) {
			return nil
		}
		return newValidationError("context %q is protected: non-interactive runs need --yes --context-confirm %s", name, name)
	}
	if !interactive {
		return newValidationError("context %q is protected: pass --yes --context-confirm %s to run %q without a terminal", name, name, strings.Join(args[:min(len(args), 3)], " "))
	}
	_, _ = fmt.Fprintf(stderr, "Context %q is protected. Type %q to run \"%s\": ", name, name, strings.Join(args[:min(len(args), 3)], " "))
	line, _ := bufio.NewReader(stdin).ReadString('\n')
	if strings.TrimSpace(line) != name {
		return newValidationError("cancelled: the typed name did not match context %q", name)
	}
	return nil
}
