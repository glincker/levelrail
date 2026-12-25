package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func gitWritebackUsage(prog string) string {
	// ref: 712962b1aea0
	return fmt.Sprintf(`Usage:
  %[1]s git file get <owner/repo> <path> [--ref <ref>]       print one file of a connected repository
  %[1]s git file put <owner/repo> <path> --from <file|-> --message <text> [flags]   commit one file to a branch
  %[1]s git commit <owner/repo> --message <text> [--change <path>=<local file>]... [--delete <path>]... [flags]
  %[1]s git export <app> --repo <owner/repo> [--path levelrail.yaml] [--drift-only] [flags]   write an app as levelrail.yaml
  %[1]s git pr open <owner/repo> --head <branch> --title <text> [--base <branch>] [--body <text>]

Writes go to a branch, never the default branch. get, put, commit and pr open also take
--provider gitlab|gitea|forgejo|bitbucket|azure_devops (default github)
and --connection <id>. An azure_devops repository is <project/repo>. Flags for put and commit:
  --branch <name>   branch to write (default: a new one under the configured prefix)
  --base <name>     branch a new branch starts from (default: the default branch)
  --pr              open a pull request after the commit
`, prog)
}

func splitRepo(s string) (owner, repo string, ok bool) {
	owner, repo, ok = strings.Cut(s, "/")
	return owner, repo, ok && owner != "" && repo != "" && !strings.Contains(repo, "/")
}

// splitForgeRepo is splitRepo that keeps GitLab subgroups in the owner part.
func splitForgeRepo(forge apiclient.GitForge, s string) (owner, repo string, ok bool) {
	i := strings.LastIndex(s, "/")
	if forge.Provider != "gitlab" || i < 0 {
		return splitRepo(s)
	}
	return s[:i], s[i+1:], i > 0 && i < len(s)-1
}

func bindGitForge(c *protectionCmd, f *apiclient.GitForge) {
	c.fs.StringVar(&f.Provider, "provider", "", "git host: github (default), gitlab, gitea, forgejo, bitbucket or azure_devops")
	c.fs.StringVar(&f.Connection, "connection", "", "connected account id for any host but github (default: the default account)")
}

func runGitFile(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, gitWritebackUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "get":
		return runGitFileGet(prog, args[1:], stdout, stderr, lookupEnv)
	case "put":
		return runGitFilePut(prog, args[1:], stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown git file subcommand %q\n\n%s", prog, args[0], gitWritebackUsage(prog))
	return exitUsage
}

func runGitFileGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newProtectionCmd(prog, "git file get", gitWritebackUsage(prog), stdout, stderr, lookupEnv)
	var ref string
	c.fs.StringVar(&ref, "ref", "", "branch, tag or commit to read (default: the default branch)")
	var forge apiclient.GitForge
	bindGitForge(c, &forge)
	rest, exit, ok := c.parse(args, 2)
	if !ok {
		return exit
	}
	owner, repo, valid := splitForgeRepo(forge, rest[0])
	if !valid {
		return c.fail(fmt.Errorf("repository must look like owner/repo"))
	}
	f, err := c.client.GetGitFile(context.Background(), forge, owner, repo, ref, rest[1])
	if err != nil {
		return c.fail(fmt.Errorf("read %s: %w", rest[1], err))
	}
	return c.render(f, func() { _, _ = io.WriteString(stdout, f.Content) })
}

// gitWriteFlags are the flags put and commit share.
type gitWriteFlags struct {
	message, branch, base, prTitle, prBody string
	pr                                     bool
}

func (g *gitWriteFlags) bind(c *protectionCmd) {
	c.fs.StringVar(&g.message, "message", "", "commit message (required)")
	c.fs.StringVar(&g.branch, "branch", "", "branch to write (default: a new branch under the configured prefix)")
	c.fs.StringVar(&g.base, "base", "", "branch a new branch starts from (default: the default branch)")
	c.fs.BoolVar(&g.pr, "pr", false, "open a pull request after the commit")
	c.fs.StringVar(&g.prTitle, "pr-title", "", "pull request title (default: the first line of the message)")
	c.fs.StringVar(&g.prBody, "pr-body", "", "pull request description")
}

func (g *gitWriteFlags) request(changes []apiclient.GitChange) apiclient.GitCommitRequest {
	return apiclient.GitCommitRequest{Base: g.base, Branch: g.branch, Message: g.message, Changes: changes, OpenPR: g.pr, PRTitle: g.prTitle, PRBody: g.prBody}
}

func readLocal(path string) (string, error) {
	if path == "-" {
		b, err := io.ReadAll(os.Stdin)
		return string(b), err
	}
	b, err := os.ReadFile(path) //nolint:gosec // the operator names the file to upload
	return string(b), err
}

func printGitCommit(stdout io.Writer, res apiclient.GitCommitResult) {
	_, _ = fmt.Fprintf(stdout, "Committed %s to branch %s (base %s)\n", shortSHA(res.CommitSHA), res.Branch, res.Base)
	if res.PullRequest != nil {
		_, _ = fmt.Fprintf(stdout, "Pull request #%d: %s\n", res.PullRequest.Number, res.PullRequest.URL)
	}
}

