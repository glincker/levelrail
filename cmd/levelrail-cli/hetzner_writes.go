package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

type hetznerWriteFlags struct {
	dry     bool
	otp     string
	confirm string
	file    string
	clear   bool
	labels  stringList
}

func (f *hetznerWriteFlags) dryFlag(fs *flag.FlagSet) {
	// ref: a62caabb3b5f
	fs.BoolVar(&f.dry, "dry-run", false, "print the plan and change nothing")
}

func (f *hetznerWriteFlags) stepFlags(fs *flag.FlagSet) {
	f.dryFlag(fs)
	fs.StringVar(&f.otp, "otp", "", "authenticator code, needed for the destructive verbs")
}

func hetznerServerCommands() map[string]apiCmd {
	var f hetznerWriteFlags
	action := func(verb string, setup func(*flag.FlagSet)) apiCmd {
		return apiCmd{label: "hetzner server " + verb, usage: hetznerUsage, args: 1, setup: setup,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.HetznerServerAction(apiclient.WithStepUpOTP(ctx, f.otp), pos[0], verb, f.dry)
				return out, func(w io.Writer) { printHetznerWrite(w, out) }, stepUpHint(err)
			}}
	}
	return map[string]apiCmd{
		"poweron":  action("poweron", f.dryFlag),
		"reboot":   action("reboot", f.dryFlag),
		"shutdown": action("shutdown", f.stepFlags),
		"labels": {label: "hetzner server labels", usage: hetznerUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				f.dryFlag(fs)
				fs.Var(&f.labels, "label", "label key=value, repeatable; the list replaces every label")
				fs.BoolVar(&f.clear, "clear", false, "remove every label")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				labels, err := labelMap(f.labels)
				if err != nil {
					return nil, nil, err
				}
				if labels == nil {
					if !f.clear {
						return nil, nil, errors.New("give at least one --label key=value, or --clear to remove every label")
					}
					labels = map[string]string{}
				}
				out, err := c.HetznerSetServerLabels(ctx, pos[0], labels, f.dry)
				return out, func(w io.Writer) { printHetznerWrite(w, out) }, err
			}},
		"delete": {label: "hetzner server delete", usage: hetznerUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				f.stepFlags(fs)
				fs.StringVar(&f.confirm, "confirm", "", "the exact server name, required to delete")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				if f.confirm == "" && !f.dry {
					return nil, nil, errors.New("--confirm NAME is required to delete a server (use --dry-run to see the name)")
				}
				out, err := c.HetznerDeleteServer(apiclient.WithStepUpOTP(ctx, f.otp), pos[0], f.confirm, f.dry)
				return out, func(w io.Writer) { printHetznerWrite(w, out) }, stepUpHint(err)
			}},
	}
}

func hetznerFirewallCommands() map[string]apiCmd {
	var f hetznerWriteFlags
	return map[string]apiCmd{
		"rules-set": {label: "hetzner firewall rules-set", usage: hetznerUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				f.stepFlags(fs)
				fs.StringVar(&f.file, "file", "", "JSON file with the full rule list (an array, or {\"rules\": [...]}), or - for stdin")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				if f.file == "" {
					return nil, nil, errors.New("--file is required (a path, or - for stdin)")
				}
				text, err := readImportFile(f.file)
				if err != nil {
					return nil, nil, err
				}
				rules, err := parseHetznerRules(text)
				if err != nil {
					return nil, nil, err
				}
				out, err := c.HetznerSetFirewallRules(apiclient.WithStepUpOTP(ctx, f.otp), pos[0], rules, f.dry)
				return out, func(w io.Writer) { printHetznerWrite(w, out) }, stepUpHint(err)
			}},
	}
}

func hetznerActionCommands() map[string]apiCmd {
	return map[string]apiCmd{
		"get": {label: "hetzner action get", usage: hetznerUsage, args: 1,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.GetHetznerAction(ctx, pos[0])
				return out, func(w io.Writer) { printHetznerAction(w, out) }, err
			}},
	}
}

// parseHetznerRules accepts the bare array or an object holding it, so an exported rule list can be edited and sent back.
func parseHetznerRules(text string) ([]apiclient.HetznerFirewallRule, error) {
	var rules []apiclient.HetznerFirewallRule
	if err := json.Unmarshal([]byte(text), &rules); err == nil {
		return rules, nil
	}
	var wrapped struct {
		Rules []apiclient.HetznerFirewallRule `json:"rules"`
	}
	if err := json.Unmarshal([]byte(text), &wrapped); err != nil || wrapped.Rules == nil {
		return nil, errors.New("the rules file must be a JSON array of rules, or an object with a rules array")
	}
	return wrapped.Rules, nil
}

func printHetznerAction(w io.Writer, a apiclient.HetznerAction) {
	_, _ = fmt.Fprintf(w, "action %s %s: %s (%d%%)\n", a.ID, a.Command, a.Status, a.Progress)
	if a.Error != nil {
		_, _ = fmt.Fprintf(w, "error: %s\n", a.Error.Message)
	}
}

func printHetznerWrite(w io.Writer, o apiclient.HetznerWrite) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", o.Resource.Kind, o.Resource.ID, orDash(o.Resource.Name))
	_ = tw.Flush()
	if o.DryRun {
		change, _ := json.Marshal(o.Change)
		_, _ = fmt.Fprintf(w, "dry run, nothing changed. change: %s\n", change)
		if o.StepUp != nil && o.StepUp.Required {
			_, _ = fmt.Fprintf(w, "the real write needs step-up (%s): pass --otp CODE\n", o.StepUp.Reason)
		}
		return
	}
	if o.Labels != nil {
		pairs := make([]string, 0, len(o.Labels))
		for k, v := range o.Labels {
			pairs = append(pairs, k+"="+v)
		}
		_, _ = fmt.Fprintf(w, "labels now: %s\n", strings.Join(pairs, ", "))
	}
	for _, a := range o.Actions {
		_, _ = fmt.Fprintf(w, "started action %s (%s), poll with: hub hetzner action get %s\n", a.ID, a.Command, a.ID)
	}
}
