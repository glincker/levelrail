package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func statusSubPageSubs() map[string]apiCmd {
	// ref: de7fb3e5a64d
	return map[string]apiCmd{
		"list":       statusSubPageListCommand(),
		"add":        statusSubPageSaveCommand(false),
		"set":        statusSubPageSaveCommand(true),
		"components": statusSubPageComponentsCommand(),
		"delete": {label: "status-page pages delete", usage: statusPageUsage, args: 1,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				p, err := findStatusSubPage(ctx, c, pos[0])
				if err != nil {
					return nil, nil, err
				}
				err = c.DeleteStatusSubPage(ctx, p.ID)
				return map[string]string{"deleted": p.ID}, func(w io.Writer) { _, _ = fmt.Fprintf(w, "page %s deleted\n", p.ID) }, err
			}},
	}
}

// findStatusSubPage accepts a page id or its slug.
func findStatusSubPage(ctx context.Context, c *Client, ref string) (apiclient.StatusSubPage, error) {
	list, err := c.ListStatusSubPages(ctx)
	if err != nil {
		return apiclient.StatusSubPage{}, err
	}
	for _, p := range list {
		if p.ID == ref || p.Slug == ref {
			return p, nil
		}
	}
	return apiclient.StatusSubPage{}, newValidationError("no status page %q", ref)
}

func statusSubPageListCommand() apiCmd {
	return apiCmd{label: "status-page pages list", usage: statusPageUsage,
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			list, err := c.ListStatusSubPages(ctx)
			return list, func(w io.Writer) {
				tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "ID\tSLUG\tPUBLISHED\tPASSWORD\tCOMPONENTS\tTITLE")
				for _, p := range list {
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%t\t%t\t%d\t%s\n", p.ID, p.Slug, p.Enabled, p.PasswordProtected, len(p.ComponentIDs), flattenCell(p.Title))
				}
				_ = tw.Flush()
			}, err
		}}
}

func statusSubPageSaveCommand(update bool) apiCmd {
	var (
		slug, title, desc, accent, logo, about, website      string
		enable, disable, noindex, powered, stdin, removePass bool
		fsRef                                                *flag.FlagSet
	)
	cmd := apiCmd{label: "status-page pages add", usage: statusPageUsage,
		setup: func(fs *flag.FlagSet) {
			fsRef = fs
			fs.StringVar(&slug, "slug", "", "address name in /public/status/p/<slug>")
			fs.StringVar(&title, "title", "", "page title")
			fs.StringVar(&desc, "description", "", "short description under the title")
			fs.StringVar(&accent, "accent", "", "brand colour as #RRGGBB (empty clears)")
			fs.StringVar(&logo, "logo-url", "", "https URL of the logo image (empty clears)")
			fs.StringVar(&about, "about", "", "plain text about section (empty clears)")
			fs.StringVar(&website, "website", "", "link to your website (empty clears)")
			fs.BoolVar(&enable, "enable", false, "publish the page")
			fs.BoolVar(&disable, "disable", false, "unpublish the page")
			fs.BoolVar(&noindex, "noindex", false, "ask search engines not to index the page")
			fs.BoolVar(&powered, "powered-by", true, "show the powered by credit in the footer")
			fs.BoolVar(&stdin, "password-stdin", false, "set the page password from the first line of stdin")
			fs.BoolVar(&removePass, "remove-password", false, "remove the page password")
		}}
	cmd.run = func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
		if enable && disable {
			return nil, nil, newValidationError("--enable and --disable are mutually exclusive")
		}
		if stdin && removePass {
			return nil, nil, newValidationError("--password-stdin and --remove-password are mutually exclusive")
		}
		var patch apiclient.StatusSubPagePatch
		fsRef.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "slug":
				patch.Slug = &slug
			case "title":
				patch.Title = &title
			case "description":
				patch.Description = &desc
			case "accent":
				patch.Accent = &accent
			case "logo-url":
				patch.LogoURL = &logo
			case "about":
				patch.About = &about
			case "website":
				patch.Website = &website
			case "noindex":
				patch.NoIndex = &noindex
			case "powered-by":
				patch.PoweredBy = &powered
			}
		})
		if enable || disable {
			patch.Enabled = &enable
		}
		if removePass {
			empty := ""
			patch.Password = &empty
		}
		if stdin {
			line, err := readTyped(os.Stdin)
			if err != nil && !errors.Is(err, io.EOF) {
				return nil, nil, fmt.Errorf("read password: %w", err)
			}
			pw := strings.TrimRight(line, "\r\n")
			if pw == "" {
				return nil, nil, newValidationError("--password-stdin read an empty password")
			}
			patch.Password = &pw
		}
		var (
			p    apiclient.StatusSubPage
			err  error
			verb = "added"
		)
		if update {
			verb = "updated"
			cur, ferr := findStatusSubPage(ctx, c, pos[0])
			if ferr != nil {
				return nil, nil, ferr
			}
			p, err = c.UpdateStatusSubPage(ctx, cur.ID, patch)
		} else {
			if slug == "" {
				return nil, nil, newValidationError("--slug is required")
			}
			p, err = c.CreateStatusSubPage(ctx, patch)
		}
		return p, func(w io.Writer) { _, _ = fmt.Fprintf(w, "page %s %s at %s\n", p.ID, verb, p.PublicPath) }, err
	}
	if update {
		cmd.label, cmd.args = "status-page pages set", 1
	}
	return cmd
}

func statusSubPageComponentsCommand() apiCmd {
	var (
		components stringList
		none       bool
	)
	return apiCmd{label: "status-page pages components", usage: statusPageUsage, args: 1,
		setup: func(fs *flag.FlagSet) {
			fs.Var(&components, "component", "component id or public name shown on this page (repeatable, replaces the list)")
			fs.BoolVar(&none, "none", false, "move every component back to the main page")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if (len(components) == 0) != none {
				return nil, nil, newValidationError("give --component (repeatable) or --none")
			}
			p, err := findStatusSubPage(ctx, c, pos[0])
			if err != nil {
				return nil, nil, err
			}
			ids, err := resolveRefValues(ctx, c, refStatusComponent, "component", components, os.Stderr)
			if err != nil {
				return nil, nil, err
			}
			p, err = c.SetStatusSubPageComponents(ctx, p.ID, ids)
			return p, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "page %s now shows %d component(s)\n", p.ID, len(p.ComponentIDs))
			}, err
		}}
}
