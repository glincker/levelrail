package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runDomainsAttach(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 5e31d96c27cb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains attach", "print the result as JSON to stdout and nothing else", stderr)
	app := fs.String("app", "", "app name to attach the hostname to")
	target := fs.String("target", "server_ip", "where the record points: server_ip, tunnel or custom")
	custom := fs.String("custom-target", "", "IP address or hostname for --target custom")
	tunnel := fs.String("tunnel", "", "tunnel id for --target tunnel")
	proxied := fs.Bool("proxied", false, "proxy the record through Cloudflare")
	dry := fs.Bool("dry-run", false, "show the plan without changing anything")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s domains attach --app <name> [--target server_ip|tunnel|custom] [flags] <hostname>\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 1 || *app == "" {
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	req := apiclient.DomainAttachRequest{AppID: *app, Hostname: fs.Arg(0), Target: *target, CustomTarget: *custom, TunnelID: *tunnel, DryRun: *dry}
	if *proxied {
		req.Proxied = proxied
	}
	res, err := client.AttachDomain(context.Background(), req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("attach domain: %w", err))
	}
	return printStepsResult(stdout, stderr, of, res)
}

func runDomainsDetach(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains detach", "print the result as JSON to stdout and nothing else", stderr)
	app := fs.String("app", "", "app name to detach the hostname from")
	removeDNS := fs.Bool("remove-dns", false, "also delete the DNS records Levelrail created for it")
	force := fs.Bool("force", false, "with --remove-dns, also delete records Levelrail did not create (needs step-up)")
	dry := fs.Bool("dry-run", false, "show the plan without changing anything")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s domains detach --app <name> [--remove-dns] [flags] <hostname>\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 1 || *app == "" {
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.DetachDomain(context.Background(), apiclient.DomainDetachRequest{AppID: *app, Hostname: fs.Arg(0), RemoveDNS: *removeDNS, Force: *force, DryRun: *dry})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("detach domain: %w", err))
	}
	return printStepsResult(stdout, stderr, of, res)
}

func printStepsResult(stdout, stderr io.Writer, of outputFlags, res apiclient.DomainStepsResult) int {
	err := renderResult(stdout, of.Format, of.Query, res, func() {
		_, _ = fmt.Fprintf(stdout, "%v: %v\n", res["hostname"], res["status"])
		if steps, ok := res["steps"].([]any); ok {
			for _, s := range steps {
				if m, ok := s.(map[string]any); ok {
					_, _ = fmt.Fprintf(stdout, "  %v\t%v\t%v\n", m["id"], m["status"], m["detail"])
				}
			}
		}
	})
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
