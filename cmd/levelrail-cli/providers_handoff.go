package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/glincker/levelrail/internal/apiclient"
)

const handoffRecordMaxBytes = 1 << 20

func providersHandoffUsage(prog string) string {
	// ref: 8edf75884594
	return fmt.Sprintf(`Usage:
  %[1]s providers release NODE --to KEY-ID --confirm NODE [--out FILE]   hand a node to another instance: cordon, drain, revoke its certificate, print a signed record
  %[1]s providers claim PROFILE --record FILE [--host-key SHA256:...]    take over a released node (the host key must be confirmed)
  %[1]s providers claim PROFILE --force --node NAME [--host-key ...]     claim without a record when the old instance is gone
      add --acknowledge-other-holder to take a profile another instance still holds

A repeated release with the same --to returns the record again, or a new one once it expired.

The receiving instance must trust the releasing key first (providers profiles trust). A record is single use.
`, prog)
}

func nodeIDByName(ctx context.Context, c *apiclient.Client, ref string) (string, error) {
	nodes, err := c.ListNodes(ctx)
	if err != nil {
		return "", err
	}
	for _, n := range nodes {
		if n.ID == ref || n.Name == ref {
			return n.ID, nil
		}
	}
	return "", newValidationError("no node named %q", ref)
}

func runProviderRelease(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var to, confirm, outFile string
	setup := func(fs *flag.FlagSet) {
		fs.StringVar(&to, "to", "", "key id of the receiving instance")
		fs.StringVar(&confirm, "confirm", "", "the node name, typed again to confirm")
		fs.StringVar(&outFile, "out", "", "write the signed record to this file")
	}
	return cloudCall(prog, "providers release", args, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
		if len(pos) != 1 || to == "" {
			return nil, nil, newValidationError("usage: providers release NODE --to KEY-ID --confirm NODE [--out FILE]")
		}
		ctx := context.Background()
		id, err := nodeIDByName(ctx, c, pos[0])
		if err != nil {
			return nil, nil, err
		}
		var out cloudRow
		if err := c.NodeRelease(ctx, id, cloudRow{"to_key_id": to, "confirm": confirm}, &out); err != nil {
			return nil, nil, err
		}
		return out, func() {
			rec, _ := json.MarshalIndent(out["record"], "", "  ")
			if outFile != "" {
				if werr := os.WriteFile(outFile, append(rec, '\n'), 0o600); werr != nil { //nolint:gosec // the operator names the output file
					_, _ = fmt.Fprintf(stderr, "write %s: %v\n", outFile, werr)
					return
				}
				_, _ = fmt.Fprintf(stdout, "released %s to %s, record written to %s (expires %v)\n", pos[0], to, outFile, out["expires_at"])
			} else {
				_, _ = fmt.Fprintf(stdout, "%s\n", rec)
			}
			if ws, ok := out["warnings"].([]any); ok {
				for _, w := range ws {
					_, _ = fmt.Fprintf(stderr, "warning: %v\n", w)
				}
			}
		}, nil
	})
}

func runProviderClaim(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var recordFile, nodeName, hostKey, cpAddr string
	var force, keyInstalled, ackHolder bool
	setup := func(fs *flag.FlagSet) {
		fs.StringVar(&recordFile, "record", "", "signed release record file")
		fs.BoolVar(&force, "force", false, "claim without a record, for when the old instance is gone")
		fs.StringVar(&nodeName, "node", "", "node name, required with --force")
		fs.BoolVar(&ackHolder, "acknowledge-other-holder", false, "with --force, take a profile another instance still holds")
		fs.StringVar(&hostKey, "host-key", "", "host key fingerprint you confirmed")
		fs.StringVar(&cpAddr, "control-plane-addr", "", "address the new agent dials back")
		fs.BoolVar(&keyInstalled, "key-installed", false, "the adoption key is already on the machine")
	}
	return cloudCall(prog, "providers claim", args, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
		if len(pos) != 1 || (recordFile == "") == !force {
			return nil, nil, newValidationError("usage: providers claim PROFILE --record FILE | --force --node NAME")
		}
		if ackHolder && !force {
			return nil, nil, newValidationError("--acknowledge-other-holder only applies with --force")
		}
		ctx := context.Background()
		id, err := profileRef(ctx, c, pos[0])
		if err != nil {
			return nil, nil, err
		}
		body := cloudRow{}
		if hostKey != "" {
			body["host_key"] = hostKey
		}
		if cpAddr != "" {
			body["control_plane_addr"] = cpAddr
		}
		if keyInstalled {
			body["key_installed"] = true
		}
		if force {
			body["force"], body["node_name"] = true, nodeName
			if ackHolder {
				body["acknowledge_other_holder"] = true
			}
		} else {
			f, oerr := os.Open(recordFile) //nolint:gosec // the operator names the record file
			if oerr != nil {
				return nil, nil, fmt.Errorf("open %s: %w", recordFile, oerr)
			}
			defer func() { _ = f.Close() }()
			data, rerr := io.ReadAll(io.LimitReader(f, handoffRecordMaxBytes))
			if rerr != nil {
				return nil, nil, fmt.Errorf("read %s: %w", recordFile, rerr)
			}
			body["record"] = json.RawMessage(data)
		}
		var out cloudRow
		err = c.ClaimConnectionProfile(ctx, id, body, &out)
		return out, func() {
			_, _ = fmt.Fprintf(stdout, "claim: %v\n", out["status"])
			if res, ok := out["result"].(map[string]any); ok && out["status"] == "pending_host_key" {
				_, _ = fmt.Fprintf(stdout, "host keys: %v\nCompare with the machine console, then run again with --host-key.\n", res["host_keys"])
			}
			if ws, ok := out["warnings"].([]any); ok {
				for _, w := range ws {
					_, _ = fmt.Fprintf(stderr, "warning: %v\n", w)
				}
			}
		}, err
	})
}
