package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/clistyle"
)

// homeIsTerminal is a variable so tests can reach the overview through run().
var homeIsTerminal = func(w io.Writer) bool { return writerIsTTY(w) }

// runHome is the bare invocation on a terminal. It prompts only to pick a Next command, when a person can answer.
func runHome(prog string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: cc90c2332805
	printLogo(stderr, lookupEnv, clistyle.LogoState{Context: clistyle.CtxHelp})
	p := func(format string, a ...any) { _, _ = fmt.Fprintf(stdout, format, a...) }
	st := collectStatus(prog, "", "", "", true, lookupEnv)
	p("%-10s %s (profile %s)\n", "Server", apiclient.ShownURL(st.APIURL), st.Profile)
	p("%-10s %s tui (apps, databases, deploys and logs, full screen)\n", "Browse", prog)
	if !st.Verified {
		who := "not verified"
		if !st.HasCredential {
			who = "not signed in"
		}
		p("%-10s %s\n%-10s %s\n%-10s %s\n", "Signed in", who, "Problem", st.Problem, "Next", st.NextCommand)
		if st.NextCommand != "" && homeCanPick(stdout) {
			return pickHomeNext(prog, []string{st.NextCommand}, stdout, stderr, lookupEnv)
		}
		return exitOK
	}
	p("%-10s %s (%s)\n", "Signed in", asciiName(st.Identity, statusNameWidth), asciiName(st.Kind, statusNameWidth))

	ctx, cancel := context.WithTimeout(context.Background(), statusConfigFromEnv(lookupEnv).timeout)
	defer cancel()
	client := NewClient(st.APIURL, resolveToken("", lookupEnv, prog, st.Profile))
	items, unread, err := attention.CollectReport(ctx, client)
	var next []string
	switch {
	case err != nil:
		p("%-10s unavailable (%s)\n", "Attention", statusReason(err))
		next = []string{prog + " doctor"}
	case len(items) == 0 && len(unread) > 0:
		p("%-10s nothing found, but not everything could be checked\n", "Attention")
		next = []string{prog + " attention", prog + " doctor"}
	case len(items) == 0:
		p("%-10s nothing, all systems healthy\n", "Attention")
		next = []string{prog + " ls", prog + " up"}
	default:
		p("%-10s %d item(s)\n", "Attention", len(items))
		for i, it := range items {
			if i >= statusUnhealthyN {
				p("  and %d more\n", len(items)-i)
				break
			}
			p("  %-8s %s: %s\n", it.Severity, asciiName(it.Subject, statusNameWidth), asciiName(it.Detail, statusWidth))
		}
		if cmd := strings.TrimSpace(items[0].Command); cmd != "" {
			next = []string{cmd}
		}
		next = append(next, prog+" attention")
	}
	if err == nil {
		for _, u := range unread {
			p("  Could not check: %s\n", asciiName(u.Error(), statusWidth))
		}
	}
	next = append(next, prog+" help")
	pick := homeCanPick(stdout)
	p("Next\n")
	for i, n := range next {
		if pick {
			p("  %d) %s\n", i+1, n)
		} else {
			p("  %s\n", n)
		}
	}
	if pick {
		return pickHomeNext(prog, next, stdout, stderr, lookupEnv)
	}
	return exitOK
}
