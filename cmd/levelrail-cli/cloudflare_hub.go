package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/cloudflarehub"
)

func runCloudflare(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: c8461d928c32
	if len(args) > 0 && args[0] == "zones" {
		return runCloudflareZones(prog, args[1:], stdout, stderr, lookupEnv)
	}
	if len(args) > 0 && args[0] == "dns" {
		return runCloudflareDNS(prog, args[1:], stdout, stderr, lookupEnv)
	}
	if len(args) > 0 {
		switch args[0] {
		case "accounts":
			return runCloudflareAccounts(prog, args[1:], stdout, stderr, lookupEnv)
		case "activity":
			return runCloudflareActivity(prog, args[1:], stdout, stderr, lookupEnv)
		case "access":
			return runCloudflareAccess(prog, args[1:], stdout, stderr, lookupEnv)
		case "r2":
			return runCloudflareR2(prog, args[1:], stdout, stderr, lookupEnv)
		case "workers":
			return runCloudflareWorkers(prog, args[1:], stdout, stderr, lookupEnv)
		case "overview":
			return runCloudflareOverview(prog, args[1:], stdout, stderr, lookupEnv)
		case "cache":
			return runCloudflareCache(prog, args[1:], stdout, stderr, lookupEnv)
		case "analytics":
			return runCloudflareAnalytics(prog, args[1:], stdout, stderr, lookupEnv)
		case "pages":
			return runCloudflarePages(prog, args[1:], stdout, stderr, lookupEnv)
		case "certs":
			return runCloudflareCerts(prog, args[1:], stdout, stderr, lookupEnv)
		case "grants":
			return runCloudflareGrants(prog, args[1:], stdout, stderr, lookupEnv)
		case "tunnels":
			return runCloudflareTunnels(prog, args[1:], stdout, stderr, lookupEnv)
		case "tokens":
			return runCloudflareTokens(prog, args[1:], stdout, stderr, lookupEnv)
		case "zone":
			return runCloudflareZone(prog, args[1:], stdout, stderr, lookupEnv)
		case "registrar":
			return runCloudflareRegistrar(prog, args[1:], stdout, stderr, lookupEnv)
		}
	}
	if len(args) > 0 && args[0] == "protect" {
		return runCloudflareProtect(prog, args[1:], stdout, stderr, lookupEnv)
	}
	if len(args) > 0 && args[0] == "drift" {
		return runCloudflareDrift(prog, args[1:], stdout, stderr, lookupEnv)
	}
	return dispatchSub(prog, "cloudflare", cloudflareUsage, cloudflareCommands(), args, stdout, stderr, lookupEnv)
}

func cloudflareUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare connect --token-file FILE|-   store one Cloudflare API token and check what it can do (also replaces the stored one)
  %[1]s cloudflare status                        token type, expiry and the feature matrix
  %[1]s cloudflare scopes                        features with the missing permission and where to add it
  %[1]s cloudflare test                          re-check the stored token
  %[1]s cloudflare roll [--yes]                  roll the stored user token at Cloudflare and store the new value
  %[1]s cloudflare disconnect                    delete the stored token
  %[1]s cloudflare accounts list|add|rename|remove   Root only: more than one Cloudflare account, picked by zone (see cloudflare accounts help)
  %[1]s cloudflare zones list|get|set            zones with settings toggles (set takes --dry-run)
  %[1]s cloudflare zone security get|set   ssl mode, always https, hsts and min TLS of a zone (set takes --dry-run and --otp)
  %[1]s cloudflare dns list|add|set|rm|export|import   DNS records of a zone, zone file import and export
  %[1]s cloudflare tunnels list|create|delete|run|run-here|status|hostnames set   tunnels, their connector commands and public hostnames
  %[1]s cloudflare grants list|add|update|remove|me   team grants on Cloudflare scopes (see cloudflare grants help)
  %[1]s cloudflare certs list|issue|revoke|ssl-mode   edge and origin certificates, issue and revoke origin certs, zone SSL mode (see cloudflare certs help)
  %[1]s cloudflare access list|add|update|remove   Access applications and who may sign in (see cloudflare access help)
  %[1]s cloudflare r2 list|create|delete|public|use-for-backups|use-for-storage   R2 buckets, public access, backup targets (see cloudflare r2 help)
  %[1]s cloudflare overview   Health, drift, protection posture, expiring certificates and recent activity
  %[1]s cloudflare cache status|purge|dev-mode ZONE_ID   Zone cache status, purge and development mode (see cloudflare cache help)
  %[1]s cloudflare analytics show ZONE_ID   Zone traffic, cache ratio and errors
  %[1]s cloudflare workers|pages list|deployments|rollback   Workers scripts and Pages projects, deployments and rollback (see cloudflare workers help)
  %[1]s cloudflare activity [show ID]   merged feed of Levelrail changes, sync runs and Cloudflare audit logs (see cloudflare activity help)
  %[1]s cloudflare protect status|plan|apply|rollouts|close-ports|rollback   exposure, plan, apply and undo putting the dashboard or an app behind a tunnel and Access
  %[1]s cloudflare tokens list|mint|revoke   Root only (beta): API tokens, mint one scoped token and revoke (see cloudflare tokens help)
  %[1]s cloudflare registrar list|set   Root only (beta): domain registration, auto renew and lock
  %[1]s cloudflare sync|inventory|drift          cached inventory, drift and its resolution (see cloudflare drift help)

Roll needs a user token with API Tokens Write; otherwise create a new token and run connect (Replace).
Use a scoped API token (%[2]s). Global API Keys are refused.
`, prog, cloudflarehub.TokensURL)
}

func cloudflareCommands() map[string]apiCmd {
	var allowNarrower bool
	var tokenFile string
	var yes bool
	cmds := map[string]apiCmd{
		"connect": {label: "cloudflare connect", usage: cloudflareUsage,
			setup: func(fs *flag.FlagSet) {
				fs.BoolVar(&allowNarrower, "allow-narrower", false, "let a token with fewer rights replace the stored one")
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
				out, err := c.ConnectCloudflareHub(ctx, token, allowNarrower)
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
		"roll": {label: "cloudflare roll", usage: cloudflareUsage,
			setup: func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "skip the confirmation prompt") },
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				if !yes && inputDisabled(os.Stdin) {
					return nil, nil, newValidationError("%s", "roll needs confirmation but input is disabled: pass --yes")
				}
				if !yes && !confirmRoll(os.Stdin) {
					return nil, nil, errors.New("roll cancelled, nothing changed")
				}
				out, err := c.RollCloudflareHub(ctx)
				return out, func(w io.Writer) { printCloudflareStatus(w, out) }, err
			}},
		"disconnect": {label: "cloudflare disconnect", usage: cloudflareUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				err := c.DisconnectCloudflareHub(ctx)
				return map[string]bool{"connected": false}, func(w io.Writer) { _, _ = fmt.Fprintln(w, "cloudflare disconnected") }, err
			}},
	}
	for k, v := range cloudflareInventoryCommands() {
		cmds[k] = v
	}
	return cmds
}

func confirmRoll(in io.Reader) bool {
	_, _ = fmt.Fprint(os.Stderr, "Roll the stored Cloudflare token? The old value stops working. [y/N] ")
	line, _ := bufio.NewReader(in).ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "y" || a == "yes"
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
