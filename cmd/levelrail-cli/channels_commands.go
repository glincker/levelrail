package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

type channelCommandsResult struct {
	Channel string              `json:"channel"`
	Allowed map[string][]string `json:"allowed"`
}

// Lists or changes which apps a chat conversation may ask about. A change prints the
// plan with the old apps and writes only when --confirm carries that plan's hash.
func runChannelsCommands(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 776efd80eab4
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "channels commands", "print the result as JSON to stdout and nothing else", stderr)
	conversation := fs.String("conversation", "", "Slack or Discord conversation id, shown by the chat help command")
	allow := fs.String("allow", "", "comma separated apps to allow in that conversation")
	remove := fs.String("remove", "", "comma separated apps to remove from that conversation")
	confirm := fs.String("confirm", "", "plan id printed by the same command without --confirm")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s channels commands <id>                                                    show what chat commands can see\n  %[1]s channels commands <id> --conversation C [--allow APPS] [--remove APPS]    plan a change\n  %[1]s channels commands <id> --conversation C [...] --confirm PLAN              apply it\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "channels commands", "channel id")
	if !ok {
		return exitUsage
	}
	add, del := splitRuntimeSettingList(*allow), splitRuntimeSettingList(*remove)
	changing := len(add)+len(del) > 0
	if changing && *conversation == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--conversation is required with --allow or --remove"))
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	current, err := client.GetRuntimeSetting(ctx, runtimesettings.KeyChatCommandApps)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read chat command apps: %w", err))
	}
	old := []string{}
	if list, isList := current.Value.([]any); isList {
		for _, v := range list {
			if s, isString := v.(string); isString {
				old = append(old, s)
			}
		}
	}

	if changing {
		next := slices.Clone(old)
		for _, app := range add {
			if e := runtimesettings.ChatCommandAppEntry(id, *conversation, app); !slices.Contains(next, e) {
				next = append(next, e)
			}
		}
		for _, app := range del {
			e := runtimesettings.ChatCommandAppEntry(id, *conversation, app)
			next = slices.DeleteFunc(next, func(s string) bool { return s == e })
		}
		before, after := channelCommandApps(old, id)[*conversation], channelCommandApps(next, id)[*conversation]
		if slices.Equal(old, next) {
			_, _ = fmt.Fprintln(stderr, "nothing to change")
			return exitOK
		}
		plan := channelCommandsPlanID(old, next)
		if *confirm != plan {
			if *confirm != "" {
				_, _ = fmt.Fprintln(stderr, "the plan changed since it was shown, review it again")
			}
			_, _ = fmt.Fprintf(stderr, "channel %s, conversation %s\n  now:   %s\n  after: %s\nRe-run with --confirm %s to apply.\n", id, *conversation, joinOrNone(before), joinOrNone(after), plan)
			return exitValidation
		}
		if _, err := client.PutRuntimeSetting(ctx, runtimesettings.KeyChatCommandApps, runtimeSettingWrite{Value: next, ConfirmWeakening: true, ExpectValue: old}); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("save chat command apps: %w", err))
		}
		old = next
	}

	res := channelCommandsResult{Channel: id, Allowed: channelCommandApps(old, id)}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		if len(res.Allowed) == 0 {
			_, _ = fmt.Fprintln(stdout, "chat commands can see no app through this channel")
			return
		}
		conversations := make([]string, 0, len(res.Allowed))
		for c := range res.Allowed {
			conversations = append(conversations, c)
		}
		slices.Sort(conversations)
		for _, c := range conversations {
			_, _ = fmt.Fprintf(stdout, "conversation %s: %s\n", c, strings.Join(res.Allowed[c], ", "))
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func channelCommandApps(entries []string, channelID string) map[string][]string {
	out := map[string][]string{}
	for _, e := range entries {
		if ch, conversation, app, ok := runtimesettings.SplitChatCommandAppEntry(e); ok && ch == channelID {
			out[conversation] = append(out[conversation], app)
		}
	}
	return out
}

func channelCommandsPlanID(old, next []string) string {
	b, err := json.Marshal([][]string{old, next})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:6])
}
