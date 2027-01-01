package main

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"strings"
)

// printAndOpen writes the addresses and opens the first browsable one from a terminal.
func printAndOpen(stdout, stderr io.Writer, of outputFlags, urls []string, printOnly bool) int {
	// ref: 9600703b2a8d
	return writeResult(stdout, stderr, of, urls, func() {
		_, _ = fmt.Fprintln(stdout, strings.Join(urls, "\n"))
		// Pipes and CI only want the text.
		if target := browsableURL(urls); target != "" && !printOnly && !ciMode && stdoutIsTerminal(stdout) {
			if err := launchURL(context.Background(), target); err == nil {
				_, _ = fmt.Fprintf(stderr, "opening %s\n", target)
			}
		}
	})
}

// runDashboardOpen implements "databases open" and "nodes open": the dashboard page of one resource.
func runDashboardOpen(prog, group, argLabel string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := group + " open"
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, label, "print the address as JSON to stdout and nothing else", stderr)
	printOnly := fs.Bool("print", false, "print the address without opening a browser")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s %s <%s> [--print] [flags]\n\nPrints the dashboard address and, on a terminal, opens it in your browser.\n\nFlags:\n", prog, label, argLabel))
	_, apiURLFlag, profileFlag, _, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, label, argLabel)
	if !ok {
		return exitUsage
	}
	base := strings.TrimRight(resolveAPIURL(apiURLFlag, lookupEnv, prog, resolveProfile(profileFlag, lookupEnv)), "/")
	return printAndOpen(stdout, stderr, of, []string{base + "/" + group + "/" + url.PathEscape(name)}, *printOnly)
}
