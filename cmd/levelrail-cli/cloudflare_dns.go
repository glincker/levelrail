package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runCloudflareDNS(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: b7f4e64dc8a7
	return dispatchSub(prog, "cloudflare dns", cloudflareDNSUsage, cloudflareDNSCommands(), args, stdout, stderr, lookupEnv)
}

func cloudflareDNSUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare dns list --zone Z                         records of a zone with their owner
  %[1]s cloudflare dns add --zone Z --type T --name N --content C [--ttl S] [--proxied] [--priority P] [--comment TEXT]
  %[1]s cloudflare dns set <id> --zone Z [same flags]       change a record
  %[1]s cloudflare dns rm <id> --zone Z                      delete a record
  %[1]s cloudflare dns export --zone Z [--format bind|json]  print the zone file, redirect with > file
  %[1]s cloudflare dns import --zone Z --file F [--format bind|json] [--mode merge|replace] [--dry-run]

Records Levelrail did not create answer 409 on set and rm; --force edits them anyway and needs --otp <authenticator code>.
Replace imports and imports that change many records need --otp too. A dry run needs none.
`, prog)
}

type cloudflareDNSFlags struct {
	zone, typ, name, content, comment, format, file, mode, otp string
	ttl, priority                                              int
	proxied, force, dry                                        bool
}

func (f *cloudflareDNSFlags) zoneFlag(fs *flag.FlagSet) {
	fs.StringVar(&f.zone, "zone", "", "zone name or id")
}

func (f *cloudflareDNSFlags) recordFlags(fs *flag.FlagSet) {
	f.zoneFlag(fs)
	fs.StringVar(&f.typ, "type", "", "record type: A, AAAA, CNAME, MX, TXT, SRV, CAA or NS")
	fs.StringVar(&f.name, "name", "", "record name, full or relative to the zone")
	fs.StringVar(&f.content, "content", "", "record content")
	fs.StringVar(&f.comment, "comment", "", "comment kept on the record")
	fs.IntVar(&f.ttl, "ttl", 0, "ttl in seconds, 1 or empty for automatic")
	fs.IntVar(&f.priority, "priority", -1, "priority for MX and SRV")
	fs.BoolVar(&f.proxied, "proxied", false, "send traffic through the Cloudflare proxy (A, AAAA, CNAME)")
}

func (f *cloudflareDNSFlags) needZone() error {
	if f.zone == "" {
		return errors.New("--zone is required")
	}
	return nil
}

func (f *cloudflareDNSFlags) record() apiclient.CloudflareDNSRecord {
	rec := apiclient.CloudflareDNSRecord{Type: f.typ, Name: f.name, Content: f.content, TTL: f.ttl, Proxied: f.proxied, Comment: f.comment}
	if f.priority >= 0 {
		p := f.priority
		rec.Priority = &p
	}
	return rec
}

// patch sends only what the caller named, so an unset flag never overwrites a field.
func (f *cloudflareDNSFlags) patch(fs *flag.FlagSet) apiclient.CloudflareDNSPatch {
	var p apiclient.CloudflareDNSPatch
	fs.Visit(func(fl *flag.Flag) {
		switch fl.Name {
		case "type":
			p.Type = &f.typ
		case "name":
			p.Name = &f.name
		case "content":
			p.Content = &f.content
		case "comment":
			p.Comment = &f.comment
		case "ttl":
			p.TTL = &f.ttl
		case "priority":
			p.Priority = &f.priority
		case "proxied":
			p.Proxied = &f.proxied
		}
	})
	return p
}

func cloudflareDNSCommands() map[string]apiCmd {
	var f cloudflareDNSFlags
	var setFS *flag.FlagSet
	return map[string]apiCmd{
		"list": {label: "cloudflare dns list", usage: cloudflareDNSUsage,
			setup: f.zoneFlag,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				if err := f.needZone(); err != nil {
					return nil, nil, err
				}
				out, err := c.ListCloudflareDNS(ctx, f.zone)
				return out, func(w io.Writer) { printCloudflareDNS(w, out) }, err
			}},
		"add": {label: "cloudflare dns add", usage: cloudflareDNSUsage,
			setup: f.recordFlags,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				if err := f.needZone(); err != nil {
					return nil, nil, err
				}
				out, err := c.CreateCloudflareDNS(ctx, f.zone, f.record())
				return out, func(w io.Writer) { printCloudflareDNS(w, []apiclient.CloudflareDNSRecord{out}) }, err
			}},
		"set": {label: "cloudflare dns set", usage: cloudflareDNSUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				setFS = fs
				f.recordFlags(fs)
				fs.BoolVar(&f.force, "force", false, "change a record Levelrail did not create (needs --otp)")
				fs.StringVar(&f.otp, "otp", "", "authenticator code, needed with --force")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				if err := f.needZone(); err != nil {
					return nil, nil, err
				}
				out, err := c.PatchCloudflareDNS(apiclient.WithStepUpOTP(ctx, f.otp), f.zone, pos[0], f.patch(setFS), f.force)
				err = stepUpHint(err)
				return out, func(w io.Writer) { printCloudflareDNS(w, []apiclient.CloudflareDNSRecord{out}) }, err
			}},
		"rm": {label: "cloudflare dns rm", usage: cloudflareDNSUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				f.zoneFlag(fs)
				fs.BoolVar(&f.force, "force", false, "delete a record Levelrail did not create (needs --otp)")
				fs.StringVar(&f.otp, "otp", "", "authenticator code, needed with --force")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				if err := f.needZone(); err != nil {
					return nil, nil, err
				}
				err := stepUpHint(c.DeleteCloudflareDNS(apiclient.WithStepUpOTP(ctx, f.otp), f.zone, pos[0], f.force))
				return map[string]any{"id": pos[0], "deleted": err == nil}, func(w io.Writer) { _, _ = fmt.Fprintln(w, "deleted", pos[0]) }, err
			}},
		"export": {label: "cloudflare dns export", usage: cloudflareDNSUsage,
			setup: func(fs *flag.FlagSet) {
				f.zoneFlag(fs)
				fs.StringVar(&f.format, "format", "bind", "bind or json")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				if err := f.needZone(); err != nil {
					return nil, nil, err
				}
				text, err := c.ExportCloudflareDNS(ctx, f.zone, f.format)
				return text, func(w io.Writer) { _, _ = io.WriteString(w, text) }, err
			}},
		"import": {label: "cloudflare dns import", usage: cloudflareDNSUsage,
			setup: func(fs *flag.FlagSet) {
				f.zoneFlag(fs)
				fs.StringVar(&f.file, "file", "", "zone file or JSON to import, or - for stdin")
				fs.StringVar(&f.format, "format", "", "bind or json (default: json for a .json file, else bind)")
				fs.StringVar(&f.mode, "mode", "merge", "merge adds and updates, replace also deletes what the file lacks")
				fs.BoolVar(&f.dry, "dry-run", false, "print the plan and change nothing")
				fs.StringVar(&f.otp, "otp", "", "authenticator code, needed for replace and for bulk imports")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				if err := f.needZone(); err != nil {
					return nil, nil, err
				}
				if f.file == "" {
					return nil, nil, errors.New("--file is required (a path, or - for stdin)")
				}
				content, err := readImportFile(f.file)
				if err != nil {
					return nil, nil, err
				}
				format := f.format
				if format == "" {
					format = "bind"
					if len(f.file) > 5 && f.file[len(f.file)-5:] == ".json" {
						format = "json"
					}
				}
				out, err := c.ImportCloudflareDNS(apiclient.WithStepUpOTP(ctx, f.otp), f.zone,
					apiclient.CloudflareDNSImportRequest{Format: format, Content: content, Mode: f.mode, DryRun: f.dry})
				err = stepUpHint(err)
				return out, func(w io.Writer) { printCloudflareDNSImport(w, out, f.dry) }, err
			}},
	}
}

func readImportFile(path string) (string, error) {
	var b []byte
	var err error
	if path == "-" {
		b, err = io.ReadAll(os.Stdin)
	} else {
		b, err = os.ReadFile(path) //nolint:gosec // the operator names the file to import
	}
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return string(b), nil
}

func printCloudflareDNS(w io.Writer, recs []apiclient.CloudflareDNSRecord) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tTYPE\tNAME\tCONTENT\tTTL\tPROXIED\tOWNER")
	for _, r := range recs {
		owner := "-"
		if r.ManagedBy != nil {
			owner = *r.ManagedBy
		}
		content := r.Content
		if r.Priority != nil {
			content = fmt.Sprintf("%d %s", *r.Priority, content)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%t\t%s\n", r.ID, r.Type, r.Name, content, r.TTL, r.Proxied, owner)
	}
	_ = tw.Flush()
}

func printCloudflareDNSImport(w io.Writer, o apiclient.CloudflareDNSImportResult, dry bool) {
	state := "applied"
	switch {
	case dry:
		state = "dry run, nothing changed"
	case !o.Applied:
		state = "not applied"
	}
	_, _ = fmt.Fprintf(w, "%d to create, %d to update, %d to delete (%s)\n", len(o.Plan.Create), len(o.Plan.Update), len(o.Plan.Delete), state)
	for _, r := range o.Plan.Create {
		_, _ = fmt.Fprintf(w, "  + %s %s %s\n", r.Type, r.Name, r.Content)
	}
	for _, ch := range o.Plan.Update {
		_, _ = fmt.Fprintf(w, "  ~ %s %s %s -> %s\n", ch.After.Type, ch.After.Name, ch.Before.Content, ch.After.Content)
	}
	for _, r := range o.Plan.Delete {
		_, _ = fmt.Fprintf(w, "  - %s %s %s\n", r.Type, r.Name, r.Content)
	}
	for _, e := range o.Errors {
		_, _ = fmt.Fprintf(w, "  ! %s %s: %s\n", e.Type, e.Name, e.Error)
	}
}
