package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runTemplatesReconfigure shows an installed template's settings, or changes them.
func runTemplatesReconfigure(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 902578793ef1
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "templates reconfigure", "print the result as JSON to stdout and nothing else", stderr)
	var envs, domains repeatedFlag
	var dryRun bool
	fs.Var(&envs, "env", "KEY=VALUE setting to change, repeatable")
	fs.Var(&domains, "domain", "SERVICE=HOST domain to change, empty HOST removes it, repeatable")
	fs.BoolVar(&dryRun, "dry-run", false, "print the diff and change nothing")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s templates reconfigure <app> [--env K=V] [--domain SVC=HOST] [--dry-run]\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	// The app name comes first, so flags after it are still parsed.
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		if fs.Parse(args) == nil {
			fs.Usage()
		}
		return exitUsage
	}
	app := args[0]
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, code, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return code
	}
	req := apiclient.ReconfigureRequest{DryRun: dryRun, Env: map[string]string{}, Domains: map[string]string{}}
	for _, group := range []struct {
		values []string
		into   map[string]string
	}{{envs, req.Env}, {domains, req.Domains}} {
		for _, kv := range group.values {
			k, v, found := strings.Cut(kv, "=")
			if !found || k == "" {
				return reportError(stdout, stderr, jsonOut, newValidationError("expected NAME=VALUE"))
			}
			group.into[k] = v
		}
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	if len(envs) == 0 && len(domains) == 0 {
		form, err := client.GetReconfigureForm(ctx, app)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read template settings: %w", err))
		}
		return renderOrFail(stdout, stderr, of, form, func() {
			for _, f := range form.Fields {
				value := f.Value
				switch {
				case !f.Editable:
					value = "(edited by hand)"
				case f.Generated:
					value = "(generated)"
				case f.Secret:
					value = "(secret)"
				}
				_, _ = fmt.Fprintf(stdout, "env %s = %s\n", f.Key, value)
			}
			for _, d := range form.Domains {
				_, _ = fmt.Fprintf(stdout, "domain %s = %s\n", d.Service, orDash(d.Value))
			}
		})
	}
	res, err := client.ReconfigureTemplate(ctx, app, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("reconfigure %q: %w", app, err))
	}
	return renderOrFail(stdout, stderr, of, res, func() {
		if res.Status == "held" {
			_, _ = fmt.Fprintln(stdout, res.Message)
			return
		}
		for _, c := range res.Changes {
			_, _ = fmt.Fprintf(stdout, "%s: %s -> %s\n", c.Path, orDash(c.From), orDash(c.To))
		}
		if len(res.Changes) == 0 {
			_, _ = fmt.Fprintln(stdout, "nothing to change")
		} else if !res.Applied {
			_, _ = fmt.Fprintln(stdout, "dry run, nothing deployed")
		}
		for _, p := range res.Kept {
			_, _ = fmt.Fprintf(stdout, "kept your edit at %s\n", p)
		}
	})
}
