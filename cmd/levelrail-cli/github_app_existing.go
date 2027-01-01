package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Same default and env name as the server's request cap.
const defaultGitHubAppKeyMaxBytes = 16 << 10

const githubAppWebhookWarning = "warning: changing the webhook URL takes events away from any other server using this App."

// runGitHubAppUseExisting connects an App the operator already owns. The key is
// read from a file or stdin only, so it never lands in argv or shell history.
func runGitHubAppUseExisting(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	const label = "github-app use-existing"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the App as JSON to stdout and nothing else", stderr)
	appID := fs.Int64("app-id", 0, "the App's numeric id (required)")
	keyFile := fs.String("private-key-file", "", "file holding a newly generated private key, or - to read stdin (required)")
	instance := fs.String("instance-url", "", "GitHub Enterprise Server base URL (default: https://github.com)")
	save := fs.Bool("save", false, "connect the App (default: only verify and show it)")
	replace := fs.Int64("replace", 0, "with --save, overwrite the connected App with this `app-id`, as shown without --save")
	updateWebhook := fs.Bool("update-webhook", false, "with --save, point the App's webhook at this server")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s %s --app-id ID --private-key-file PATH|- [--save] [flags]\n\nVerifies the key with GitHub and shows the App, its installations and any\nmissing permissions. Nothing is stored without --save. The App's webhook\nURL is never changed without --update-webhook.\n\nFlags:\n", prog, label))

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	usage := func(msg string) int {
		return usageError(stderr, prog, fmt.Sprintf("%s: %s", label, msg))
	}
	switch {
	case fs.NArg() > 0:
		// The stray argument is not printed: it may be a pasted key.
		return usage("takes no positional arguments")
	case *appID <= 0:
		return usage("--app-id is required")
	case *keyFile == "":
		return usage("--private-key-file is required")
	case *replace < 0:
		return usage("--replace needs the connected App's id")
	case !*save && (*replace != 0 || *updateWebhook):
		return usage("--replace and --update-webhook need --save")
	}

	key, err := readGitHubAppKey(*keyFile, stdin, lookupEnv)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	req := apiclient.ExistingGitHubAppRequest{
		AppID: *appID, PrivateKeyPEM: key, InstanceURL: strings.TrimSpace(*instance),
		Replace: *replace != 0, ConnectedAppID: *replace, UpdateWebhook: *updateWebhook,
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	call := client.PreviewExistingGitHubApp
	if *save {
		call = client.ConnectExistingGitHubApp
	}
	if *updateWebhook {
		_, _ = fmt.Fprintln(stderr, githubAppWebhookWarning)
	}
	app, err := call(context.Background(), req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("use existing github app: %w", err))
	}
	return writeResult(stdout, stderr, of, app, func() {
		printExistingGitHubApp(stdout, app)
	})
}

func readGitHubAppKey(path string, stdin io.Reader, lookupEnv func(string) (string, bool)) (string, error) {
	limit := defaultGitHubAppKeyMaxBytes
	if v, ok := lookupEnv("APP_GITHUB_APP_KEY_MAX_BYTES"); ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	src := stdin
	if path == "-" && lockStdinIsTTY(stdin) {
		typed, err := readStdinSecret(stdin, true)
		if err != nil {
			return "", newValidationError("cannot read the private key")
		}
		src = strings.NewReader(typed)
	}
	if path != "-" {
		f, err := os.Open(path) //nolint:gosec // the operator names their own key file
		if err != nil {
			// The path is withheld in case a key was pasted in its place.
			return "", newValidationError("cannot open the private key file")
		}
		defer func() { _ = f.Close() }()
		src = f
	}
	data, err := io.ReadAll(io.LimitReader(src, int64(limit)+1))
	if err != nil {
		return "", newValidationError("cannot read the private key")
	}
	if len(data) > limit {
		return "", newValidationError("the private key is larger than %d bytes", limit)
	}
	if strings.TrimSpace(string(data)) == "" {
		return "", newValidationError("the private key is empty")
	}
	return string(data), nil
}

func printExistingGitHubApp(out io.Writer, app apiclient.GitHubAppExistingResource) {
	_, _ = fmt.Fprintf(out, "name:         %s (app id %d)\n", app.Name, app.AppID)
	_, _ = fmt.Fprintf(out, "owner:        %s\n", app.OwnerLogin)
	_, _ = fmt.Fprintf(out, "instance_url: %s\n", app.InstanceURL)
	hook := app.WebhookURL
	if !app.WebhookURLKnown {
		hook = "unknown"
	}
	_, _ = fmt.Fprintf(out, "webhook_url:  %s\n", hook)

	names := make([]string, 0, len(app.Permissions))
	for name, level := range app.Permissions {
		names = append(names, name+":"+level)
	}
	slices.Sort(names)
	_, _ = fmt.Fprintf(out, "permissions:  %s\n", strings.Join(names, ", "))
	for _, p := range app.MissingPermissions {
		_, _ = fmt.Fprintf(out, "missing:      %s:%s\n", p.Name, p.Required)
	}
	for _, in := range app.Installations {
		_, _ = fmt.Fprintf(out, "installation: %d %s (%s)\n", in.InstallationID, in.AccountLogin, in.AccountType)
	}
	for _, w := range app.Warnings {
		_, _ = fmt.Fprintf(out, "warning:      %s\n", w)
	}
	if app.Connected {
		_, _ = fmt.Fprintf(out, "connected:    true\nwebhook_updated: %v\n", app.WebhookUpdated)
		return
	}
	if app.ConnectedAppID != 0 {
		_, _ = fmt.Fprintf(out, "another connection exists (app id %d): add --replace %d to overwrite it\n", app.ConnectedAppID, app.ConnectedAppID)
	}
	_, _ = fmt.Fprintln(out, "nothing saved: add --save to connect this App")
	if app.TargetWebhookURL != "" && app.TargetWebhookURL != app.WebhookURL {
		_, _ = fmt.Fprintf(out, "add --update-webhook to point the webhook at %s\n%s\n", app.TargetWebhookURL, githubAppWebhookWarning)
	}
}
