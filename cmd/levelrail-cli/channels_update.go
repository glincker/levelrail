package main

import (
	"context"
	"fmt"
	"io"
)

// The API replaces the whole channel, so anything not passed is filled from the stored one.
func runChannelsUpdate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "channels update", "print the updated channel as JSON to stdout and nothing else", stderr)
	var messageTemplate, name, kind, notifyURL, pushoverUserKey, pushoverAPIToken, pagerDutyRoutingKey string
	var resendAPIKey, resendTo, resendFrom, opsgenieAPIKey string
	var disabled, notifyDeviceLogin, notifyDeviceLoginExpired bool
	fs.StringVar(&name, "name", "", "display name for the channel (omit to keep)")
	fs.StringVar(&kind, "kind", "", "channel kind: generic, slack, discord, telegram, email, pushover, pagerduty, teams, resend, ntfy, gotify, mattermost, lark, rocketchat, opsgenie, webex, googlechat, matrix, zulip (omit to keep; changing it needs a new destination)")
	fs.StringVar(&notifyURL, "notify-url", "", "destination (webhook URL, Telegram sendMessage URL, email address, or PagerDuty routing key); omit to keep")
	fs.StringVar(&pushoverUserKey, "pushover-user-key", "", "Pushover User Key (--kind pushover only, an alternative to --notify-url)")
	fs.StringVar(&pushoverAPIToken, "pushover-api-token", "", "Pushover Application API Token (--kind pushover only, an alternative to --notify-url)")
	fs.StringVar(&pagerDutyRoutingKey, "pagerduty-routing-key", "", "PagerDuty Events API v2 Integration/Routing Key (--kind pagerduty only, an alternative to --notify-url)")
	fs.StringVar(&resendAPIKey, "resend-api-key", "", "Resend API Key (--kind resend only, an alternative to --notify-url)")
	fs.StringVar(&resendTo, "resend-to", "", "Resend destination email address (--kind resend only, required with --resend-api-key)")
	fs.StringVar(&resendFrom, "resend-from", "", "Resend from address (--kind resend only, optional, defaults to onboarding@resend.dev)")
	fs.StringVar(&opsgenieAPIKey, "opsgenie-api-key", "", "Opsgenie API Key (--kind opsgenie only, an alternative to --notify-url)")
	fs.BoolVar(&notifyDeviceLogin, "notify-device-login", false, "send a link-only notice here when a CLI login is waiting for approval (never includes the code)")
	fs.BoolVar(&notifyDeviceLoginExpired, "notify-device-login-expired", false, "send a link-only notice here when a pending CLI login expires unapproved (never includes the code)")
	fs.StringVar(&messageTemplate, "message-template", "", "custom text for deploy and alert messages with {{app}}, {{author}}, {{commit}}, {{url}} variables (empty keeps the default)")
	fs.BoolVar(&disabled, "disabled", false, "disable the channel, or enable it with --disabled=false (omit to keep)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, channelsUpdateUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "channels update", "channel id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	all, err := client.ListNotificationChannels(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read notification channel %q: %w", id, err))
	}
	var stored *notificationChannelResource
	for i := range all {
		if all[i].ID == id {
			stored = &all[i]
		}
	}
	if stored != nil {
		if name == "" {
			name = stored.Name
		}
		if kind == "" {
			kind = stored.Kind
		}
	}
	if name == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--name is required"))
	}
	if kind == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--kind is required"))
	}
	resolvedURL := notifyURL
	if resolvedURL == "" && kind == "pushover" && pushoverUserKey != "" && pushoverAPIToken != "" {
		resolvedURL = buildPushoverNotifyURL(pushoverUserKey, pushoverAPIToken)
	}
	if resolvedURL == "" && kind == "pagerduty" && pagerDutyRoutingKey != "" {
		resolvedURL = pagerDutyRoutingKey
	}
	if resolvedURL == "" && kind == "resend" && resendAPIKey != "" && resendTo != "" {
		resolvedURL = buildResendNotifyURL(resendAPIKey, resendTo, resendFrom)
	}
	if resolvedURL == "" && kind == "opsgenie" && opsgenieAPIKey != "" {
		resolvedURL = buildOpsgenieNotifyURL(opsgenieAPIKey)
	}
	// A masked stored URL is fine to send back: the server keeps the real one.
	keepURL := resolvedURL == "" && stored != nil && kind == stored.Kind
	if keepURL {
		resolvedURL = stored.NotifyURL
	}
	if resolvedURL == "" && !keepURL {
		return reportError(stdout, stderr, jsonOut, newValidationError("--notify-url is required (or, for --kind pushover, both --pushover-user-key and --pushover-api-token; or, for --kind pagerduty, --pagerduty-routing-key; or, for --kind resend, both --resend-api-key and --resend-to; or, for --kind opsgenie, --opsgenie-api-key)"))
	}

	enabled := !disabled
	req := updateNotificationChannelRequest{
		Name: name, Kind: kind, NotifyURL: resolvedURL, Enabled: &enabled, NotifyDeviceLogin: notifyDeviceLogin, NotifyDeviceLoginExpired: notifyDeviceLoginExpired, MessageTemplate: messageTemplate,
	}
	if stored != nil {
		if !flagWasSet(fs, "disabled") {
			enabled = stored.Enabled
		}
		if !flagWasSet(fs, "notify-device-login") {
			req.NotifyDeviceLogin = stored.NotifyDeviceLogin
		}
		if !flagWasSet(fs, "notify-device-login-expired") {
			req.NotifyDeviceLoginExpired = stored.NotifyDeviceLoginExpired
		}
		if !flagWasSet(fs, "message-template") {
			req.MessageTemplate = stored.MessageTemplate
		}
		// No flags for these; a full replace would otherwise drop them.
		req.ProjectID = stored.ProjectID
		req.InteractiveApprovals = stored.InteractiveApprovals && kind == stored.Kind
	}
	updated, err := client.UpdateNotificationChannel(context.Background(), id, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("update notification channel %q: %w", id, err))
	}

	if err := renderResult(stdout, of.Format, of.Query, updated, func() {
		_, _ = fmt.Fprintf(stdout, "channel %q (id %s, kind %s) updated\n", updated.Name, updated.ID, updated.Kind)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func channelsUpdateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s channels update <id> [--disabled] [--name NAME] [--notify-url URL] [flags]
  %[1]s channels update <id> --kind pushover --pushover-user-key KEY --pushover-api-token TOKEN [flags]
  %[1]s channels update <id> --kind pagerduty --pagerduty-routing-key KEY [flags]
  %[1]s channels update <id> --kind resend --resend-api-key KEY --resend-to EMAIL [flags]
  %[1]s channels update <id> --kind opsgenie --opsgenie-api-key KEY [flags]

Changes only what you pass: name, kind, destination and the other
settings keep their stored values. Changing --kind needs a new
destination. Delivery history is kept.

Flags:
  --name string                        display name for the channel (omit to keep)
  --kind string                        channel kind: generic, slack, discord, telegram, email, pushover, pagerduty, teams, resend, ntfy, gotify, mattermost, lark, rocketchat, opsgenie, webex, googlechat, matrix, zulip (omit to keep)
  --notify-url string                  destination (webhook URL, Telegram sendMessage URL, email address, or PagerDuty routing key); omit to keep
  --pushover-user-key string           Pushover User Key (--kind pushover only, an alternative to --notify-url)
  --pushover-api-token string          Pushover Application API Token (--kind pushover only, an alternative to --notify-url)
  --pagerduty-routing-key string       PagerDuty Events API v2 Integration/Routing Key (--kind pagerduty only, an alternative to --notify-url)
  --resend-api-key string              Resend API Key (--kind resend only, an alternative to --notify-url)
  --resend-to string                   Resend destination email address (--kind resend only, required with --resend-api-key)
  --resend-from string                 Resend from address (--kind resend only, optional, defaults to onboarding@resend.dev)
  --opsgenie-api-key string            Opsgenie API Key (--kind opsgenie only, an alternative to --notify-url)
  --message-template string            custom text for deploy and alert messages with {{app}}, {{author}}, {{commit}}, {{url}} variables
  --notify-device-login                send a link-only notice here when a CLI login is waiting for approval (never the code)
  --notify-device-login-expired        send a link-only notice here when a pending CLI login expires unapproved (never the code)
  --disabled                           disable the channel, --disabled=false enables, omit to keep
  --token string                       API token (default: %[2]s env var, then the credentials file)
  --api-url string                    control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string                    named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                                 print the updated channel as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
