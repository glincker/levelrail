package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func nodesGuardrailsUsage(prog string) string {
	// ref: e7aaaaa23763
	return fmt.Sprintf(`Usage:
  %[1]s nodes guardrails set <node> [--disk-warn-free-pct N] [--disk-crit-free-pct N] [--inode-warn-free-pct N] [--inode-crit-free-pct N] [--mem-warn-avail-pct N] [--mem-crit-avail-pct N] [--swap-warn-used-pct N] [--swap-crit-used-pct N] [--auto-clean=BOOL] [flags]

Changes only the flags you pass. A threshold set to "default" drops the node's
override. 'nodes capacity <node>' shows the headroom against them.
`, prog)
}

// guardrailFields names each threshold flag and the setting it writes.
func guardrailFields(s *apiclient.NodeGuardrailSettings) map[string]**float64 {
	return map[string]**float64{
		"disk-warn-free-pct": &s.DiskWarnFreePct, "disk-crit-free-pct": &s.DiskCritFreePct,
		"inode-warn-free-pct": &s.InodeWarnFreePct, "inode-crit-free-pct": &s.InodeCritFreePct,
		"mem-warn-avail-pct": &s.MemWarnAvailPct, "mem-crit-avail-pct": &s.MemCritAvailPct,
		"swap-warn-used-pct": &s.SwapWarnUsedPct, "swap-crit-used-pct": &s.SwapCritUsedPct,
	}
}

func runNodesGuardrails(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var flags *flag.FlagSet
	var autoClean bool
	set := apiCmd{label: "nodes guardrails set", usage: nodesGuardrailsUsage, args: 1,
		setup: func(fs *flag.FlagSet) {
			flags = fs
			for name := range guardrailFields(&apiclient.NodeGuardrailSettings{}) {
				fs.String(name, "", `percent, or "default"`)
			}
			fs.BoolVar(&autoClean, "auto-clean", false, "clean up automatically when space runs low")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			current, err := c.GetNodeCapacity(ctx, pos[0])
			if err != nil {
				return nil, nil, err
			}
			settings := current.Settings
			if err := applyGuardrailFlags(flags, &settings, autoClean); err != nil {
				return nil, nil, err
			}
			out, err := c.UpdateNodeGuardrails(ctx, pos[0], settings)
			if err != nil {
				return nil, nil, err
			}
			next := nextCommand(prog, "nodes", "capacity", pos[0])
			return withNext{out, next}, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "guardrails saved for node %s\n", pos[0])
				printNext(w, next)
			}, nil
		}}
	return dispatchSub(prog, "nodes guardrails", nodesGuardrailsUsage, map[string]apiCmd{"set": set}, args, stdout, stderr, lookupEnv)
}

// applyGuardrailFlags overlays the passed flags on the node's current settings,
// because the PUT replaces all of them.
func applyGuardrailFlags(fs *flag.FlagSet, s *apiclient.NodeGuardrailSettings, autoClean bool) error {
	fields := guardrailFields(s)
	changed := false
	var bad error
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "auto-clean" {
			s.AutoClean, changed = autoClean, true
			return
		}
		field, ok := fields[f.Name]
		if !ok {
			return
		}
		changed = true
		v := strings.TrimSpace(f.Value.String())
		if v == "default" {
			*field = nil
			return
		}
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			bad = newValidationError("--%s %q must be a number or \"default\"", f.Name, v)
			return
		}
		*field = &n
	})
	if bad == nil && !changed {
		bad = newValidationError("nothing to change: pass a threshold flag or --auto-clean")
	}
	return bad
}
