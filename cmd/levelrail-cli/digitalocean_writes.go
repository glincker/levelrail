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

type digitalOceanWriteFlags struct {
	dry                         bool
	otp, file, name             string
	clear                       bool
	tags                        stringList
	typ, data, tag              string
	ttl, priority, port, weight int
	flags                       int
}

const digitalOceanUnset = -1

func (f *digitalOceanWriteFlags) dryFlag(fs *flag.FlagSet) {
	// ref: cca0c3712440
	fs.BoolVar(&f.dry, "dry-run", false, "print the plan and change nothing")
}

func (f *digitalOceanWriteFlags) stepFlags(fs *flag.FlagSet) {
	f.dryFlag(fs)
	fs.StringVar(&f.otp, "otp", "", "authenticator code, needed for the critical verbs")
}

func (f *digitalOceanWriteFlags) recordFlags(fs *flag.FlagSet) {
	fs.StringVar(&f.typ, "type", "", "record type, such as A, AAAA, CNAME, MX, TXT, SRV or CAA")
	fs.StringVar(&f.name, "name", "", "record name, @ for the domain itself")
	fs.StringVar(&f.data, "data", "", "record value")
	fs.StringVar(&f.tag, "tag", "", "CAA tag")
	fs.IntVar(&f.ttl, "ttl", 0, "time to live in seconds (0 keeps the default or current value)")
	fs.IntVar(&f.priority, "priority", digitalOceanUnset, "MX or SRV priority")
	fs.IntVar(&f.port, "port", digitalOceanUnset, "SRV port")
	fs.IntVar(&f.weight, "weight", digitalOceanUnset, "SRV weight")
	fs.IntVar(&f.flags, "flags", digitalOceanUnset, "CAA flags")
}

func (f *digitalOceanWriteFlags) record() apiclient.DigitalOceanRecord {
	opt := func(v int) *int {
		if v == digitalOceanUnset {
			return nil
		}
		return &v
	}
	return apiclient.DigitalOceanRecord{Type: f.typ, Name: f.name, Data: f.data, TTL: f.ttl, Tag: f.tag,
		Priority: opt(f.priority), Port: opt(f.port), Weight: opt(f.weight), Flags: opt(f.flags)}
}

func digitalOceanDropletCommands() map[string]apiCmd {
	var f digitalOceanWriteFlags
	action := func(verb string, setup func(*flag.FlagSet)) apiCmd {
		return apiCmd{label: "digitalocean droplet " + verb, usage: digitalOceanUsage, args: 1, setup: setup,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.DigitalOceanDropletAction(apiclient.WithStepUpOTP(ctx, f.otp), pos[0], verb, f.dry)
				return out, func(w io.Writer) { printDigitalOceanWrite(w, out) }, stepUpHint(err)
			}}
	}
	return map[string]apiCmd{
		"power_on":    action("power_on", f.dryFlag),
		"reboot":      action("reboot", f.dryFlag),
		"shutdown":    action("shutdown", f.dryFlag),
		"power_cycle": action("power_cycle", f.stepFlags),
		"power_off":   action("power_off", f.stepFlags),
		"snapshot": {label: "digitalocean droplet snapshot", usage: digitalOceanUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				f.dryFlag(fs)
				fs.StringVar(&f.name, "name", "", "snapshot name")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				if strings.TrimSpace(f.name) == "" {
					return nil, nil, errors.New("--name is required")
				}
				out, err := c.DigitalOceanSnapshotDroplet(ctx, pos[0], f.name, f.dry)
				return out, func(w io.Writer) { printDigitalOceanWrite(w, out) }, err
			}},
		"tags": {label: "digitalocean droplet tags", usage: digitalOceanUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				f.stepFlags(fs)
				fs.Var(&f.tags, "tag", "tag, repeatable; the list replaces every tag")
				fs.BoolVar(&f.clear, "clear", false, "remove every tag")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				if len(f.tags) == 0 && !f.clear {
					return nil, nil, errors.New("give at least one --tag, or --clear to remove every tag")
				}
				out, err := c.DigitalOceanSetDropletTags(apiclient.WithStepUpOTP(ctx, f.otp), pos[0], f.tags, f.dry)
				return out, func(w io.Writer) { printDigitalOceanWrite(w, out) }, digitalOceanTagsHint(stepUpHint(err))
			}},
	}
}

// digitalOceanTagsHint adds the tags a partly applied change left, so the operator sees the real state.
func digitalOceanTagsHint(err error) error {
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) && len(apiErr.Tags) > 0 {
		return fmt.Errorf("%w (tags now: %s)", err, strings.Join(apiErr.Tags, ", "))
	}
	return err
}

