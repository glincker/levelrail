package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func ciUsage(prog string) string {
	// ref: 4e9678a1df48
	return fmt.Sprintf(`usage:
  %[1]s ci repos list                                      list build only repositories
  %[1]s ci repos add <name> --repo URL [--branch B] [--token-stdin]  pipelines only
  %[1]s ci repos remove <name>                             remove a build only repository
  %[1]s ci repos convert <name> --port N                   turn it into a hosted app, keeping history
`, prog)
}

func runCI(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		_, _ = fmt.Fprint(stdout, ciUsage(prog))
		return exitOK
	}
	if len(args) < 2 || args[0] != "repos" {
		_, _ = fmt.Fprint(stderr, ciUsage(prog))
		return exitUsage
	}
	verb := args[1]
	c := newPipelineCmd(prog, "ci repos "+verb, "print the result as JSON", stdout, stderr)
	c.fs.Usage = func() { _, _ = fmt.Fprint(stderr, ciUsage(prog)) }
	var repo, branch *string
	var port *int
	var tokenStdin *bool
	positional := 1
	switch verb {
	case "list":
		positional = 0
	case "add":
		repo = c.fs.String("repo", "", "repository URL")
		branch = c.fs.String("branch", "", "tracked branch")
		tokenStdin = c.fs.Bool("token-stdin", false, "read a private repository token from standard input")
	case "remove":
	case "convert":
		port = c.fs.Int("port", 0, "port the hosted app listens on")
	default:
		_, _ = fmt.Fprint(stderr, ciUsage(prog))
		return exitUsage
	}
	client, pos, of, jsonOut, code, ok := c.parse(args[2:], positional, positional, lookupEnv)
	if !ok {
		return code
	}
	ctx := context.Background()
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("ci repos %s: %w", verb, err))
	}
	switch verb {
	case "list":
		list, err := client.ListCIRepos(ctx)
		if err != nil {
			return fail(err)
		}
		return c.write(of, list, func() {
			if len(list) == 0 {
				_, _ = fmt.Fprintln(stdout, "no build only repositories")
				return
			}
			tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "NAME\tREPOSITORY\tBRANCH")
			for _, r := range list {
				_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", r.Name, r.RepoURL, r.Branch)
			}
			_ = tw.Flush()
		})
	case "add":
		if *repo == "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--repo is required"))
		}
		token := ""
		if *tokenStdin {
			raw, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
			if err != nil {
				return fail(err)
			}
			token = strings.TrimSpace(string(raw))
		}
		created, err := client.CreateCIRepo(ctx, pos[0])
		if err != nil {
			return fail(err)
		}
		gs, err := client.SetGitSource(ctx, pos[0], apiclient.SetGitSourceRequest{RepoURL: *repo, Branch: *branch, Token: token})
		if err != nil {
			// A half connected entry would block the name on the next try.
			if derr := client.DeleteCIRepo(ctx, pos[0]); derr != nil {
				_, _ = fmt.Fprintf(stderr, "could not remove %s after the failure: %v\n", pos[0], derr)
			}
			return fail(err)
		}
		created.RepoURL, created.Branch = gs.RepoURL, gs.Branch
		found, syncErr := client.RunPipelineSync(ctx, pos[0])
		return c.write(of, created, func() {
			_, _ = fmt.Fprintf(stdout, "added %s, nothing will be deployed\n", created.Name)
			if syncErr != nil {
				_, _ = fmt.Fprintf(stdout, "pipeline files not read yet: %v\n", syncErr)
				return
			}
			_, _ = fmt.Fprintf(stdout, "found %d pipeline files\n", len(found.Items))
		})
	case "remove":
		if err := client.DeleteCIRepo(ctx, pos[0]); err != nil {
			return fail(err)
		}
		return c.write(of, map[string]string{"removed": pos[0]}, func() { _, _ = fmt.Fprintf(stdout, "removed %s\n", pos[0]) })
	default:
		res, err := client.ConvertCIRepo(ctx, pos[0], *port)
		if err != nil {
			return fail(err)
		}
		return c.write(of, res, func() {
			_, _ = fmt.Fprintf(stdout, "%s is now a hosted app, suspended until you deploy and start it\n", res.Name)
		})
	}
}