func runGitFilePut(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newProtectionCmd(prog, "git file put", gitWritebackUsage(prog), stdout, stderr, lookupEnv)
	var g gitWriteFlags
	var from string
	var forge apiclient.GitForge
	g.bind(c)
	bindGitForge(c, &forge)
	c.fs.StringVar(&from, "from", "", "local file to upload, or - for standard input (required)")
	rest, exit, ok := c.parse(args, 2)
	if !ok {
		return exit
	}
	owner, repo, valid := splitForgeRepo(forge, rest[0])
	if !valid || from == "" {
		return c.fail(fmt.Errorf("give owner/repo and --from <file>"))
	}
	body, err := readLocal(from)
	if err != nil {
		return c.fail(fmt.Errorf("read %s: %w", from, err))
	}
	res, err := c.client.CommitGitChanges(context.Background(), forge, owner, repo, g.request([]apiclient.GitChange{{Path: rest[1], Content: body}}))
	if err != nil {
		return c.fail(fmt.Errorf("commit: %w", err))
	}
	return c.render(res, func() { printGitCommit(stdout, res) })
}

func runGitCommit(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newProtectionCmd(prog, "git commit", gitWritebackUsage(prog), stdout, stderr, lookupEnv)
	var g gitWriteFlags
	var changes, deletes stringList
	var forge apiclient.GitForge
	g.bind(c)
	bindGitForge(c, &forge)
	c.fs.Var(&changes, "change", "repo path and local file as <path>=<file>, repeatable")
	c.fs.Var(&deletes, "delete", "repo path to remove, repeatable")
	rest, exit, ok := c.parse(args, 1)
	if !ok {
		return exit
	}
	owner, repo, valid := splitForgeRepo(forge, rest[0])
	if !valid {
		return c.fail(fmt.Errorf("repository must look like owner/repo"))
	}
	var cs []apiclient.GitChange
	for _, ch := range changes {
		p, file, found := strings.Cut(ch, "=")
		if !found || p == "" || file == "" {
			return c.fail(fmt.Errorf("--change %q must look like <path>=<local file>", ch))
		}
		body, err := readLocal(file)
		if err != nil {
			return c.fail(fmt.Errorf("read %s: %w", file, err))
		}
		cs = append(cs, apiclient.GitChange{Path: p, Content: body})
	}
	for _, d := range deletes {
		cs = append(cs, apiclient.GitChange{Path: d, Delete: true})
	}
	res, err := c.client.CommitGitChanges(context.Background(), forge, owner, repo, g.request(cs))
	if err != nil {
		return c.fail(fmt.Errorf("commit: %w", err))
	}
	return c.render(res, func() { printGitCommit(stdout, res) })
}

func runGitPR(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || args[0] != "open" {
		_, _ = fmt.Fprint(stderr, gitWritebackUsage(prog))
		return exitUsage
	}
	c := newProtectionCmd(prog, "git pr open", gitWritebackUsage(prog), stdout, stderr, lookupEnv)
	var req apiclient.GitPullRequestRequest
	c.fs.StringVar(&req.Head, "head", "", "branch holding the changes (required)")
	c.fs.StringVar(&req.Base, "base", "", "branch to merge into (default: the default branch)")
	c.fs.StringVar(&req.Title, "title", "", "pull request title (required)")
	c.fs.StringVar(&req.Body, "body", "", "pull request description")
	var forge apiclient.GitForge
	bindGitForge(c, &forge)
	rest, exit, ok := c.parse(args[1:], 1)
	if !ok {
		return exit
	}
	owner, repo, valid := splitForgeRepo(forge, rest[0])
	if !valid || req.Head == "" || req.Title == "" {
		return c.fail(fmt.Errorf("give owner/repo, --head and --title"))
	}
	pr, err := c.client.OpenGitPullRequest(context.Background(), forge, owner, repo, req)
	if err != nil {
		return c.fail(fmt.Errorf("open pull request: %w", err))
	}
	return c.render(pr, func() { _, _ = fmt.Fprintf(stdout, "Pull request #%d: %s\n", pr.Number, pr.URL) })
}

func runGitExport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newProtectionCmd(prog, "git export", gitWritebackUsage(prog), stdout, stderr, lookupEnv)
	var g gitWriteFlags
	var repoFlag, path string
	var driftOnly bool
	c.fs.StringVar(&repoFlag, "repo", "", "repository as owner/repo (required)")
	c.fs.StringVar(&path, "path", "levelrail.yaml", "file path in the repository")
	c.fs.BoolVar(&driftOnly, "drift-only", false, "compare only, write nothing")
	g.bind(c)
	rest, exit, ok := c.parse(args, 1)
	if !ok {
		return exit
	}
	if _, _, valid := splitRepo(repoFlag); !valid {
		return c.fail(fmt.Errorf("--repo must look like owner/repo"))
	}
	res, err := c.client.ExportAppToGit(context.Background(), rest[0], apiclient.IaCExportRequest{
		Repo: repoFlag, Path: path, Base: g.base, Branch: g.branch, DriftOnly: driftOnly, OpenPR: g.pr, PRTitle: g.prTitle,
	})
	if err != nil {
		return c.fail(fmt.Errorf("export %s: %w", rest[0], err))
	}
	return c.render(res, func() {
		_, _ = fmt.Fprintf(stdout, "%s: repository copy is %s\n", res.Path, res.Drift.State)
		for _, w := range res.Warnings {
			_, _ = fmt.Fprintf(stdout, "note: %s\n", w)
		}
		switch {
		case res.Commit != nil:
			printGitCommit(stdout, *res.Commit)
		case !res.Changed:
			_, _ = fmt.Fprintln(stdout, "Nothing to commit, the file already matches.")
		}
	})
}
