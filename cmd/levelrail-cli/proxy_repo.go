package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runProxyRepo handles "proxy repo list|connect|show|check|releases|disconnect".
func runProxyRepo(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 75094aa57da0
	usage := proxyRepoUsage(prog)
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return 2
	}
	sub := args[0]
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "proxy repo "+sub, "print the result as JSON to stdout and nothing else", stderr)
	var req apiclient.ProxyRepoRequest
	var yes bool
	switch sub {
	case "list":
	case "connect":
		fs.StringVar(&req.RepoURL, "url", "", "https address of the repository")
		fs.StringVar(&req.Engine, "engine", "", "nginx, haproxy or traefik")
		fs.StringVar(&req.Branch, "branch", "", "branch to check (default main)")
		fs.StringVar(&req.Path, "path", "", "folder holding the proxy files (default: the repository root)")
		fs.StringVar(&req.Target, "target", "", "label for the proxy these files belong to")
		fs.StringVar(&req.ConnectionID, "connection", "", "git connection id for a private repository on the same host")
	case "show", "check", "releases":
	case "disconnect":
		fs.BoolVar(&yes, "yes", false, "disconnect; without it the command only shows what would be removed")
	default:
		_, _ = fmt.Fprint(stderr, usage)
		return 2
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, usage); fs.PrintDefaults() }
	rest := args[1:]
	name := ""
	if sub != "list" {
		if len(rest) == 0 || rest[0] == "" || rest[0][0] == '-' {
			_, _ = fmt.Fprint(stderr, usage)
			return 2
		}
		name, rest = rest[0], rest[1:]
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, rest, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("proxy repo %s: %w", sub, err))
	}
	switch sub {
	case "list":
		repos, err := client.ListProxyRepos(ctx)
		if err != nil {
			return fail(err)
		}
		return writeResult(stdout, stderr, of, repos, func() {
			if len(repos) == 0 {
				_, _ = fmt.Fprintf(stdout, "No repository is connected. Connect one with %s proxy repo connect.\n", prog)
			}
			for _, r := range repos {
				printProxyRepo(stdout, r)
			}
		})
	case "releases":
		list, err := client.ListProxyReleases(ctx, name)
		if err != nil {
			return fail(err)
		}
		return writeResult(stdout, stderr, of, list, func() {
			for _, r := range list {
				printProxyRelease(stdout, r)
			}
		})
	case "check":
		rel, err := client.CheckProxyRepo(ctx, name)
		if err != nil {
			return fail(err)
		}
		code := writeResult(stdout, stderr, of, rel, func() { printProxyRelease(stdout, rel) })
		// Only a real pass exits 0, so a script cannot mistake "could not check".
		if code == 0 && rel.Verdict != "passed" {
			return 1
		}
		return code
	}
	var repo apiclient.ProxyRepo
	var err error
	switch {
	case sub == "connect":
		req.Name = name
		repo, err = client.ConnectProxyRepo(ctx, req)
	case sub == "disconnect" && yes:
		repo, err = client.DisconnectProxyRepo(ctx, name)
	default:
		repo, err = client.GetProxyRepo(ctx, name)
	}
	if err != nil {
		return fail(err)
	}
	return writeResult(stdout, stderr, of, repo, func() {
		printProxyRepo(stdout, repo)
		switch {
		case sub == "disconnect" && !yes:
			_, _ = fmt.Fprintln(stdout, "This would delete the connection and its check history. The repository and the proxy are not touched. Run again with --yes.")
		case sub == "disconnect":
			_, _ = fmt.Fprintln(stdout, "Disconnected. The repository and the proxy were not touched.")
		}
	})
}

func printProxyRepo(out io.Writer, r apiclient.ProxyRepo) {
	_, _ = fmt.Fprintf(out, "%s: %s branch=%s path=%s engine=%s target=%s\n", r.Name, r.RepoURL, r.Branch, orDash(r.Path), r.Engine, orDash(r.Target))
	if r.LastError != "" {
		_, _ = fmt.Fprintf(out, "  last fetch failed: %s\n", r.LastError)
	}
	if r.Latest == nil {
		_, _ = fmt.Fprintln(out, "  not checked yet")
		return
	}
	printProxyRelease(out, *r.Latest)
}

func printProxyRelease(out io.Writer, r apiclient.ProxyRelease) {
	commit := r.Commit
	if len(commit) > 12 {
		commit = commit[:12]
	}
	_, _ = fmt.Fprintf(out, "  %s %s %s %s\n", commit, r.Verdict, r.Trigger, r.CreatedAt.UTC().Format("2006-01-02 15:04"))
	for _, f := range r.Findings {
		_, _ = fmt.Fprintf(out, "    %s:%d %s\n", orDash(f.File), f.Line, f.Message)
	}
}

func proxyRepoUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s proxy repo list
  %[1]s proxy repo connect NAME --url https://host/org/repo.git --engine nginx|haproxy|traefik [--branch B] [--path DIR] [--target LABEL] [--connection ID]
  %[1]s proxy repo show NAME
  %[1]s proxy repo check NAME
  %[1]s proxy repo releases NAME
  %[1]s proxy repo disconnect NAME [--yes]

Proxy configuration kept in Git is checked and reported only. Nothing is written to the
repository or to a running proxy. check exits 0 only when the verdict is passed.

Flags:
`, prog)
}
