package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsArchiveSource handles "apps archive-source show|set|remove|deploy <app>".
func runAppsArchiveSource(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: cbfbcc91a544
	usage := func() { _, _ = fmt.Fprint(stderr, appsArchiveSourceUsage(prog)) }
	if len(args) > 0 && strings.HasPrefix(args[0], "-") && args[0] != "-h" && args[0] != "--help" {
		fs, _, _, _, _, _, _ := apiFlagSet(prog, "apps archive-source", "print the result as JSON to stdout and nothing else", stderr)
		_ = fs.Parse(args)
		return exitUsage
	}
	if len(args) == 0 {
		usage()
		return exitUsage
	}
	verb := args[0]
	switch verb {
	case "show", "set", "remove", "deploy":
	default:
		usage()
		return exitUsage
	}
	label := "apps archive-source " + verb
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var cfg apiclient.ArchiveSourceConfig
	if verb == "set" {
		fs.StringVar(&cfg.URL, "url", "", "https URL of a .zip or .tar.gz")
		fs.StringVar(&cfg.SHA256, "sha256", "", "sha256 of that archive")
		fs.StringVar(&cfg.Repo, "repo", "", "public GitHub owner/name whose latest release is followed")
		fs.StringVar(&cfg.Asset, "asset", "", "release asset name or pattern")
		fs.StringVar(&cfg.BuildType, "build", "dockerfile", "static, dockerfile or railpack")
	}
	var follow deployFollowFlags
	if verb == "deploy" {
		follow.register(fs)
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsArchiveSourceUsage(prog)) }
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args[1:], apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, stderr, singleArgCmd{prog, label, "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	ctx := context.Background()
	var out any
	timeout, err := follow.window(lookupEnv)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	switch verb {
	case "show":
		out, err = client.GetArchiveSource(ctx, name)
	case "set":
		cfg.Kind = "url"
		if cfg.Repo != "" {
			cfg.Kind = "release"
		}
		out, err = client.SetArchiveSource(ctx, name, cfg)
	case "deploy":
		out, err = client.DeployArchiveSource(ctx, name)
	case "remove":
		err = client.DeleteArchiveSource(ctx, name)
		out = map[string]bool{"removed": true}
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s for app %q: %w", label, name, err))
	}
	if d, ok := out.(apiclient.ArchiveSourceDeploy); ok && follow.wait && d.DeployID != "" {
		_, _ = fmt.Fprintf(stderr, "deploy %s started for %s\n", d.DeployID, d.Version)
		return followDeploy(client, prog, name, d.DeployID, timeout, of, stdout, stderr, jsonOut)
	}
	return writeResult(stdout, stderr, of, out, func() {
		switch v := out.(type) {
		case apiclient.ArchiveSource:
			if !v.Configured {
				_, _ = fmt.Fprintln(stdout, "no archive source")
				return
			}
			_, _ = fmt.Fprintf(stdout, "%s %s%s %s (build %s)\nlast version: %s\nlast error: %s\n", v.Kind, v.URL, v.Repo, v.Asset, v.BuildType, dashIfEmpty(v.LastVersion), dashIfEmpty(v.LastError))
		case apiclient.ArchiveSourceDeploy:
			_, _ = fmt.Fprintf(stdout, "deploy %s started for %s\n", v.DeployID, v.Version)
		default:
			_, _ = fmt.Fprintln(stdout, "removed")
		}
	})
}

func appsArchiveSourceUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps archive-source show <app>
  %[1]s apps archive-source set <app> --url URL --sha256 SUM --build static|dockerfile|railpack
  %[1]s apps archive-source set <app> --repo owner/name --asset 'app-*.tar.gz' --build TYPE
  %[1]s apps archive-source deploy <app> [--wait --timeout 10m]
  %[1]s apps archive-source remove <app>
`, prog)
}
