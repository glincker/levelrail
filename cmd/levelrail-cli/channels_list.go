package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
)

// runChannelsList implements "channels list": GET
// /api/v1/notification-channels.
func runChannelsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "channels list", "print channels as a JSON array to stdout and nothing else", stderr)
	var query string
	fs.StringVar(&query, "q", "", "search channel id, name and kind")
	lo := registerListOpts(fs)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, channelsListUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	channels, err := client.ListNotificationChannels(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list notification channels: %w", err))
	}

	filtered := query != "" || lo.status != ""
	if filtered {
		channels = filterRows(channels, func(c notificationChannelResource) bool {
			return matchesText(query, c.ID, c.Name, string(c.Kind)) && matchesChannelStatus(c, lo.status)
		})
	}
	sorted := *lo
	sorted.status = ""
	channels = applyListOpts(channels, &sorted)

	return writeResult(stdout, stderr, of, channels, func() {
		if filtered && len(channels) == 0 {
			_, _ = fmt.Fprintln(stdout, "no notification channels match")
			return
		}
		printNotificationChannelsTable(stdout, channels)
	})
}

// matchesChannelStatus reads enabled, disabled or failing; "" matches every channel.
func matchesChannelStatus(c notificationChannelResource, status string) bool {
	switch strings.ToLower(status) {
	case "":
		return true
	case "enabled":
		return c.Enabled
	case "disabled":
		return !c.Enabled
	case "failing":
		return c.FailingStreak > 0
	}
	return false
}

func printNotificationChannelsTable(out io.Writer, channels []notificationChannelResource) {
	if len(channels) == 0 {
		_, _ = fmt.Fprintln(out, emptyNextStep("notification channels", "channels create --name NAME --kind KIND --notify-url URL"))
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tKIND\tENABLED\tFAILING\tCREATED")
	failingID := ""
	for _, c := range channels {
		streak := "-"
		if c.FailingStreak > 0 {
			streak = strconv.Itoa(c.FailingStreak)
			failingID = c.ID
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%t\t%s\t%s\n", c.ID, c.Name, c.Kind, c.Enabled, streak, c.CreatedAt)
	}
	_ = tw.Flush()
	if failingID != "" {
		_, _ = fmt.Fprintf(out, "\nFailing deliveries: run \"channels deliveries %s --failing\"\n", failingID)
	}
}

func channelsListUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s channels list [flags]

Lists every connected notification channel.

Flags:
  --q string                search channel id, name and kind
  --status string           only "enabled", "disabled" or "failing"
  --sort string             sort by a JSON field such as name or created; prefix with - for descending
  --limit int               show at most this many rows; 0 means all
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print channels as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
