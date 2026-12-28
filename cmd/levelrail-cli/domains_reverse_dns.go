package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runDomainsReverseDNS implements "domains reverse-dns <mail-host>".
func runDomainsReverseDNS(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: a88c579d58bf
	label := "domains reverse-dns"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	set := fs.String("set", "", "public address whose reverse record to set to the host name")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s domains reverse-dns <mail-host> [flags]\n\nCompares the reverse DNS of each server address with the host name.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	name := ""
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		name, args = args[0], args[1:]
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if name == "" {
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var res apiclient.ReverseDNS
	var err error
	if *set != "" {
		res, err = client.SetReverseDNS(ctx, *set, name)
	} else {
		res, err = client.GetReverseDNS(ctx, name)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		for _, a := range res.Addresses {
			_, _ = fmt.Fprintf(stdout, "%s reverse %q matches=%t resolves_back=%t %s\n", a.IP, a.Current, a.Matches, a.ForwardOK, a.Provider)
		}
	})
}
