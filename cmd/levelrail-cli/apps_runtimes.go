package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/kit/untrusted"
)

func appsRuntimesUsage(prog string) string {
	// ref: 3fab79ee21fe
	return fmt.Sprintf(`Usage:
  %[1]s apps runtimes list [--expired]   language and base system versions of your apps
  %[1]s apps runtimes fix <app>... [--product P] [--to V] [--dry-run] [--yes]
        show the change that moves an old version; --yes opens one pull request per app
  %[1]s apps runtimes fix <app> --digest D     open exactly the change shown earlier

A pull request is never merged or deployed for you: it is the test of the new version.
%[2]s`, prog, commonFlagsHelp)
}

// languageReasons explains why there is nothing to open. An unknown reason is printed as it came.
var languageReasons = map[string]string{
	"no_git_source":         "this app does not build from a git repository: use the newer image tag",
	"template_app":          "this app comes from a template: use apps template-upgrade",
	"not_github":            "pull requests are supported for https GitHub repositories only: make the change shown by hand",
	"no_connection":         "this app has no GitHub connection that can open a pull request",
	"no_change_needed":      "no file in the branch can be changed safely",
	"file_has_secret":       "a file to change looks like it contains a credential: remove it first",
	"no_target":             "no newer supported version is known",
	"repository_not_read":   "the repository was not read, try again",
	"rate_limited":          "too many repository lookups this hour, try again later",
	"change_by_hand":        "the project file decides the version: make the change shown by hand",
	"repository_unreadable": "the repository could not be read",
}

func runAppsRuntimes(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	usage := appsRuntimesUsage(prog)
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	verb := args[0]
	switch verb {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, usage)
		return exitOK
	case "list", "fix":
	default:
		_, _ = fmt.Fprintf(stderr, "unknown apps runtimes verb %q\n%s", verb, usage)
		return exitUsage
	}
	var expired, dryRun, yes bool
	var product, to, digest string
	// App names come before the flags, as in the usage line.
	rest := args[1:]
	var apps []string
	for len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		apps, rest = append(apps, rest[0]), rest[1:]
	}
	c, code, ok := parseCLICall(prog, "apps runtimes "+verb, usage, rest, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		if verb == "list" {
			fs.BoolVar(&expired, "expired", false, "only apps past end of life")
			return
		}
		fs.StringVar(&product, "product", "", "which product to move, such as node or python")
		fs.StringVar(&to, "to", "", "the version to move to, default the next supported one")
		fs.BoolVar(&dryRun, "dry-run", false, "show the changes and open nothing")
		fs.BoolVar(&yes, "yes", false, "open the pull requests for the changes shown")
		fs.StringVar(&digest, "digest", "", "open only the change with this digest, for one app")
	})
	if !ok {
		return code
	}
	apps = append(apps, c.fs.Args()...)
	ctx := context.Background()
	if verb == "list" {
		fleet, err := c.client.ListLanguageVersions(ctx)
		if err != nil {
			return c.fail(fmt.Errorf("list language versions: %w", err))
		}
		if expired {
			kept := []apiclient.LanguageApp{}
			for _, a := range fleet.Items {
				if a.Status == "expired" {
					kept = append(kept, a)
				}
			}
			fleet.Items = kept
		}
		return c.render(fleet, func() { printLanguageFleet(stdout, fleet) })
	}
	if len(apps) == 0 {
		return c.invalid("expected at least one app name")
	}
	if digest != "" && len(apps) != 1 {
		return c.invalid("--digest names one change, so give one app")
	}
	open := (yes || digest != "") && !dryRun
	// One app at a time: a failure does not stop the others.
	exit := exitOK
	for _, app := range apps {
		if code := fixAppRuntime(ctx, c, app, product, to, digest, open); code != exitOK {
			exit = code
		}
	}
	return exit
}

