package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runCloudflareZones(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: cc46254e667e
	return dispatchSub(prog, "cloudflare zones", cloudflareZonesUsage, cloudflareZonesCommands(), args, stdout, stderr, lookupEnv)
}

func cloudflareZonesUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare zones list                      zones the token sees with plan, status and main settings
  %[1]s cloudflare zones get <zone>                one zone by id or name
  %[1]s cloudflare zones set <zone> [flags]        change zone settings and print the diff

Flags for set: --ssl off|flexible|full|strict, --always-https on|off, --min-tls 1.0|1.1|1.2|1.3,
--development-mode on|off, --cache-level aggressive|basic|simplified, --dry-run (print the diff, change nothing), --otp <code> (authenticator code to apply a critical change).
`, prog)
}

func cloudflareZonesCommands() map[string]apiCmd {
	var ssl, https, minTLS, dev, cache, otp string
	var dry bool
	return map[string]apiCmd{
		"list": {label: "cloudflare zones list", usage: cloudflareZonesUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.ListCloudflareZones(ctx)
				return out, func(w io.Writer) { printCloudflareZones(w, out) }, err
			}},
		"get": {label: "cloudflare zones get", usage: cloudflareZonesUsage, args: 1,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.GetCloudflareZone(ctx, pos[0])
				return out, func(w io.Writer) { printCloudflareZones(w, []apiclient.CloudflareZone{out}) }, err
			}},
		"set": {label: "cloudflare zones set", usage: cloudflareZonesUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&ssl, "ssl", "", "ssl mode: off, flexible, full or strict")
				fs.StringVar(&https, "always-https", "", "always use https: on or off")
				fs.StringVar(&minTLS, "min-tls", "", "minimum TLS version: 1.0, 1.1, 1.2 or 1.3")
				fs.StringVar(&dev, "development-mode", "", "development mode: on or off")
				fs.StringVar(&cache, "cache-level", "", "cache level: aggressive, basic or simplified")
				fs.BoolVar(&dry, "dry-run", false, "print the diff without changing anything")
				fs.StringVar(&otp, "otp", "", "authenticator code, needed to apply a critical change such as the ssl mode")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				p := apiclient.CloudflareZoneSettingsPatch{DryRun: dry}
				for _, f := range []struct {
					v   string
					dst **string
				}{{ssl, &p.SSL}, {https, &p.AlwaysUseHTTPS}, {minTLS, &p.MinTLSVersion}, {dev, &p.DevelopmentMode}, {cache, &p.CacheLevel}} {
					if f.v != "" {
						v := f.v
						*f.dst = &v
					}
				}
				if p.SSL == nil && p.AlwaysUseHTTPS == nil && p.MinTLSVersion == nil && p.DevelopmentMode == nil && p.CacheLevel == nil {
					return nil, nil, errors.New("give at least one setting flag, for example --ssl strict")
				}
				out, err := c.PatchCloudflareZoneSettings(apiclient.WithStepUpOTP(ctx, otp), pos[0], p)
				err = stepUpHint(err)
				return out, func(w io.Writer) { printCloudflareOutcome(w, out) }, err
			}},
	}
}

func printCloudflareZones(w io.Writer, zones []apiclient.CloudflareZone) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ZONE\tID\tPLAN\tSTATUS\tSSL\tHTTPS\tMIN TLS\tDEV\tCACHE")
	for _, z := range zones {
		s := z.Settings
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", z.Name, z.ID, orDash(z.Plan), orDash(z.Status),
			orDash(s.SSL), orDash(s.AlwaysUseHTTPS), orDash(s.MinTLSVersion), orDash(s.DevelopmentMode), orDash(s.CacheLevel))
	}
	_ = tw.Flush()
}

func printCloudflareOutcome(w io.Writer, o apiclient.CloudflareOutcome) {
	state := "applied"
	switch {
	case o.DryRun:
		state = "dry run, nothing changed"
	case len(o.Plan.Diff) == 0:
		state = "already as requested"
	}
	_, _ = fmt.Fprintf(w, "%s %s %s (%s)\n", o.Plan.Action, o.Plan.Resource, o.Plan.ID, state)
	if o.Plan.Critical {
		_, _ = fmt.Fprintf(w, "  critical: %s\n", o.Plan.Reason)
	}
	for _, d := range o.Plan.Diff {
		_, _ = fmt.Fprintf(w, "  %s: %s -> %s\n", d.Field, strings.TrimSpace(fmt.Sprint(d.Before)), strings.TrimSpace(fmt.Sprint(d.After)))
	}
}

// stepUpHint tells a caller who hit the step-up gate how to pass it.
func stepUpHint(err error) error {
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) && apiErr.Code == apiclient.StepUpRequiredCode {
		return fmt.Errorf("%w (this change is critical: rerun with --otp <authenticator code>)", err)
	}
	return err
}
