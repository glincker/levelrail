package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runNodesAddresses(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 7d16750b88ce
	fs, tokenP, urlP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "nodes addresses", "print the register as JSON to stdout and nothing else", stderr)
	conflictsOnly := fs.Bool("conflicts", false, "show only addresses and ports claimed twice")
	token, apiURL, profile, jsonOut, of, code, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, urlP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return code
	}
	client := apiClientFromFlags(prog, apiURL, token, profile, lookupEnv)
	reg, err := client.GetNetworkRegister(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get address register: %w", err))
	}
	free := func(a apiclient.RegisterAddress) bool { return !a.Conflict }
	freePort := func(p apiclient.RegisterPort) bool { return !p.Conflict }
	conflicted := slices.ContainsFunc(reg.Addresses, func(a apiclient.RegisterAddress) bool { return a.Conflict }) ||
		slices.ContainsFunc(reg.Ports, func(p apiclient.RegisterPort) bool { return p.Conflict })
	if *conflictsOnly {
		reg.Addresses = slices.DeleteFunc(reg.Addresses, free)
		reg.Ports = slices.DeleteFunc(reg.Ports, freePort)
	}
	if err := renderResult(stdout, of.Format, of.Query, reg, func() { printNetworkRegister(stdout, reg) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if conflicted {
		// 2, so a script can tell a conflict from a usage error.
		return exitValidation
	}
	return exitOK
}

func printNetworkRegister(out io.Writer, reg apiclient.NetworkRegister) {
	if len(reg.Addresses) == 0 && len(reg.Ports) == 0 {
		_, _ = fmt.Fprintln(out, "nothing to show")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ADDRESS\tSCOPE\tSOURCE\tOWNER\tCONFLICT")
	for _, a := range reg.Addresses {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%t\n", a.Address, a.Scope, strings.Join(a.Sources, ","), strings.Join(a.Owners, ","), a.Conflict)
	}
	_, _ = fmt.Fprintln(tw, "\nSERVER\tPORT\tAPP\tCONFLICT")
	for _, p := range reg.Ports {
		_, _ = fmt.Fprintf(tw, "%s\t%d/%s\t%s\t%t\n", dashIfEmpty(p.Server), p.Port, p.Protocol, p.App, p.Conflict)
	}
	_ = tw.Flush()
}
