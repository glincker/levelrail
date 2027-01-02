package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runComposeClone copies a stack under a new name; --dry-run prints the plan only.
func runComposeClone(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: da34161a07bc
	var req apiclient.ComposeCloneRequest
	var envFile string
	var dryRun bool
	var policy composePolicyFlags
	cmd, code, ok := parseComposeCmd(prog, "compose clone", "compose clone <app> <new-name> [--domain-suffix S] [--copy-secrets] [--copy-data] [--relink-databases] [--env-file F] [--dry-run] "+composePolicyUsage, args, 2, stderr, lookupEnv, func(fs *flag.FlagSet) {
		policy.register(fs)
		fs.StringVar(&req.DomainSuffix, "domain-suffix", "", "give each domain of the copy this suffix on its first label; without it the copy has none")
		fs.BoolVar(&req.CopySecrets, "copy-secrets", false, "carry variables, secret values and generated passwords")
		fs.BoolVar(&req.CopyData, "copy-data", false, "copy volume data")
		fs.BoolVar(&req.RelinkDatabases, "relink-databases", false, "connect the copy to the same databases, not copies of them")
		fs.StringVar(&envFile, "env-file", "", composeEnvFileHelp)
		fs.BoolVar(&dryRun, "dry-run", false, "print the plan and change nothing")
	})
	if !ok {
		return code
	}
	if err := policy.validate(); err != nil {
		return reportError(stdout, stderr, cmd.json, err)
	}
	app := cmd.args[0]
	req.NewName = cmd.args[1]
	if req.DomainSuffix != "" {
		req.Domains = "suffix"
	}
	if envFile != "" {
		vars, err := readComposeVariables(envFile)
		if err != nil {
			return reportError(stdout, stderr, cmd.json, err)
		}
		req.Variables = vars
	}
	ctx := context.Background()
	if dryRun {
		plan, err := cmd.client.PreviewComposeClone(ctx, app, req)
		if err != nil {
			return reportError(stdout, stderr, cmd.json, fmt.Errorf("plan stack clone: %w", err))
		}
		return renderOrFail(stdout, stderr, cmd.of, plan, func() {
			for _, group := range []struct {
				label string
				names []apiclient.ComposeCloneName
			}{{"service", plan.Services}, {"volume", plan.Volumes}, {"domain", plan.Domains}} {
				for _, n := range group.names {
					_, _ = fmt.Fprintf(stdout, "%s %s -> %s\n", group.label, n.From, orDash(n.To))
				}
			}
			printComposeDatabaseLinks(stdout, plan.DatabaseLinks)
			for _, w := range plan.Warnings {
				_, _ = fmt.Fprintln(stdout, "warning: "+w)
			}
			for _, b := range plan.Blockers {
				_, _ = fmt.Fprintln(stdout, "blocked: "+b)
			}
		})
	}
	res, err := cmd.client.CloneComposeStack(policy.context(ctx), app, req)
	if err != nil {
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("clone stack: %w", err))
	}
	return renderOrFail(stdout, stderr, cmd.of, res, func() {
		if res.Status == "held" {
			_, _ = fmt.Fprintln(stdout, res.Message)
			return
		}
		_, _ = fmt.Fprintf(stdout, "cloned %s to %s\n", app, res.AppID)
	})
}

func printComposeDatabaseLinks(w io.Writer, links []apiclient.ComposeDatabaseLink) {
	for _, l := range links {
		_, _ = fmt.Fprintf(w, "database %s %s -> %s: %s\n", l.Service, l.EnvVar, l.Database, l.Action)
	}
}
