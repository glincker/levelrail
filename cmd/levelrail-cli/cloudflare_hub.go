package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/cloudflarehub"
)

func runCloudflare(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: c8461d928c32
	return dispatchSub(prog, "cloudflare", cloudflareUsage, cloudflareCommands(), args, stdout, stderr, lookupEnv)
}

func cloudflareUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare connect --token-file FILE|-   store one Cloudflare API token and check what it can do
  %[1]s cloudflare status                        token type, expiry and the feature matrix
  %[1]s cloudflare scopes                        features with the missing permission and where to add it
  %[1]s cloudflare test                          re-check the stored token
  %[1]s cloudflare disconnect                    delete the stored token

Use a scoped API token (%[2]s). Global API Keys are refused.
`, prog, cloudflarehub.TokensURL)
}

func cloudflareCommands() map[string]apiCmd {
	var tokenFile string
	return map[string]apiCmd{
		"connect": {label: "cloudflare connect", usage: cloudflareUsage,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&tokenFile, "token-file", "", "file holding the API token, or - for stdin")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				if tokenFile == "" {
					return nil, nil, errors.New("--token-file is required (a file path, or - for stdin)")
				}
				raw, err := readSecretFileOrStdin(tokenFile)
				if err != nil {
					return nil, nil, err
				}
				token, err := cloudflarehub.NormalizeToken(raw)
				if err != nil {
					return nil, nil, err
				}
				out, err := c.ConnectCloudflareHub(ctx, token)
				return out, func(w io.Writer) { printCloudflareStatus(w, out) }, err
			}},
		"status": {label: "cloudflare status", usage: cloudflareUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.GetCloudflareHub(ctx)
				return out, func(w io.Writer) { printCloudflareStatus(w, out) }, err
			}},
		"scopes": {label: "cloudflare scopes", usage: cloudflareUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.GetCloudflareHub(ctx)
				return out, func(w io.Writer) { printCloudflareScopes(w, out) }, err
			}},
		"test": {label: "cloudflare test", usage: cloudflareUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.RecheckCloudflareHub(ctx)
				return out, func(w io.Writer) { printCloudflareStatus(w, out) }, err
			}},
		"disconnect": {label: "cloudflare disconnect", usage: cloudflareUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				err := c.DisconnectCloudflareHub(ctx)
				return map[string]bool{"connected": false}, func(w io.Writer) { _, _ = fmt.Fprintln(w, "cloudflare disconnected") }, err
			}},
	}
}

func printCloudflareStatus(w io.Writer, h apiclient.CloudflareHub) {
	if !h.Connected || h.Check == nil {
		_, _ = fmt.Fprintf(w, "not connected. Create a token at %s and run: cloudflare connect --token-file FILE\n", h.Help.TokenURL)
		return
	}
	c := h.Check
	_, _ = fmt.Fprintf(w, "status:   %s\ntype:     %s token\naccount:  %s\n", c.Status, c.TokenType, orDash(c.AccountID))
	_, _ = fmt.Fprintf(w, "expires:  %s\n", timeOrNone(c.ExpiresAt))
	_, _ = fmt.Fprintf(w, "checked:  %s\n\n", h.CheckedAt.Format(time.RFC3339))
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "FEATURE\tENABLED\tEVIDENCE")
	for _, f := range c.Features {
		_, _ = fmt.Fprintf(tw, "%s\t%t\t%s\n", f.Feature, f.Enabled, f.Evidence)
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintln(w, "\n"+c.EditProvenNote)
}

func printCloudflareScopes(w io.Writer, h apiclient.CloudflareHub) {
	if !h.Connected || h.Check == nil {
		printCloudflareStatus(w, h)
		return
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "FEATURE\tENABLED\tMISSING PERMISSION\tEDIT TOKEN")
	for _, f := range h.Check.Features {
		_, _ = fmt.Fprintf(tw, "%s\t%t\t%s\t%s\n", f.Feature, f.Enabled, orDash(f.MissingScope), f.EditURL)
	}
	_ = tw.Flush()
}

func timeOrNone(t *time.Time) string {
	if t == nil {
		return "never"
	}
	return t.Format(time.RFC3339)
}
