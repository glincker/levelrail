package main

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"time"
)

// runNodesProvision implements "nodes provision": POST
// /api/v1/nodes/provision. Creates a server at a cloud provider and
// starts it enrolling; poll "nodes provisions show <id>" for progress.
func runNodesProvision(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes provision", "print the new provision as JSON to stdout and nothing else", stderr)
	var provider, region, size, name, role, controlPlaneAddr string
	var allowSSHInbound bool
	fs.StringVar(&provider, "provider", "", "hetzner, digitalocean, vultr, linode, aws, azure, gcp or oracle (required)")
	fs.StringVar(&region, "region", "", "provider region/location id, from \"nodes providers list\"'s regions (required)")
	fs.StringVar(&size, "size", "", "provider server size/plan id (required); for oracle Flex shapes use the id from \"nodes providers sizes\", such as VM.Standard.A1.Flex:1:6")
	fs.StringVar(&name, "name", "", "name for the new node: lowercase letters, digits, hyphens (required)")
	fs.StringVar(&role, "role", "general", "general or build")
	fs.StringVar(&controlPlaneAddr, "control-plane-addr", "", "host:port the new server dials to reach this control plane's agent listener (default: this command's --api-url host, port 9443)")
	fs.BoolVar(&allowSSHInbound, "allow-ssh-inbound", false, "aws only: open a dedicated security group's TCP 22 to this instance, off by default")
	wait := fs.Bool("wait", false, "block until the server is ready or the provision fails")
	timeoutFlag := fs.String("timeout", "15m", "with --wait, give up and exit 6 after this long")
	poll := fs.Duration("poll-interval", opWaitPollInterval, "with --wait, how often to check")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesProvisionUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if provider == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--provider is required"))
	}
	if region == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--region is required"))
	}
	if size == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--size is required"))
	}
	if name == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--name is required"))
	}
	if controlPlaneAddr == "" {
		controlPlaneAddr = defaultControlPlaneAddr(apiURLFlag, lookupEnv, prog, profileFlag)
	}
	if controlPlaneAddr == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--control-plane-addr could not be derived from --api-url, pass it explicitly"))
	}

	var waitLimit time.Duration
	if *wait {
		d, err := parseOpTimeout(*timeoutFlag)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		waitLimit = d
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	provisioned, err := client.CreateNodeProvision(context.Background(), createNodeProvisionRequest{
		Provider: provider, Region: region, Size: size, Name: name, Role: role, ControlPlaneAddr: controlPlaneAddr,
		AllowSSHInbound: allowSSHInbound,
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create node provision: %w", err))
	}

	if *wait {
		return finishProvisionWait(prog, client, provisioned, waitLimit, *poll, stdout, stderr, jsonOut, of)
	}

	return writeResult(stdout, stderr, of, provisioned, func() {
		_, _ = fmt.Fprintf(stdout, "provision %s created, status: %s\n", provisioned.ID, provisioned.Status)
		_, _ = fmt.Fprintf(stdout, "poll with: %s nodes provisions show %s\n", prog, provisioned.ID)
	})
}

func finishProvisionWait(prog string, client *Client, started nodeProvisionResource, timeout, poll time.Duration, stdout, stderr io.Writer, jsonOut bool, of outputFlags) int {
	// The shared poller treats "succeeded" as done, so ready maps onto it.
	final, code, err := waitForOperation(context.Background(), timeout, poll, started,
		func(p nodeProvisionResource) string {
			if p.Status == "ready" {
				return "succeeded"
			}
			return p.Status
		},
		func(ctx context.Context) (nodeProvisionResource, bool, error) {
			p, err := client.GetNodeProvision(ctx, started.ID)
			return p, err == nil, err
		})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("follow node provision %q: %w", started.ID, err))
	}
	printed := writeResult(stdout, stderr, of, final, func() {
		_, _ = fmt.Fprintf(stdout, "provision %s: %s\n", final.ID, waitedStatus(final.Status, code))
		if code == exitOK {
			return
		}
		if final.FailureReason != "" {
			_, _ = fmt.Fprintf(stdout, "failure reason: %s\n", sanitizeServerText(final.FailureReason))
		}
		if final.Lifecycle != nil && final.Lifecycle.NextStep != "" {
			_, _ = fmt.Fprintf(stdout, "next step: %s\n", sanitizeServerText(final.Lifecycle.NextStep))
		}
		_, _ = fmt.Fprintf(stdout, "details: %s nodes provisions show %s\n", prog, final.ID)
	})
	if printed != exitOK {
		return printed
	}
	return code
}

// Derived from the API URL host plus the fixed agent port 9443; empty if the URL does not parse.
func defaultControlPlaneAddr(apiURLFlag string, lookupEnv func(string) (string, bool), prog, profileFlag string) string {
	profile := resolveProfile(profileFlag, lookupEnv)
	resolved := resolveAPIURL(apiURLFlag, lookupEnv, prog, profile)
	u, err := url.Parse(resolved)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	return u.Hostname() + ":9443"
}

func nodesProvisionUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes provision --provider NAME --region ID --size ID --name NAME [flags]

Creates a server at a cloud provider (Hetzner, DigitalOcean, Vultr, Linode, AWS, Azure,
GCP or Oracle) and starts it enrolling as a new node: a fresh join token is
minted, the server boots with a cloud-init script that installs Docker
if missing and runs the node agent, and this command returns immediately
with a provision id to poll.

A credential must already be stored for the chosen provider ("nodes
providers set-credential").

Flags:
  --provider string             hetzner, digitalocean, vultr, linode, aws, azure, gcp or oracle (required)
  --region string                provider region/location id, from "nodes providers list"'s regions (required)
  --size string                  provider server size/plan id (required)
  --name string                  name for the new node: lowercase letters, digits, hyphens (required)
  --role string                  general or build (default general)
  --control-plane-addr string   host:port the new server dials to reach this control plane's agent listener (default: --api-url's host, port 9443)
  --allow-ssh-inbound             aws only: open a dedicated security group's TCP 22 to this instance, off by default
  --token string                 API token (default: %[2]s env var, then the credentials file)
  --api-url string              control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string              named credentials profile to read (overrides APP_PROFILE, default "default")
  --wait                          block until ready or failed; exit 0 ready, 5 failed, 6 timed out
  --timeout duration            with --wait, give up after this long (default 15m)
  --poll-interval duration      with --wait, how often to check
  --json                           print the new provision as JSON to stdout, nothing else
  --output string                 output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string                  JMESPath expression to filter the result before printing
  -h, --help                      show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
