package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runCloudflareZone(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 1d5e830600a2
	if len(args) == 0 || args[0] != "security" {
		_, _ = fmt.Fprint(stderr, cloudflareZoneSecurityUsage(prog))
		return 2
	}
	return dispatchSub(prog, "cloudflare zone security", cloudflareZoneSecurityUsage, cloudflareZoneSecurityCommands(), args[1:], stdout, stderr, lookupEnv)
}

func cloudflareZoneSecurityUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare zone security get ZONE_ID
  %[1]s cloudflare zone security set ZONE_ID [--ssl MODE] [--always-https on|off] [--min-tls V] [--hsts on|off] [--hsts-max-age SECONDS]
      [--hsts-subdomains on|off] [--hsts-preload on|off] [--force] [--dry-run] [--otp CODE]

Lowering the ssl mode or min TLS, or turning off always https, hsts, subdomains or preload, or shortening the max age, is critical and needs --otp (a dry run needs none).
Moving to strict is critical too, and is refused while a proxied host has no valid origin certificate unless --force is given.
`, prog)
}

func zoneOnOff(name, v string) (bool, error) {
	switch v {
	case "on":
		return true, nil
	case "off":
		return false, nil
	}
	return false, errors.New(name + " must be on or off")
}

func cloudflareZoneSecurityCommands() map[string]apiCmd {
	var ssl, https, minTLS, hsts, subs, preload, otp string
	var maxAge int
	var dry, force bool
	return map[string]apiCmd{
		"get": {label: "cloudflare zone security get", usage: cloudflareZoneSecurityUsage, args: 1,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.GetCloudflareZoneSecurity(ctx, pos[0])
				return out, func(w io.Writer) { printCloudflareZoneSecurity(w, out) }, err
			}},
		"set": {label: "cloudflare zone security set", usage: cloudflareZoneSecurityUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&ssl, "ssl", "", "off, flexible, full or strict")
				fs.StringVar(&https, "always-https", "", "on or off")
				fs.StringVar(&minTLS, "min-tls", "", "1.0, 1.1, 1.2 or 1.3")
				fs.StringVar(&hsts, "hsts", "", "on or off")
				fs.IntVar(&maxAge, "hsts-max-age", 0, "hsts max age in seconds")
				fs.StringVar(&subs, "hsts-subdomains", "", "on or off")
				fs.StringVar(&preload, "hsts-preload", "", "on or off")
				fs.StringVar(&otp, "otp", "", "authenticator code, needed for a critical change")
				fs.BoolVar(&force, "force", false, "set strict even when a proxied host has no valid origin certificate")
				fs.BoolVar(&dry, "dry-run", false, "print the diff and change nothing")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				patch := map[string]any{}
				if ssl != "" {
					patch["ssl"] = ssl
				}
				if minTLS != "" {
					patch["min_tls"] = minTLS
				}
				sub := map[string]any{}
				for _, f := range []struct{ name, flagName, val string }{{"always_https", "always-https", https}, {"enabled", "hsts", hsts}, {"include_subdomains", "hsts-subdomains", subs}, {"preload", "hsts-preload", preload}} {
					if f.val == "" {
						continue
					}
					b, err := zoneOnOff("--"+f.flagName, f.val)
					if err != nil {
						return nil, nil, err
					}
					if f.name == "always_https" {
						patch[f.name] = b
					} else {
						sub[f.name] = b
					}
				}
				if maxAge > 0 {
					sub["max_age"] = maxAge
				}
				if len(sub) > 0 {
					patch["hsts"] = sub
				}
				if len(patch) == 0 {
					return nil, nil, errors.New("name at least one setting to change")
				}
				if force {
					patch["force"] = true
				}
				ctx = apiclient.WithStepUpOTP(ctx, otp)
				out, err := c.SetCloudflareZoneSecurity(ctx, pos[0], patch, dry)
				return out, func(w io.Writer) { printR2Done(w, dry, "change the security settings of", pos[0]) }, stepUpHint(err)
			}},
	}
}

func printCloudflareZoneSecurity(w io.Writer, s apiclient.CloudflareZoneSecurity) {
	_, _ = fmt.Fprintf(w, "ssl %s\nalways https %t\nmin tls %s\nhsts %t (max age %d, subdomains %t, preload %t)\n",
		s.SSL, s.AlwaysHTTPS, s.MinTLS, s.HSTS.Enabled, s.HSTS.MaxAge, s.HSTS.IncludeSubdomains, s.HSTS.Preload)
}
