package main

import (
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/cliupdate"
)

// unknownErrorBlock renders a mistyped command as error, why and next. args is the typed
// words from the unknown one on; path is the group it was typed under (nil at the top level).
func unknownErrorBlock(w io.Writer, prog string, path, args []string) string {
	return unknownErrorBlockMsg(w, prog, path, args, "")
}

// unknownErrorBlockMsg keeps a handler's own wording as the error line when msg is set.
func unknownErrorBlockMsg(w io.Writer, prog string, path, args []string, msg string) string {
	older := cliOlderThanServer(prog, rawLookupEnv)
	var hint string
	if len(path) == 0 {
		hint = unknownCommandHint(prog, args, !older)
	} else {
		hint = unknownVerbHintOpt(prog, path, args[0], !older)
	}
	why, next := splitHintLines(hint)
	if older {
		// A newer server explains a missing command better than a guess at a typo.
		// Package managed and app installs are told their manager's command.
		exe, _ := updateExePath()
		line := "this CLI is older than the server, run " + cliupdate.UpgradeCommand(cliupdate.DetectMethod(exe, rawLookupEnv), prog)
		if why != "" {
			line += "; " + why
		}
		why = line
	}
	if why == "" {
		why = "no command with that name"
	}
	if msg == "" {
		msg = fmt.Sprintf("unknown command %q", args[0])
		if len(path) > 0 {
			msg += fmt.Sprintf(" for %q", prog+" "+strings.Join(path, " "))
		}
	}
	st := errorStyler(w, errorsAsJSON)
	return errorHeadLine(st, msg) + errorTailLines(st, why, next)
}

// cliOlderThanServer reads only the cached server version; it never makes a request.
func cliOlderThanServer(prog string, lookupEnv func(string) (string, bool)) bool {
	if lookupEnv == nil {
		return false
	}
	v := evaluateSkew(localVersionInfo().Version, cachedServerVersion(prog, lookupEnv), skewMinorWindow)
	return v == skewWarn || v == skewNotice
}

// rewriteLegacyUnknown turns the per-group "prog group: unknown subcommand" line a handler
// wrote into the shared format. Text after that line (usage) is kept.
func rewriteLegacyUnknown(w io.Writer, prog string, p []byte) []byte {
	if !strings.Contains(string(p), ": unknown ") {
		return p
	}
	re := regexp.MustCompile(`^` + regexp.QuoteMeta(prog) + `(?: ([a-z0-9][a-z0-9 -]*))?: unknown (?:([a-z0-9][a-z0-9 -]*?) )?(?:sub)?command "([^"]*)"[^\n]*\n?`)
	m := re.FindSubmatchIndex(p)
	if m == nil {
		return p
	}
	var path []string
	for _, g := range [][2]int{{2, 3}, {4, 5}} {
		if m[g[0]] >= 0 {
			path = append(path, strings.Fields(string(p[m[g[0]]:m[g[1]]]))...)
		}
	}
	got := string(p[m[6]:m[7]])
	line := strings.TrimSuffix(string(p[:m[1]]), "\n")
	line = strings.TrimPrefix(strings.TrimPrefix(line, prog+": "), prog+" ")
	out := unknownErrorBlockMsg(w, prog, path, []string{got}, line)
	return append([]byte(out), p[m[1]:]...)
}
