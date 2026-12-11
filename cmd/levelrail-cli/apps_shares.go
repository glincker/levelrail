package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"slices"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsShares dispatches the network share verbs of one app.
func runAppsShares(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 95c4483d42dc
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsSharesUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsSharesUsage(prog))
		return exitOK
	case "list", "attach", "detach", "check":
		return runAppsSharesVerb(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps shares subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsSharesUsage(prog))
		return exitUsage
	}
}

func appsSharesUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps shares list <app> [flags]     network shares attached to an app, with mount status
  %[1]s apps shares attach <app> --name NAME --share SHARE --path PATH [--subpath DIR] [--read-only] [--force]
  %[1]s apps shares detach <app> --name NAME [flags]
  %[1]s apps shares check <app> [flags]    mount every share on the app's node now and report the result

SHARE is a registered share's name or id (see "%[1]s network-shares list").
A change applies at the next deploy or restart.
`, prog)
}

func runAppsSharesVerb(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "apps shares " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the attached shares as JSON to stdout and nothing else", stderr)
	var req apiclient.AppShareRequest
	var force bool
	if verb == "attach" || verb == "detach" {
		fs.StringVar(&req.Name, "name", "", "name of this mount on the app (required)")
	}
	if verb == "attach" {
		attachShareFlags(fs, &req, &force)
	}
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s <app> [flags]\n\nFlags:\n", prog, label)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	app, ok := requireOneArg(fs, stderr, prog, label, "app name")
	if !ok {
		return exitUsage
	}
	if (verb == "detach" && req.Name == "") || (verb == "attach" && (req.Name == "" || req.Share == "" || req.ContainerPath == "")) {
		_, _ = fmt.Fprintf(stderr, "%s: %s is missing a required flag\n\n", prog, label)
		fs.Usage()
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := runShareCall(context.Background(), client, verb, app, req, force)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s on app %q: %w", label, app, err))
	}
	code := writeScheduledTaskResult(stdout, stderr, of, res, func() { printAppShares(stdout, res.Mounts) })
	if code == exitOK && verb == "check" && slices.ContainsFunc(res.Mounts, func(m apiclient.AppShareResource) bool { return m.Status == "error" }) {
		return exitCheckFailed
	}
	return code
}

func attachShareFlags(fs *flag.FlagSet, req *apiclient.AppShareRequest, force *bool) {
	fs.StringVar(&req.Share, "share", "", "registered network share name or id (required)")
	fs.StringVar(&req.ContainerPath, "path", "", "absolute mount path inside the container (required)")
	fs.StringVar(&req.Subpath, "subpath", "", "folder inside the share to mount instead of its root")
	fs.BoolVar(&req.ReadOnly, "read-only", false, "mount read-only")
	fs.BoolVar(force, "force", false, "allow mounting under a database data directory")
}

// runShareCall performs the verb; attach and detach rewrite the whole set.
func runShareCall(ctx context.Context, client *apiclient.Client, verb, app string, req apiclient.AppShareRequest, force bool) (apiclient.AppSharesResponse, error) {
	if verb == "check" {
		return client.CheckAppShares(ctx, app)
	}
	current, err := client.ListAppShares(ctx, app)
	if err != nil || verb == "list" {
		return current, err
	}
	set := apiclient.SetAppSharesRequest{Mounts: []apiclient.AppShareRequest{}, Force: force || verb == "detach"}
	found := false
	for _, m := range current.Mounts {
		if m.Name == req.Name {
			found = true
			continue
		}
		// Rows already attached were accepted once, so a database path needs no new force.
		set.Mounts = append(set.Mounts, apiclient.AppShareRequest{Name: m.Name, Share: m.ShareID, ContainerPath: m.ContainerPath, Subpath: m.Subpath, ReadOnly: m.ReadOnly})
	}
	switch {
	case verb == "attach" && found:
		return current, newValidationError("share mount %q already exists on app %q", req.Name, app)
	case verb == "attach":
		set.Mounts = append(set.Mounts, req)
	case !found:
		return current, newValidationError("share mount %q not found on app %q", req.Name, app)
	}
	return client.SetAppShares(ctx, app, set)
}

func printAppShares(out io.Writer, mounts []apiclient.AppShareResource) {
	if len(mounts) == 0 {
		_, _ = fmt.Fprintln(out, "network shares: none")
		return
	}
	for _, m := range mounts {
		source := m.Share
		if m.Subpath != "" {
			source += "/" + m.Subpath
		}
		mode := "rw"
		if m.ReadOnly {
			mode = "ro"
		}
		_, _ = fmt.Fprintf(out, "%s  %s -> %s  %s  %s\n", m.Name, source, m.ContainerPath, mode, m.Status)
		if m.Error != "" {
			_, _ = fmt.Fprintf(out, "    %s\n", m.Error)
		}
	}
}