func fixAppRuntime(ctx context.Context, c cliCall, app, product, to, digest string, open bool) int {
	v, err := c.client.GetLanguageVersion(ctx, app, product, to)
	if err != nil {
		return c.fail(fmt.Errorf("language version of %q: %w", app, err))
	}
	if !open {
		return c.render(v, func() { printLanguageChange(c.stdout, v, true) })
	}
	// The change is printed before it is written; with --json it goes to stderr.
	out := c.stdout
	if c.jsonOut {
		out = c.stderr
	}
	printLanguageChange(out, v, false)
	switch {
	case v.Change == nil || v.Change.Digest == "":
		return c.fail(fmt.Errorf("no pull request was opened for %q", app))
	case digest != "" && digest != v.Change.Digest:
		return c.fail(fmt.Errorf("no pull request was opened for %q: the change differs from digest %s", app, digest))
	}
	pr, err := c.client.OpenLanguagePullRequest(ctx, app, *v.Change)
	if err != nil {
		return c.fail(fmt.Errorf("open pull request for %q: %w", app, err))
	}
	return c.render(pr, func() {
		if pr.AlreadyOpen {
			_, _ = fmt.Fprintf(c.stdout, "%s: pull request already open: %s\n", app, pr.PullRequest.URL)
			return
		}
		_, _ = fmt.Fprintf(c.stdout, "%s: pull request #%d opened: %s\n", app, pr.PullRequest.Number, pr.PullRequest.URL)
	})
}

func printLanguageFleet(out io.Writer, f apiclient.LanguageFleet) {
	for _, a := range f.Items {
		if len(a.Runtimes) == 0 {
			_, _ = fmt.Fprintf(out, "%s: version not known\n", a.App)
			continue
		}
		for _, r := range a.Runtimes {
			ends := ""
			switch {
			case r.AtLeast:
				ends = ", supported until at least " + r.EndsOn
			case r.EndsOn != "":
				ends = ", end of life " + r.EndsOn
			}
			_, _ = fmt.Fprintf(out, "%s: %s %s %s%s\n", a.App, r.Name, r.Cycle, r.Status, ends)
		}
	}
	_, _ = fmt.Fprintf(out, "%d past end of life, %d ending soon, %d not known\n", f.Expired, f.Ending, f.Unknown)
	if f.Stale {
		_, _ = fmt.Fprintf(out, "dates may be out of date (written %s)\n", f.CheckedOn)
	}
}

func printLanguageChange(out io.Writer, v apiclient.LanguageVersion, hint bool) {
	if v.Stale {
		_, _ = fmt.Fprintf(out, "dates may be out of date (written %s)\n", v.CheckedOn)
	}
	ch := v.Change
	if ch == nil {
		_, _ = fmt.Fprintf(out, "%s: %s, nothing to change\n", v.App, v.Status)
		return
	}
	_, _ = fmt.Fprintf(out, "%s: %s %s to %s\n", v.App, ch.Product, ch.From, ch.To)
	if ch.Warning != "" {
		_, _ = fmt.Fprintf(out, " warning: %s\n", ch.Warning)
	}
	for _, f := range ch.Files {
		_, _ = fmt.Fprintf(out, " %s in %s\n", f.Path, ch.Repo)
		for _, l := range f.Diff {
			_, _ = fmt.Fprintf(out, "  %s %s\n", l.Op, untrusted.Clean(l.Text))
		}
	}
	for _, k := range ch.Kept {
		_, _ = fmt.Fprintf(out, " not changed: %s (%s)\n", k.Path, k.Reason)
	}
	if ch.Reason != "" {
		why := languageReasons[ch.Reason]
		if why == "" {
			why = ch.Reason
		}
		_, _ = fmt.Fprintf(out, " no pull request: %s\n", why)
		for _, h := range ch.Images {
			_, _ = fmt.Fprintf(out, "  %s -> %s\n", h.From, h.To)
		}
		return
	}
	if hint && ch.Digest != "" {
		_, _ = fmt.Fprintf(out, " add --yes to open this pull request, or --digest %s for exactly this change\n", ch.Digest)
	}
}
