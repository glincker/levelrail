package main

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runDomainsExplain(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: ef778b5e8e21
	var path, method string
	inv, code, ok := parsePolicyCall(prog, args, stderr, lookupEnv, policyCmdSpec{
		label: "domains explain", argsHelp: "<app> <domain>",
		summary: "Shows why a request goes where it does, in ingress order, and warns about\nforwarders that can never match. Rules that require a request header are skipped.",
		define: func(fs *flag.FlagSet) {
			fs.StringVar(&path, "path", "/", "request path")
			fs.StringVar(&method, "method", "GET", "request method")
		},
	})
	if !ok {
		return code
	}
	res, err := inv.client.PreviewDomainPolicies(bg(), inv.app, inv.domain, apiclient.PolicyPreviewRequest{Method: strings.ToUpper(method), Path: path})
	if err != nil {
		return reportError(stdout, stderr, inv.jsonOut, fmt.Errorf("explain domain %q: %w", inv.domain, err))
	}
	return writeResult(stdout, stderr, inv.of, res, func() {
		for _, s := range res.Steps {
			_, _ = fmt.Fprintf(stdout, "%s: %s\n", s.Stage, s.Outcome)
		}
		for _, w := range res.Warnings {
			_, _ = fmt.Fprintf(stdout, "warning: %s\n", w)
		}
		for _, e := range res.Errors {
			_, _ = fmt.Fprintf(stdout, "error: %s %s\n", e.Field, e.Message)
		}
	})
}
