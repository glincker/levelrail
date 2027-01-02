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
	"github.com/glincker/levelrail/internal/awshub/awsconsole"
)

func runAWS(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 32c4c771fc2f
	return dispatchSub(prog, "aws", awsUsage, awsCommands(), args, stdout, stderr, lookupEnv)
}

func awsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s aws connect --region R [--keys-file FILE|-] [--role-arn ARN] [--allow-narrower]   store an AWS credential and check what it can read
  %[1]s aws status                        connection and the last credential check
  %[1]s aws recheck                       re-check the stored credential
  %[1]s aws disconnect                    delete the stored credential
  %[1]s aws inventory --kind K [--limit N] [--offset N]   instances, security_groups, vpcs or hosted_zones

--keys-file holds the access key id on line 1, the secret access key on line 2 and an optional session token on line 3.
Without --keys-file the server's own credential chain is used, optionally assuming --role-arn.
Reading needs the ReadOnlyAccess policy or less. Create a user in the IAM console: %[2]s
`, prog, awsconsole.UsersURL)
}

func awsCommands() map[string]apiCmd {
	var allowNarrower bool
	var region, keysFile, roleARN, kind string
	var limit, offset int
	return map[string]apiCmd{
		"connect": {label: "aws connect", usage: awsUsage,
			setup: func(fs *flag.FlagSet) {
				fs.BoolVar(&allowNarrower, "allow-narrower", false, "let a credential with fewer rights replace the stored one")
				fs.StringVar(&region, "region", "", "AWS region such as eu-west-1")
				fs.StringVar(&keysFile, "keys-file", "", "file with access key id, secret and optional session token on separate lines, or - for stdin")
				fs.StringVar(&roleARN, "role-arn", "", "IAM role to assume with the server's own credential chain")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				if region == "" {
					return nil, nil, errors.New("--region is required")
				}
				req := apiclient.AWSConnectRequest{Region: region, RoleARN: roleARN, AllowNarrower: allowNarrower}
				if keysFile != "" {
					raw, err := readSecretBlockOrStdin(keysFile)
					if err != nil {
						return nil, nil, err
					}
					lines := strings.Fields(raw)
					if len(lines) < 2 || len(lines) > 3 {
						return nil, nil, errors.New("the keys file needs the access key id and the secret on separate lines, then an optional session token")
					}
					req.AccessKeyID, req.SecretAccessKey = lines[0], lines[1]
					if len(lines) == 3 {
						req.SessionToken = lines[2]
					}
				}
				out, err := c.ConnectAWSHub(ctx, req)
				return out, func(w io.Writer) { printAWSStatus(w, out) }, err
			}},
		"status": {label: "aws status", usage: awsUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.GetAWSHub(ctx)
				return out, func(w io.Writer) { printAWSStatus(w, out) }, err
			}},
		"recheck": {label: "aws recheck", usage: awsUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.RecheckAWSHub(ctx)
				return out, func(w io.Writer) { printAWSStatus(w, out) }, err
			}},
		"disconnect": {label: "aws disconnect", usage: awsUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				err := c.DisconnectAWSHub(ctx)
				return map[string]bool{"connected": false}, func(w io.Writer) { _, _ = fmt.Fprintln(w, "aws disconnected") }, err
			}},
		"inventory": {label: "aws inventory", usage: awsUsage,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&kind, "kind", "instances", "instances, security_groups, vpcs or hosted_zones")
				fs.IntVar(&limit, "limit", 0, "rows per page (0 uses the server default)")
				fs.IntVar(&offset, "offset", 0, "rows to skip")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.ListAWSInventory(ctx, kind, limit, offset)
				if out.Items == nil {
					out.Items = []apiclient.AWSItem{}
				}
				return out, func(w io.Writer) { printAWSInventory(w, out) }, err
			}},
	}
}

func printAWSStatus(w io.Writer, h apiclient.AWSHub) {
	if !h.Connected {
		_, _ = fmt.Fprintf(w, "aws is not connected. Create a read-only user at %s and run connect.\n", h.Help.TokenURL)
		return
	}
	state := "unknown"
	if h.Check != nil {
		state = h.Check.Status
	}
	_, _ = fmt.Fprintf(w, "aws connected (%s, %s), credential check: %s\n", h.Region, h.Mode, state)
	if h.Check != nil {
		_, _ = fmt.Fprintf(w, "readable: %s\n", strings.Join(h.Check.Readable, ", "))
		if len(h.Check.Missing) > 0 {
			_, _ = fmt.Fprintf(w, "not readable: %s\n", strings.Join(h.Check.Missing, ", "))
		}
	}
}

func printAWSInventory(w io.Writer, p apiclient.AWSInventoryPage) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tSTATUS\tLOCATION")
	for _, it := range p.Items {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", it.ID, orDash(it.Name), orDash(it.Status), orDash(it.Location))
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintf(w, "%d of %d %s\n", len(p.Items), p.Total, p.Kind)
}
