package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runChannelsDelete implements "channels delete <id>". It needs no confirmation: the server clears attached apps' channel_id.
func runChannelsDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "channels delete", "print {\"deleted\": true} as JSON to stdout on success and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, channelsDeleteUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "channels delete", "channel id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	// Read before the delete: the server clears channel_id, so the uses cannot be found afterwards.
	uses, unchecked := channelUses(context.Background(), client, id)

	if err := client.DeleteNotificationChannel(context.Background(), id); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("delete notification channel %q: %w", id, err))
	}
	warnChannelUses(stderr, uses, unchecked)

	return writeResult(stdout, stderr, of, map[string]bool{"deleted": true}, func() {
		_, _ = fmt.Fprintf(stdout, "channel %q disconnected\n", id)
	})
}

// channelUses names what points at the channel, and what could not be read.
func channelUses(ctx context.Context, client *apiclient.Client, id string) (uses, unchecked []string) {
	apps, err := client.ListApps(ctx)
	if err != nil {
		unchecked = append(unchecked, "apps")
	}
	type appReads struct {
		rules               []apiclient.AlertRuleResource
		targets             []apiclient.DeployNotifyTargetResource
		rulesErr, targetErr error
	}
	reads := parallelMap(apps, func(app apiclient.AppResource) (r appReads) {
		r.rules, r.rulesErr = client.ListAlertRules(ctx, app.Name)
		r.targets, r.targetErr = client.ListDeployNotifyTargets(ctx, app.Name)
		return r
	})
	for i, app := range apps {
		if reads[i].rulesErr != nil {
			unchecked = append(unchecked, "alert rules of "+app.Name)
		}
		for _, r := range reads[i].rules {
			if r.ChannelID == id || r.EscalateChannelID == id {
				uses = append(uses, fmt.Sprintf("alert rule %q of %s", r.Name, app.Name))
			}
		}
		if reads[i].targetErr != nil {
			unchecked = append(unchecked, "deploy targets of "+app.Name)
		}
		for _, t := range reads[i].targets {
			if t.ChannelID == id {
				uses = append(uses, "deploy notices of "+app.Name)
			}
		}
	}
	routes, err := client.ListAlertRoutes(ctx)
	if err != nil {
		unchecked = append(unchecked, "alert routes")
	}
	for _, r := range routes {
		if r.ChannelID == id {
			uses = append(uses, fmt.Sprintf("alert route %q", r.Name))
		}
	}
	return uses, unchecked
}

func warnChannelUses(stderr io.Writer, uses, unchecked []string) {
	if len(uses) > 0 {
		_, _ = fmt.Fprintln(stderr, "warning: these used the channel and no longer send there, attach another channel to them:")
		for _, u := range uses {
			_, _ = fmt.Fprintf(stderr, "  %s\n", u)
		}
	}
	if len(unchecked) > 0 {
		_, _ = fmt.Fprintf(stderr, "warning: could not check %s, they may have used the channel too\n", strings.Join(unchecked, ", "))
	}
}

func channelsDeleteUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s channels delete <id> [flags]

Disconnects a notification channel. Alert rules, deploy targets and routes
that used it are not deleted and the delete is not blocked. The ones visible
to you are named on stderr because they no longer send to it.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print {"deleted": true} as JSON to stdout on success, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
