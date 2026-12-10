package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// apps models is the CLI counterpart of the /api/v1/apps/{name}/models routes.

func runAppsModels(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 00634e2252c6
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsModelsUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsModelsUsage(prog))
		return exitOK
	case "list":
		return runAppsModelsList(prog, args[1:], stdout, stderr, lookupEnv)
	case "attach":
		return runAppsModelsAttach(prog, args[1:], stdout, stderr, lookupEnv)
	case "detach":
		return runAppsModelsDetach(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps models subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsModelsUsage(prog))
		return exitUsage
	}
}

func appsModelsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps models list <app> [flags]                                  list models attached to an app
  %[1]s apps models attach <app> <model> [--env-prefix PREFIX] [flags]  give <app> the model's address, name and its own key
  %[1]s apps models detach <app> <model> [flags]                        remove the env vars and revoke the key

Run "%[1]s apps models <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runAppsModelsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps models list", "print the attached models as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps models list <app> [flags]\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, appName, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps models list", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	list, err := client.ListAppModels(context.Background(), appName)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list models of app %q: %w", appName, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, list, func() { printAppModelsHuman(stdout, list) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func runAppsModelsAttach(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps models attach", "print the resulting attachment as JSON to stdout and nothing else", stderr)
	var envPrefix string
	fs.StringVar(&envPrefix, "env-prefix", "", "prefix of the injected env vars (default MODEL: MODEL_BASE_URL, MODEL_NAME, MODEL_API_KEY)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps models attach <app> <model> [--env-prefix PREFIX] [flags]\n\nMints a key for <model>, stores it as an app secret and injects the model's\naddress, name and key at the app's next container start. The key is never shown.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	cmd := twoArgCmd{prog: prog, cmdLabel: "apps models attach", argsLabel: "an app name and a model name"}
	client, appName, model, jsonOut, of, exitCode, ok := parseTwoArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, cmd, lookupEnv)
	if !ok {
		return exitCode
	}
	result, err := client.AttachAppModel(context.Background(), appName, apiclient.AttachModelRequest{Model: model, EnvPrefix: envPrefix})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("attach model %q to app %q: %w", model, appName, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, result, func() { printAppModelsHuman(stdout, []apiclient.AppModelResource{result}) })
}

func runAppsModelsDetach(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps models detach", "print {\"detached\": true} as JSON to stdout on success and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps models detach <app> <model> [flags]\n\nRemoves the model's env vars from <app> and revokes the key.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	cmd := twoArgCmd{prog: prog, cmdLabel: "apps models detach", argsLabel: "an app name and a model name"}
	client, appName, model, jsonOut, of, exitCode, ok := parseTwoArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, cmd, lookupEnv)
	if !ok {
		return exitCode
	}
	if err := client.DetachAppModel(context.Background(), appName, model); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("detach model %q from app %q: %w", model, appName, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, map[string]bool{"detached": true}, func() {
		_, _ = fmt.Fprintf(stdout, "model %q detached from app %q\n", model, appName)
	})
}

func printAppModelsHuman(out io.Writer, list []apiclient.AppModelResource) {
	if len(list) == 0 {
		_, _ = fmt.Fprintln(out, "no models attached")
		return
	}
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "MODEL\tNAME\tBASE_URL\tENV_VARS")
	for _, m := range list {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", m.Model, m.ModelRef, m.BaseURL, strings.Join(m.EnvVars, ","))
	}
	_ = tw.Flush()
}
