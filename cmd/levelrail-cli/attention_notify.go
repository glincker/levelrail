package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAttentionNotify implements "attention notify show|set".
func attentionNotifyUsage(prog string) string {
	return fmt.Sprintf("Usage:\n  %[1]s attention notify show\n  %[1]s attention notify set [--min critical|warning|info] [--channel NAME|ID ...] [--push=true|false] [--enabled=true|false]\n\nWho is told when a server warning opens and clears. --channel replaces the list; \"none\" empties it. Needs a root token.\n", prog)
}

func runAttentionNotify(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 63ff6f55f7a4
	usage := attentionNotifyUsage(prog)
	if len(args) == 0 || (args[0] != "show" && args[0] != "set") {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	set := args[0] == "set"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "attention notify "+args[0], "print the delivery settings as JSON", stderr)
	var req apiclient.UpdateAttentionDelivery
	var channels []string
	channelsSet := false
	if set {
		fs.Func("min", "lowest severity to send: critical, warning or info", func(v string) error { req.MinSeverity = &v; return nil })
		fs.Func("channel", "server wide channel name or id, repeatable; none empties the list", func(v string) error {
			channelsSet = true
			if v != "none" {
				channels = append(channels, strings.Split(v, ",")...)
			}
			return nil
		})
		boolFlag := func(name, help string, dst **bool) {
			fs.Func(name, help, func(v string) error {
				b, err := strconv.ParseBool(v)
				if err == nil {
					*dst = &b
				}
				return err
			})
		}
		boolFlag("push", "push to admins: true or false", &req.Push)
		boolFlag("enabled", "send server warnings: true or false", &req.Enabled)
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, usage) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var res apiclient.AttentionDelivery
	var err error
	if set {
		if channelsSet {
			ids, idErr := attentionChannelIDsByName(ctx, client, channels)
			if idErr != nil {
				return reportError(stdout, stderr, jsonOut, idErr)
			}
			req.ChannelIDs = &ids
		}
		res, err = client.SetAttentionDelivery(ctx, req)
	} else {
		res, err = client.GetAttentionDelivery(ctx)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		_, _ = fmt.Fprintf(stdout, "enabled: %t\nminimum severity: %s\nchannels: %s\npush to admins: %t\nclear hold: %d min\nmessages per hour: %d\n",
			res.Enabled, res.MinSeverity, orDash(strings.Join(res.ChannelIDs, ", ")), res.Push, res.HoldMinutes, res.HourlyCap)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// attentionChannelIDsByName accepts ids or names; an unknown one is left for the server to refuse.
func attentionChannelIDsByName(ctx context.Context, client *Client, refs []string) ([]string, error) {
	out := []string{}
	if len(refs) == 0 {
		return out, nil
	}
	channels, err := client.ListNotificationChannels(ctx)
	if err != nil {
		return nil, err
	}
	for _, ref := range refs {
		id := strings.TrimSpace(ref)
		for _, c := range channels {
			if c.Name == id {
				id = c.ID
				break
			}
		}
		out = append(out, id)
	}
	return out, nil
}
