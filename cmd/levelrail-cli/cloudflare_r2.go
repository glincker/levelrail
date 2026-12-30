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

func runCloudflareR2(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 7459d8b40d1e
	return dispatchSub(prog, "cloudflare r2", cloudflareR2Usage, cloudflareR2Commands(), args, stdout, stderr, lookupEnv)
}

func cloudflareR2Usage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare r2 list
  %[1]s cloudflare r2 create NAME [--location auto|wnam|enam|weur|eeur|apac|oc] [--storage-class Standard|InfrequentAccess] [--dry-run]
  %[1]s cloudflare r2 delete NAME [--force] [--dry-run] [--otp CODE]
  %[1]s cloudflare r2 public NAME [--r2-dev on|off] [--domain HOST --zone ZONE_ID [--off]] [--dry-run] [--otp CODE]
  %[1]s cloudflare r2 use-for-backups NAME --name TARGET [--create-bucket] [--key-id-file FILE --secret-file FILE|-] [--no-encrypt] [--dry-run]
  %[1]s cloudflare r2 use-for-storage NAME --name DESTINATION [--create-bucket] [--dry-run]

Delete is critical and needs --otp (a dry run needs none). It answers bucket_not_empty while objects remain (Levelrail never deletes objects)
and bucket_in_use while a backup target points at the bucket; --force overrides only the second.
Making a bucket public is critical and needs --otp; a custom domain also needs dns.write on its zone (32 character zone id).
use-for-backups creates a normal backup target on the bucket and tests the connection. Without key files it mints an R2 token scoped to that bucket and stores
the keys in the secret store; --create-bucket makes the bucket first when it is missing. Keys are never printed.
`, prog)
}

type cloudflareR2Flags struct {
	location, class, otp, r2dev, domain, zone, targetName, keyFile, secretFile string
	force, dry, off, noEncrypt, createBucket                                   bool
}

func cloudflareR2Commands() map[string]apiCmd {
	var f cloudflareR2Flags
	otpFlag := func(fs *flag.FlagSet) {
		fs.StringVar(&f.otp, "otp", "", "authenticator code, needed for critical changes")
		fs.BoolVar(&f.dry, "dry-run", false, "print the plan and change nothing")
	}
	return map[string]apiCmd{
		"list": {label: "cloudflare r2 list", usage: cloudflareR2Usage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.ListCloudflareR2Buckets(ctx)
				return out, func(w io.Writer) { printCloudflareR2(w, out) }, err
			}},
		"create": {label: "cloudflare r2 create", usage: cloudflareR2Usage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&f.location, "location", "", "location hint, auto by default")
				fs.StringVar(&f.class, "storage-class", "", "Standard (default) or InfrequentAccess")
				fs.BoolVar(&f.dry, "dry-run", false, "print the plan and change nothing")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.CreateCloudflareR2Bucket(ctx, pos[0], f.location, f.class, f.dry)
				return out, func(w io.Writer) { printR2Done(w, f.dry, "create", pos[0]) }, err
			}},
		"delete": {label: "cloudflare r2 delete", usage: cloudflareR2Usage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.BoolVar(&f.force, "force", false, "delete even while a backup target points at the bucket")
				otpFlag(fs)
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.DeleteCloudflareR2Bucket(apiclient.WithStepUpOTP(ctx, f.otp), pos[0], f.force, f.dry)
				return out, func(w io.Writer) { printR2Done(w, f.dry, "delete", pos[0]) }, stepUpHint(err)
			}},
		"public": {label: "cloudflare r2 public", usage: cloudflareR2Usage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&f.r2dev, "r2-dev", "", "on or off for the r2.dev URL")
				fs.StringVar(&f.domain, "domain", "", "custom domain to attach")
				fs.StringVar(&f.zone, "zone", "", "zone id of the custom domain")
				fs.BoolVar(&f.off, "off", false, "turn the custom domain off instead of on")
				otpFlag(fs)
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				req := apiclient.CloudflareR2PublicRequest{DryRun: f.dry}
				switch f.r2dev {
				case "":
				case "on", "off":
					v := f.r2dev == "on"
					req.R2Dev = &v
				default:
					return nil, nil, errors.New("--r2-dev must be on or off")
				}
				if f.domain != "" {
					req.Domain = &apiclient.CloudflareR2Domain{Domain: f.domain, ZoneID: f.zone, Enabled: !f.off}
				}
				if req.R2Dev == nil && req.Domain == nil {
					return nil, nil, errors.New("give --r2-dev, --domain or both")
				}
				out, err := c.SetCloudflareR2Public(apiclient.WithStepUpOTP(ctx, f.otp), pos[0], req)
				return out, func(w io.Writer) { printR2Done(w, f.dry, "update public access of", pos[0]) }, stepUpHint(err)
			}},
		"use-for-storage": {label: "cloudflare r2 use-for-storage", usage: cloudflareR2Usage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&f.targetName, "name", "", "name of the new storage destination")
				fs.BoolVar(&f.createBucket, "create-bucket", false, "create the bucket when it does not exist")
				fs.BoolVar(&f.dry, "dry-run", false, "print the plan and change nothing")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				if f.targetName == "" {
					return nil, nil, errors.New("--name is required")
				}
				req := apiclient.CloudflareR2BackupTargetRequest{Name: f.targetName, CreateBucket: f.createBucket, DryRun: f.dry}
				out, err := c.CreateCloudflareR2StorageDestination(ctx, pos[0], req)
				return out, func(w io.Writer) { printR2Done(w, f.dry, "create a storage destination on", pos[0]) }, err
			}},
		"use-for-backups": {label: "cloudflare r2 use-for-backups", usage: cloudflareR2Usage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&f.targetName, "name", "", "name of the new backup target")
				fs.StringVar(&f.keyFile, "key-id-file", "", "file holding the R2 access key id")
				fs.StringVar(&f.secretFile, "secret-file", "", "file holding the R2 secret access key, or - for stdin")
				fs.BoolVar(&f.noEncrypt, "no-encrypt", false, "leave dumps unencrypted")
				fs.BoolVar(&f.createBucket, "create-bucket", false, "create the bucket when it does not exist")
				fs.BoolVar(&f.dry, "dry-run", false, "print the plan and change nothing")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				if f.targetName == "" {
					return nil, nil, errors.New("--name is required")
				}
				if (f.keyFile == "") != (f.secretFile == "") {
					return nil, nil, errors.New("give --key-id-file and --secret-file together, or neither to mint a bucket token")
				}
				req := apiclient.CloudflareR2BackupTargetRequest{Name: f.targetName, CreateBucket: f.createBucket, DryRun: f.dry}
				if f.keyFile != "" {
					id, err := readSecretFileOrStdin(f.keyFile)
					if err != nil {
						return nil, nil, err
					}
					secret, err := readSecretFileOrStdin(f.secretFile)
					if err != nil {
						return nil, nil, err
					}
					req.AccessKeyID, req.SecretAccessKey = strings.TrimSpace(id), strings.TrimSpace(secret)
				}
				if f.noEncrypt {
					off := false
					req.EncryptDumps = &off
				}
				out, err := c.CreateCloudflareR2BackupTarget(ctx, pos[0], req)
				return out, func(w io.Writer) { printR2Done(w, f.dry, "create a backup target on", pos[0]) }, err
			}},
	}
}

func printR2Done(w io.Writer, dry bool, verb, name string) {
	if dry {
		_, _ = fmt.Fprintf(w, "would %s %s (dry run, nothing changed)\n", verb, name)
		return
	}
	_, _ = fmt.Fprintf(w, "done: %s %s\n", verb, name)
}

func printCloudflareR2(w io.Writer, l apiclient.CloudflareR2List) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "BUCKET\tLOCATION\tCLASS\tOBJECTS\tSIZE\tPUBLIC\tBACKUP TARGETS")
	for _, b := range l.Buckets {
		objects, size := "-", "-"
		if b.Objects != nil {
			objects = fmt.Sprint(*b.Objects)
		}
		if b.Bytes != nil {
			size = humanBytes(*b.Bytes)
		}
		var pub []string
		if b.Public.R2Dev {
			pub = append(pub, "r2.dev")
		}
		for _, d := range b.Public.Domains {
			if d.Enabled {
				pub = append(pub, d.Domain)
			}
		}
		var targets []string
		for _, t := range b.BackupTargets {
			targets = append(targets, t.Name)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", b.Name, b.Location, b.StorageClass, objects, size, orDash(strings.Join(pub, ",")), orDash(strings.Join(targets, ",")))
	}
	_ = tw.Flush()
	if s := l.Sources["cloudflare"]; s != "" && s != "ok" {
		_, _ = fmt.Fprintf(w, "source cloudflare: %s\n", s)
	}
}
