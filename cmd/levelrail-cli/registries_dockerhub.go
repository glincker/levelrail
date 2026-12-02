package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func registriesUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s registries dockerhub tags <image> [--q PREFIX] [--limit N] [flags]   browse Docker Hub tags with size and update time, and the pull limit left

Run "%[1]s registries dockerhub tags -h" for the flags.
`, prog)
}

func runRegistries(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, registriesUsage(prog))
		return exitUsage
	}
	switch {
	case args[0] == "-h" || args[0] == "--help" || args[0] == "help":
		_, _ = fmt.Fprint(stdout, registriesUsage(prog))
		return exitOK
	}
	switch args[0] {
	case "dockerhub":
		if len(args) > 1 && args[1] == "tags" {
			return runRegistriesDockerHubTags(prog, args[2:], stdout, stderr, lookupEnv)
		}
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown registries subcommand %q\n\n", prog, args[0])
	_, _ = fmt.Fprint(stderr, registriesUsage(prog))
	return exitUsage
}

func runRegistriesDockerHubTags(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "registries dockerhub tags", "print the result as JSON to stdout and nothing else", stderr)
	var prefix string
	var limit int
	fs.StringVar(&prefix, "q", "", "only tags starting with this text")
	fs.IntVar(&limit, "limit", 0, "most tags to list (default: the registry.dockerhub.tag_page_size setting)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, registriesDockerHubTagsUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	image, ok := requireOneArg(fs, stderr, prog, "registries dockerhub tags", "image such as nginx or owner/name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	res, err := client.BrowseDockerHubTags(context.Background(), image, prefix, limit)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("browse Docker Hub tags for %q: %w", image, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() { printDockerHubTagBrowse(stdout, res) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printDockerHubTagBrowse(out io.Writer, r apiclient.DockerHubTagBrowseResource) {
	if len(r.Tags) == 0 {
		_, _ = fmt.Fprintln(out, "no tags")
	} else {
		tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "TAG\tSIZE\tUPDATED")
		for _, t := range r.Tags {
			_, _ = fmt.Fprintf(tw, "%s\t%.1f MB\t%s\n", t.Name, float64(t.SizeBytes)/1e6, t.UpdatedAt)
		}
		_ = tw.Flush()
	}
	if r.HasMore {
		_, _ = fmt.Fprintln(out, "more tags exist: narrow with --q or raise --limit")
	}
	if r.PullLimit != nil {
		printDockerHubLimits(out, r.PullLimit)
	}
}

func registriesDockerHubTagsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s registries dockerhub tags <image> [flags]

Lists Docker Hub tags of an image with size and update time. It uses the saved
Docker Hub token when you may read sensitive data, otherwise it browses
anonymously. It also shows how many pulls the limit has left.

Flags:
  --q string             only tags starting with this text
  --limit int            most tags to list (default: the registry.dockerhub.tag_page_size setting)
  --token string         API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                 print the result as JSON to stdout, nothing else
  --output string        output format: json, ndjson, yaml, table, wide, text or name
  --query string         JMESPath expression to filter the result before printing
  -h, --help             show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
