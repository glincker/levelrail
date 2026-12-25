package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsGuestLinkUsage(prog string) string {
	// ref: e634e72fbb33
	return fmt.Sprintf(`Usage:
  %[1]s apps guest-link list <name> [flags]                                    list the app's guest links
  %[1]s apps guest-link create <name> --label WHO --expires-in 24h [flags]     invite someone, prints the link once
  %[1]s apps guest-link revoke <name> --id ID [flags]                          end a link and its sessions

A guest link opens one app that has sign-in turned on. It gives no dashboard access.
Add --preview N to any of the three to work on the guest links of pull request N's preview.

%[2]s`, prog, commonFlagsHelp)
}

// runAppsGuestLink dispatches "apps guest-link list|create|revoke".
func runAppsGuestLink(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsGuestLinkUsage(prog))
		return exitUsage
	}
	verb := args[0]
	switch verb {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsGuestLinkUsage(prog))
		return exitOK
	case "list", "create", "revoke":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps guest-link subcommand %q\n\n", prog, verb)
		_, _ = fmt.Fprint(stderr, appsGuestLinkUsage(prog))
		return exitUsage
	}
	label := "apps guest-link " + verb
	var who, expires, id *string
	var pr *int
	c, code, ok := parseCLICall(prog, label, appsGuestLinkUsage(prog), args[1:], stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		pr = fs.Int("preview", 0, "pull request number: act on that preview's guest links")
		switch verb {
		case "create":
			who = fs.String("label", "", "who the link is for")
			expires = fs.String("expires-in", "", "how long it works, for example 24h or 7d")
		case "revoke":
			id = fs.String("id", "", "guest link id")
		}
	})
	if !ok {
		return code
	}
	app, ok := requireOneArg(c.fs, stderr, prog, label, "app name")
	if !ok {
		return exitUsage
	}
	ctx := context.Background()
	fail := func(err error) int { return c.fail(fmt.Errorf("guest links for %q: %w", app, err)) }
	switch verb {
	case "create":
		if *who == "" || *expires == "" {
			_, _ = fmt.Fprintf(stderr, "%s: %s needs --label and --expires-in\n", prog, label)
			return exitUsage
		}
		req := apiclient.CreateGuestLinkRequest{Label: *who, ExpiresIn: *expires}
		var res apiclient.CreatedGuestLink
		var err error
		if *pr > 0 {
			res, err = c.client.CreatePreviewGuestLink(ctx, app, *pr, req)
		} else {
			res, err = c.client.CreateGuestLink(ctx, app, req)
		}
		if err != nil {
			return fail(err)
		}
		return c.render(res, func() {
			_, _ = fmt.Fprintf(c.stdout, "%s\nExpires %s. This link is shown once.\n", res.URL, res.ExpiresAt.Format(time.RFC3339))
		})
	case "revoke":
		if *id == "" {
			_, _ = fmt.Fprintf(stderr, "%s: %s needs --id\n", prog, label)
			return exitUsage
		}
		var err error
		if *pr > 0 {
			err = c.client.RevokePreviewGuestLink(ctx, app, *pr, *id)
		} else {
			err = c.client.RevokeGuestLink(ctx, app, *id)
		}
		if err != nil {
			return fail(err)
		}
		return c.render(map[string]string{"revoked": *id}, func() { _, _ = fmt.Fprintf(c.stdout, "revoked %s\n", *id) })
	}
	var links []apiclient.GuestLinkResource
	var err error
	if *pr > 0 {
		links, err = c.client.ListPreviewGuestLinks(ctx, app, *pr)
	} else {
		links, err = c.client.ListGuestLinks(ctx, app)
	}
	if err != nil {
		return fail(err)
	}
	return c.render(links, func() {
		if len(links) == 0 {
			_, _ = fmt.Fprintln(c.stdout, "no guest links")
		}
		for _, l := range links {
			_, _ = fmt.Fprintf(c.stdout, "%s  %s  %s  expires %s\n", l.ID, l.Status, l.Label, l.ExpiresAt.Format(time.RFC3339))
		}
	})
}
