package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
)

// channelHooks matches web/src/lib/webhookKind.ts: host and path together, so only an unambiguous webhook names a kind.
var channelHooks = []struct {
	kind       string
	host, path *regexp.Regexp
}{
	{"slack", regexp.MustCompile(`^hooks\.slack(-gov)?\.com$`), regexp.MustCompile(`^/(services|triggers)/.`)},
	{"discord", regexp.MustCompile(`^((ptb|canary)\.)?discord(app)?\.com$`), regexp.MustCompile(`^/api/webhooks/.`)},
	{"telegram", regexp.MustCompile(`^api\.telegram\.org$`), regexp.MustCompile(`^/bot[^/]+/.`)},
	{"ntfy", regexp.MustCompile(`^ntfy\.sh$`), regexp.MustCompile(`^/[^/]+`)},
	{"teams", regexp.MustCompile(`\.webhook\.office\.com$`), regexp.MustCompile(`^/webhook`)},
	{"googlechat", regexp.MustCompile(`^chat\.googleapis\.com$`), regexp.MustCompile(`^/v1/spaces/.`)},
	{"webex", regexp.MustCompile(`^webexapis\.com$`), regexp.MustCompile(`^/v1/webhooks/incoming/.`)},
	{"lark", regexp.MustCompile(`^open\.(larksuite\.com|feishu\.cn)$`), regexp.MustCompile(`^/open-apis/bot/.`)},
}

// channelKindFromURL returns "" for any address that does not name exactly one service.
func channelKindFromURL(raw string) string {
	// ref: 3294ca6d98ab
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return ""
	}
	for _, h := range channelHooks {
		if h.host.MatchString(strings.ToLower(u.Hostname())) && h.path.MatchString(u.Path) {
			return h.kind
		}
	}
	return ""
}

// readChannelURL returns a destination given as an argument, on stdin or at a hidden prompt.
// "" leaves the flag based form as it was. Errors never repeat the address.
func readChannelURL(args []string, flagURL, kind string, fromStdin, jsonOut bool, stderr io.Writer) (string, error) {
	switch {
	case len(args) > 1 || (len(args) == 1 && (fromStdin || flagURL != "")) || (fromStdin && flagURL != ""):
		return "", newValidationError("give the destination once: as an argument, with --notify-url or with --notify-url-stdin")
	case len(args) == 1:
		return args[0], nil
	case fromStdin:
		line, _ := readTyped(stdinSource)
		if line = strings.TrimSpace(line); line == "" {
			return "", newValidationError("--notify-url-stdin read nothing")
		}
		return line, nil
	case flagURL == "" && kind == "" && deployFixAsks(stdinSource, false, jsonOut):
		line, err := promptHidden(stderr, "Webhook URL: ")
		return strings.TrimSpace(line), err
	}
	return "", nil
}

func hideChannelURL(err error, address string) error {
	if address == "" || !strings.Contains(err.Error(), address) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), address, "[address hidden]"))
}

// offerChannelTest sends the test message when a person says yes, and otherwise names the command.
func offerChannelTest(client *Client, prog, id, address string, jsonOut bool, stdout, stderr io.Writer) int {
	if !deployFixAsks(stdinSource, false, jsonOut) {
		_, _ = fmt.Fprintf(stderr, "next: %s channels test %s\n", prog, id)
		return exitOK
	}
	if !askYes(bufio.NewReader(stdinSource), stderr, "Send a test message now?") {
		return exitOK
	}
	if err := client.TestExistingNotificationChannel(context.Background(), id); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("test notification channel %q: %w", id, hideChannelURL(err, address)))
	}
	_, _ = fmt.Fprintln(stdout, "test notification sent")
	return exitOK
}