func digitalOceanFirewallCommands() map[string]apiCmd {
	var f digitalOceanWriteFlags
	return map[string]apiCmd{
		"rules-set": {label: "digitalocean firewall rules-set", usage: digitalOceanUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				f.stepFlags(fs)
				fs.StringVar(&f.file, "file", "", "JSON file with {\"inbound_rules\": [...], \"outbound_rules\": [...]}, or - for stdin; a missing direction stays as it is")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				if f.file == "" {
					return nil, nil, errors.New("--file is required (a path, or - for stdin)")
				}
				text, err := readImportFile(f.file)
				if err != nil {
					return nil, nil, err
				}
				var rules apiclient.DigitalOceanRules
				if err := json.Unmarshal([]byte(text), &rules); err != nil || (rules.Inbound == nil && rules.Outbound == nil) {
					return nil, nil, errors.New("the rules file must be a JSON object with inbound_rules and/or outbound_rules arrays")
				}
				out, err := c.DigitalOceanSetFirewallRules(apiclient.WithStepUpOTP(ctx, f.otp), pos[0], rules, f.dry)
				return out, func(w io.Writer) { printDigitalOceanWrite(w, out) }, stepUpHint(err)
			}},
	}
}

func digitalOceanRecordCommands() map[string]apiCmd {
	var f digitalOceanWriteFlags
	return map[string]apiCmd{
		"create": {label: "digitalocean record create", usage: digitalOceanUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				f.dryFlag(fs)
				f.recordFlags(fs)
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				if f.typ == "" || f.name == "" || f.data == "" {
					return nil, nil, errors.New("--type, --name and --data are required")
				}
				out, err := c.DigitalOceanCreateRecord(ctx, pos[0], f.record(), f.dry)
				return out, func(w io.Writer) { printDigitalOceanWrite(w, out) }, err
			}},
		"update": {label: "digitalocean record update", usage: digitalOceanUsage, args: 2,
			setup: func(fs *flag.FlagSet) {
				f.stepFlags(fs)
				f.recordFlags(fs)
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.DigitalOceanUpdateRecord(apiclient.WithStepUpOTP(ctx, f.otp), pos[0], pos[1], f.record(), f.dry)
				return out, func(w io.Writer) { printDigitalOceanWrite(w, out) }, stepUpHint(err)
			}},
		"delete": {label: "digitalocean record delete", usage: digitalOceanUsage, args: 2,
			setup: f.stepFlags,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.DigitalOceanDeleteRecord(apiclient.WithStepUpOTP(ctx, f.otp), pos[0], pos[1], f.dry)
				return out, func(w io.Writer) { printDigitalOceanWrite(w, out) }, stepUpHint(err)
			}},
	}
}

func digitalOceanActionCommands() map[string]apiCmd {
	return map[string]apiCmd{
		"get": {label: "digitalocean action get", usage: digitalOceanUsage, args: 1,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.GetDigitalOceanAction(ctx, pos[0])
				return out, func(w io.Writer) { printDigitalOceanAction(w, out) }, err
			}},
	}
}

func printDigitalOceanAction(w io.Writer, a apiclient.DigitalOceanAction) {
	_, _ = fmt.Fprintf(w, "action %s %s: %s\n", a.ID, a.Type, a.Status)
}

func printDigitalOceanWrite(w io.Writer, o apiclient.DigitalOceanWrite) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", o.Resource.Kind, orDash(o.Resource.ID), orDash(o.Resource.Name))
	_ = tw.Flush()
	if o.DryRun {
		change, _ := json.Marshal(o.Change)
		_, _ = fmt.Fprintf(w, "dry run, nothing changed. change: %s\n", change)
		if o.StepUp != nil && o.StepUp.Required {
			_, _ = fmt.Fprintf(w, "the real write needs step-up (%s): pass --otp CODE\n", o.StepUp.Reason)
		}
		return
	}
	if o.Tags != nil {
		_, _ = fmt.Fprintf(w, "tags now: %s\n", strings.Join(o.Tags, ", "))
	}
	if o.Record != nil {
		_, _ = fmt.Fprintf(w, "record %s %s %s %s\n", o.Record.ID, o.Record.Type, o.Record.Name, o.Record.Data)
	}
	for _, a := range o.Actions {
		_, _ = fmt.Fprintf(w, "started action %s (%s), poll with: hub digitalocean action get %s\n", a.ID, a.Type, a.ID)
	}
}
