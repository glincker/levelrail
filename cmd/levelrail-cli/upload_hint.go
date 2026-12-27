package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runUploadLimitHint handles "ingress-limits upload-hint APP".
func runUploadLimitHint(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 05dcf193ec12
	c, code, ok := parseDBAccess(prog, "ingress-limits upload-hint", "ingress-limits upload-hint APP [flags]", args, 1, "an app name", stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	app := c.rest[0]
	res, err := c.client.GetUploadLimitHint(context.Background(), app)
	if err != nil {
		return c.fail(fmt.Errorf("ingress limits upload-hint: %w", err))
	}
	return c.result(res, func() { printUploadLimitHint(stdout, prog, app, res) })
}

func printUploadLimitHint(w io.Writer, prog, app string, h apiclient.UploadLimitHint) {
	window := time.Duration(h.WindowSeconds) * time.Second
	if h.Count == 0 {
		_, _ = fmt.Fprintf(w, "%s: no uploads refused as too large in the last %s\n", app, window)
	} else {
		at := ""
		if h.Truncated {
			at = "at least "
		}
		_, _ = fmt.Fprintf(w, "%s: %s%d uploads refused as too large in the last %s (cap %s)\n", app, at, h.Count, window, formatEdgeBytes(h.LimitBytes))
	}
	switch {
	case h.Domain != "":
		_, _ = fmt.Fprintf(w, "the limit of domain %s refused them, raise that one\n", sanitizeServerText(h.Domain))
	case h.SuggestedBytes > 0:
		_, _ = fmt.Fprintf(w, "to allow them: %s ingress-limits set %s --max-body %d\n", prog, app, h.SuggestedBytes)
	case h.Count > 0:
		_, _ = fmt.Fprintln(w, "the app cap cannot be raised far enough to help")
	}
}
