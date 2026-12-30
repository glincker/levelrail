package main

import (
	"context"
	"fmt"
	"io"
	"slices"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/fielddesc"
)

// Provider-specific flags are packed into --notify-url for the API, so operators do not need the wire format.
func runChannelsCreate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "channels create", "print the created channel as JSON to stdout and nothing else", stderr)
	descFlags := registerDescriptorFlags(fs, fielddesc.NotificationChannel)
	disabled := fs.Bool("disabled", false, "create the channel disabled (default: enabled)")
	serverWarnings := fs.Bool("server-warnings", false, "send server warnings to this channel")
	urlStdin := fs.Bool("notify-url-stdin", false, "read the destination from the first line of stdin")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, channelsCreateUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	str := func(n string) string { return *descFlags[n] }
	flagOn := func(n string) bool { return fs.Lookup(n).Value.String() == "true" }
	name, kind, notifyURL := str("name"), str("kind"), str("notify-url")
	pushoverUserKey, pushoverAPIToken, pagerDutyRoutingKey := str("pushover-user-key"), str("pushover-api-token"), str("pagerduty-routing-key")
	resendAPIKey, resendTo, resendFrom, opsgenieAPIKey := str("resend-api-key"), str("resend-to"), str("resend-from"), str("opsgenie-api-key")
	source, err := readChannelURL(fs.Args(), notifyURL, kind, *urlStdin, jsonOut, stderr)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if source != "" {
		notifyURL = source
		if kind == "" {
			if kind = channelKindFromURL(source); kind == "" {
				return reportError(stdout, stderr, jsonOut, newValidationError("cannot tell the channel kind from that address, pass --kind"))
			}
		}
		if name == "" {
			name = kind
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
	if resolvedURL == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--notify-url is required (or, for --kind pushover, both --pushover-user-key and --pushover-api-token; or, for --kind pagerduty, --pagerduty-routing-key; or, for --kind resend, both --resend-api-key and --resend-to; or, for --kind opsgenie, --opsgenie-api-key)"))
	}

	enabled := !*disabled
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	created, err := client.CreateNotificationChannel(context.Background(), createNotificationChannelRequest{
		Name: name, Kind: kind, NotifyURL: resolvedURL, Enabled: &enabled, NotifyDeviceLogin: flagOn("notify-device-login"), NotifyDeviceLoginExpired: flagOn("notify-device-login-expired"), MessageTemplate: str("message-template"),
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create notification channel %q: %w", name, hideChannelURL(err, source)))
	}

	routing, err := channelServerWarnings(context.Background(), client, prog, created.ID, *serverWarnings)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("channel %q (id %s) connected, but server warnings were not sent to it (retry: %s): %w", name, created.ID, serverWarningsCommand(prog, created.ID), err))
	}
	if source != "" {
		created.NotifyURL = ""
	}
	result := createdChannelResult{notificationChannelResource: created, ServerWarnings: routing}

	code := writeResult(stdout, stderr, of, result, func() {
		_, _ = fmt.Fprintf(stdout, "channel %q (id %s, kind %s) connected\n", created.Name, created.ID, created.Kind)
		switch {
		case routing == nil:
		case routing.Sending:
			_, _ = fmt.Fprintln(stdout, "server warnings are now sent to it")
		default:
			_, _ = fmt.Fprintf(stdout, "server warnings are not sent to it yet. To send them:\n  %s\n", routing.NextCommand)
		}
	})
	if code != exitOK || source == "" {
		return code
	}
	return offerChannelTest(client, prog, created.ID, source, jsonOut, stdout, stderr)
}

type createdChannelResult struct {
	notificationChannelResource
	ServerWarnings *channelRouting `json:"server_warnings,omitempty"`
}

type channelRouting struct {
	Sending     bool   `json:"sending"`
	NextCommand string `json:"next_command,omitempty"`
}

func serverWarningsCommand(prog, id string) string {
	return fmt.Sprintf("%s attention notify set --enabled=true --channel %s", prog, id)
}

// channelServerWarnings opts the new channel in, or says how to when warnings reach no channel.
// Without opt-in a failed read is silent: only a root token may read the delivery settings.
func channelServerWarnings(ctx context.Context, client *Client, prog, id string, optIn bool) (*channelRouting, error) {
	delivery, err := client.GetAttentionDelivery(ctx)
	if !optIn {
		if err != nil || !slices.Contains(delivery.UnroutedChannelIDs, id) {
			return nil, nil
		}
		return &channelRouting{NextCommand: serverWarningsCommand(prog, id)}, nil
	}
	if err != nil {
		return nil, err
	}
	channels, err := client.ListNotificationChannels(ctx)
	if err != nil {
		return nil, err
	}
	// Ids of deleted channels would make the server refuse the whole list.
	ids := []string{id}
	for _, c := range channels {
		if c.ID != id && slices.Contains(delivery.ChannelIDs, c.ID) {
			ids = append(ids, c.ID)
		}
	}
	enabled := true
	if _, err := client.SetAttentionDelivery(ctx, apiclient.UpdateAttentionDelivery{Enabled: &enabled, ChannelIDs: &ids}); err != nil {
		return nil, err
	}
	return &channelRouting{Sending: true}, nil
}

func channelsCreateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s channels create <webhook url> [flags]    kind read from the host (Slack, Discord, Telegram, ntfy, Teams, Lark, Google Chat, Webex)
  %[1]s channels create --notify-url-stdin [flags]
  %[1]s channels create --name NAME --kind KIND --notify-url URL [flags]
  %[1]s channels create --name NAME --kind pushover --pushover-user-key KEY --pushover-api-token TOKEN [flags]
  %[1]s channels create --name NAME --kind pagerduty --pagerduty-routing-key KEY [flags]
  %[1]s channels create --name NAME --kind resend --resend-api-key KEY --resend-to EMAIL [flags]
  %[1]s channels create --name NAME --kind opsgenie --opsgenie-api-key KEY [flags]

Connects a new notification channel. A webhook URL is a secret and arguments are visible in process
lists, so prefer --notify-url-stdin, or run "channels create" on a terminal to be prompted without echo.

Flags:
  --name string                        display name for the channel (required)
  --kind string                        channel kind: generic, slack, discord, telegram, email, pushover, pagerduty, teams, resend, ntfy, gotify, mattermost, lark, rocketchat, opsgenie, webex, googlechat, matrix, zulip (required)
  --notify-url string                  destination (webhook URL, Telegram sendMessage URL with chat_id and an optional message_thread_id topic, email address, or PagerDuty routing key)
  --notify-url-stdin                   read the destination from the first line of stdin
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
  --disabled                           create the channel disabled (default: enabled)
  --server-warnings                    send server warnings to this channel (needs a root token)
  --token string                       API token (default: %[2]s env var, then the credentials file)
  --api-url string                    control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string                    named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                                 print the created channel as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
