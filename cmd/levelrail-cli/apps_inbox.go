package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsInboxUsage(prog string) string {
	// ref: f19238b0aed1
	return fmt.Sprintf(`Usage:
  %[1]s apps inbox list <app-name> [flags]
  %[1]s apps inbox create <app-name> <hook-name> [--mode github|timestamped|stripe|slack|gitlab|standard-webhooks]
      [--target-path /path] [--secret-file FILE|-]
  %[1]s apps inbox update <app-name> <hook-id> [--target-path /path] [--secret-file FILE|-]
  %[1]s apps inbox enable|disable <app-name> <hook-id> [flags]
  %[1]s apps inbox delete <app-name> <hook-id> [--yes]
  %[1]s apps inbox test <app-name> <hook-id> [--yes]
  %[1]s apps inbox deliveries <app-name> <hook-id> [flags]
  %[1]s apps inbox show <app-name> <hook-id> <delivery-id> [flags]
  %[1]s apps inbox replay <app-name> <hook-id> <delivery-id> [--yes]
  %[1]s apps inbox listen <app-name> <hook-id> --forward http://localhost:PORT/path [--interval 2s]

Accepts signed webhooks for an app and keeps them until they are replayed.
Off by default: turn on the webhook_inbox.enabled runtime setting first.
Senders must use the inbox URL that create prints, not the app's own address.
The URL and a generated secret are shown once. Stripe, Slack and GitLab issue
their own secret, so create needs --secret-file for them. Stripe shows it only
after you add the URL: create with a placeholder, then use update.

listen forwards only webhooks received after it starts, and needs the
read-sensitive ability. It sends the copy the API returns: secrets and signature
headers are masked, so signature checks fail, and binary bodies are skipped.

Flags:
  --mode string           signature scheme for create: github (default), timestamped, stripe, slack, gitlab or standard-webhooks
  --target-path string    path on the app a replay is sent to (default /)
  --secret-file string    read the signing secret from a file, or - for stdin (create: generate one)
  --yes                   do not ask before delete, test or replay
  --forward string        listen: localhost URL that new webhooks are POSTed to
  --interval duration     listen: poll interval (default 2s, at least 500ms)
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read
  --json                  print the result as JSON to stdout, nothing else
  -h, --help              show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

type appsInboxCreated struct {
	Hook   apiclient.WebhookInboxHook `json:"hook"`
	URL    string                     `json:"url"`
	Secret string                     `json:"secret,omitempty"`
}

// newInboxSecret makes a secret for the modes where the caller picks it.
func newInboxSecret(mode string) (string, error) {
	switch mode {
	case "stripe", "slack", "gitlab":
		return "", fmt.Errorf("%s issues its own signing secret, pass it with --secret-file", mode)
	case "standard-webhooks":
		s, err := generateSecretValue("base64")
		return "whsec_" + s, err
	}
	return generateSecretValue("hex")
}

// printInboxRefusal is best effort: the delivery list must not fail because of it.
func printInboxRefusal(ctx context.Context, client *apiclient.Client, stdout io.Writer, app, hookID string) {
	hooks, err := client.ListWebhookInboxHooks(ctx, app)
	if err != nil {
		return
	}
	for _, h := range hooks {
		if r := h.LastRefusal; h.ID == hookID && r != nil {
			_, _ = fmt.Fprintf(stdout, "last refused: %s, %d times, at %s\n", strings.ReplaceAll(r.Reason, "_", " "), r.Count, r.At)
		}
	}
}

// runAppsInbox implements "apps inbox ...".
func runAppsInbox(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "apps inbox"
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsInboxUsage(prog))
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "-h", "--help":
		_, _ = fmt.Fprint(stderr, appsInboxUsage(prog))
		return exitOK
	case "listen":
		return runAppsInboxListen(prog, rest, stdout, stderr, lookupEnv)
	}
	want := map[string]int{"list": 1, "create": 2, "update": 2, "enable": 2, "disable": 2, "delete": 2, "test": 2, "deliveries": 2, "show": 3, "replay": 3}[sub]
	if want == 0 {
		_, _ = fmt.Fprintf(stderr, "%s: unknown subcommand %q\n\n%s", label, sub, appsInboxUsage(prog))
		return exitUsage
	}
	label += " " + sub
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var mode, targetPath, secretFile string
	var yes bool
	if sub == "create" {
		fs.StringVar(&mode, "mode", "github", "signature scheme")
	}
	if sub == "create" || sub == "update" {
		fs.StringVar(&targetPath, "target-path", "", "path on the app a replay is sent to")
		fs.StringVar(&secretFile, "secret-file", "", "read the signing secret from a file, or - for stdin")
	}
	if slices.Contains([]string{"delete", "test", "replay"}, sub) {
		fs.BoolVar(&yes, "yes", false, "do not ask")
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsInboxUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, rest, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos, ok := requireArgs(fs, stderr, prog, label, fmt.Sprintf("%d arguments", want), want)
	if !ok {
		return exitUsage
	}
	app := pos[0]
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s %q: %w", label, app, err))
	}

	switch sub {
	case "list":
		hooks, err := client.ListWebhookInboxHooks(ctx, app)
		if err != nil {
			return fail(err)
		}
		return writeResult(stdout, stderr, of, hooks, func() {
			if len(hooks) == 0 {
				_, _ = fmt.Fprintf(stdout, "app %q has no inbox hooks\n", app)
				return
			}
			for _, h := range hooks {
				state := "enabled"
				if !h.Enabled {
					state = "disabled"
				}
				_, _ = fmt.Fprintf(stdout, "%s  %s  %s  %s  %s\n", h.ID, h.Name, h.Mode, h.TargetPath, state)
			}
		})
	case "create":
		var secret, generated string
		var err error
		if secretFile != "" {
			secret, err = readSecretFileOrStdin(secretFile)
			secret = strings.TrimRight(secret, "\r\n")
		} else {
			secret, err = newInboxSecret(mode)
			generated = secret
		}
		if err != nil {
			return fail(err)
		}
		h, err := client.CreateWebhookInboxHook(ctx, app, apiclient.WebhookInboxHookInput{Name: pos[1], Mode: mode, TargetPath: targetPath, Secret: secret})
		if err != nil {
			return fail(err)
		}
		res := appsInboxCreated{Hook: h, URL: client.BaseURL() + h.URLPath, Secret: generated}
		return writeResult(stdout, stderr, of, res, func() {
			_, _ = fmt.Fprintf(stdout, "created hook %s (%s)\nurl:    %s\n", h.Name, h.ID, res.URL)
			if res.Secret != "" {
				_, _ = fmt.Fprintf(stdout, "secret: %s\n", res.Secret)
			}
			_, _ = fmt.Fprintln(stdout, "These are shown once. Senders must use this URL.")
		})
	case "update":
		in := apiclient.WebhookInboxHookInput{TargetPath: targetPath}
		if secretFile != "" {
			secret, err := readSecretFileOrStdin(secretFile)
			if err != nil {
				return fail(err)
			}
			in.Secret = strings.TrimRight(secret, "\r\n")
		}
		if in.Secret == "" && in.TargetPath == "" {
			_, _ = fmt.Fprintf(stderr, "%s: pass --secret-file or --target-path\n", label)
			return exitUsage
		}
		h, err := client.UpdateWebhookInboxHook(ctx, app, pos[1], in)
		if err != nil {
			return fail(err)
		}
		return writeResult(stdout, stderr, of, h, func() {
			_, _ = fmt.Fprintf(stdout, "updated hook %s\n", h.Name)
		})
	case "enable", "disable":
		enabled := sub == "enable"
		h, err := client.UpdateWebhookInboxHook(ctx, app, pos[1], apiclient.WebhookInboxHookInput{Enabled: &enabled})
		if err != nil {
			return fail(err)
		}
		return writeResult(stdout, stderr, of, h, func() {
			_, _ = fmt.Fprintf(stdout, "%sd hook %s\n", sub, h.Name)
		})
	case "delete":
		if err := confirmAction(stdinInput(), stderr, "Delete hook "+pos[1]+" and its stored webhooks", yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		if err := client.DeleteWebhookInboxHook(ctx, app, pos[1]); err != nil {
			return fail(err)
		}
		return writeResult(stdout, stderr, of, map[string]string{"deleted": pos[1]}, func() {
			_, _ = fmt.Fprintf(stdout, "deleted hook %s\n", pos[1])
		})
	case "test":
		if err := confirmAction(stdinInput(), stderr, "Send a signed sample webhook to "+app, yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		res, err := client.TestWebhookInboxHook(ctx, app, pos[1])
		if err != nil {
			return fail(err)
		}
		code := writeResult(stdout, stderr, of, res, func() {
			if res.Delivered {
				_, _ = fmt.Fprintf(stdout, "the app answered HTTP %d\n", res.StatusCode)
				return
			}
			_, _ = fmt.Fprintf(stdout, "test failed: %s\n", res.Error)
		})
		if code == exitOK && !res.Delivered {
			return exitCheckFailed
		}
		return code
	case "deliveries":
		rows, err := client.ListWebhookInboxDeliveries(ctx, app, pos[1])
		if err != nil {
			return fail(err)
		}
		return writeResult(stdout, stderr, of, rows, func() {
			printInboxRefusal(ctx, client, stdout, app, pos[1])
			if len(rows) == 0 {
				_, _ = fmt.Fprintln(stdout, "no webhooks received")
				return
			}
			for _, d := range rows {
				_, _ = fmt.Fprintf(stdout, "%s  %s  %s  %d bytes  %d attempts\n", d.ID, d.ReceivedAt, d.Status, d.Size, d.Attempts)
			}
		})
	case "replay":
		if err := confirmAction(stdinInput(), stderr, "Send webhook "+pos[2]+" to "+app+" again", yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		d, err := client.ReplayWebhookInboxDelivery(ctx, app, pos[1], pos[2])
		if err != nil {
			return fail(err)
		}
		code := writeResult(stdout, stderr, of, d, func() {
			_, _ = fmt.Fprintf(stdout, "%s  %s  HTTP %d  %s\n", d.ID, d.Status, d.LastStatus, d.LastError)
		})
		if code == exitOK && d.LastError != "" {
			return exitCheckFailed
		}
		return code
	default:
		d, err := client.GetWebhookInboxDelivery(ctx, app, pos[1], pos[2])
		if err != nil {
			return fail(err)
		}
		return writeResult(stdout, stderr, of, d, func() {
			_, _ = fmt.Fprintf(stdout, "%s  %s  %s\n", d.ID, d.ReceivedAt, d.Status)
			names := make([]string, 0, len(d.Headers))
			for name := range d.Headers {
				names = append(names, name)
			}
			slices.Sort(names)
			for _, name := range names {
				_, _ = fmt.Fprintf(stdout, "%s: %s\n", name, strings.Join(d.Headers[name], ", "))
			}
			if d.Binary {
				_, _ = fmt.Fprintln(stdout, "\n(binary body)")
				return
			}
			_, _ = fmt.Fprintf(stdout, "\n%s\n", d.Body)
		})
	}
}
