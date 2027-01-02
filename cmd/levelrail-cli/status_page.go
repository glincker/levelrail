package main

import (
	"context"
	"flag"
	"fmt"
	"html"
	"io"
	"net/url"
	"os"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runStatusPage dispatches "status-page <verb>": the operator side of the
// opt-in public status page.
func runStatusPage(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	top := map[string]apiCmd{"get": statusGetCommand(), "set": statusSetCommand(), "preview": statusPreviewCommand(), "uptime-report": statusUptimeReportCommand(), "badge": statusBadgeCommand()}
	compSubs := map[string]apiCmd{"list": statusComponentsListCommand(), "add": statusComponentAddCommand(), "set": statusComponentSetCommand(),
		"delete": statusDeleteCommand("component", func(ctx context.Context, c *Client, id string) error { return c.DeleteStatusComponent(ctx, id) })}
	if len(args) > 0 {
		switch args[0] {
		case "get", "set", "preview", "uptime-report", "badge":
			return dispatchSub(prog, "status-page", statusPageUsage, top, args, stdout, stderr, lookupEnv)
		case "components", "component":
			return dispatchSub(prog, "status-page components", statusPageUsage, compSubs, args[1:], stdout, stderr, lookupEnv)
		case "pages", "page":
			return dispatchSub(prog, "status-page pages", statusPageUsage, statusSubPageSubs(), args[1:], stdout, stderr, lookupEnv)
		case "domain":
			return dispatchSub(prog, "status-page domain", statusPageUsage, statusDomainSubs(), args[1:], stdout, stderr, lookupEnv)
		case "group", "groups":
			subs := map[string]apiCmd{"add": statusGroupAddCommand(), "list": statusGroupListCommand(), "rename": statusGroupRenameCommand(),
				"move": statusGroupMoveCommand(), "delete": statusDeleteCommand("group", func(ctx context.Context, c *Client, id string) error { return c.DeleteStatusGroup(ctx, id) })}
			return dispatchSub(prog, "status-page group", statusPageUsage, subs, args[1:], stdout, stderr, lookupEnv)
		case "webhooks", "webhook":
			return dispatchSub(prog, "status-page webhooks", statusPageUsage, statusWebhookSubs(), args[1:], stdout, stderr, lookupEnv)
		case "subscribers", "subscriber":
			return dispatchSub(prog, "status-page subscribers", statusPageUsage, statusSubscriberSubs(), args[1:], stdout, stderr, lookupEnv)
		case "templates", "template":
			return dispatchSub(prog, "status-page templates", statusPageUsage, statusTemplateSubs(), args[1:], stdout, stderr, lookupEnv)
		case "incidents":
			subs := map[string]apiCmd{"list": statusIncidentsListCommand(), "create": statusIncidentCreateCommand(), "update": statusIncidentUpdateCommand(),
				"delete": statusDeleteCommand("incident", func(ctx context.Context, c *Client, id string) error { return c.DeleteStatusIncident(ctx, id) })}
			return dispatchSub(prog, "status-page incidents", statusPageUsage, subs, args[1:], stdout, stderr, lookupEnv)
		}
	}
	return dispatchSub(prog, "status-page", statusPageUsage, top, args, stdout, stderr, lookupEnv)
}

func statusPageUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s status-page get
  %[1]s status-page set [--enable|--disable] [--title T] [--description D] [--domain HOST [--confirm-dashboard-risk]] [--accent #RRGGBB] [--logo-url URL]
                        [--about TEXT] [--website URL] [--noindex[=false]] [--powered-by[=false]]
  %[1]s status-page domain check [--refresh]
  %[1]s status-page domain dns [--confirm] [--replace]
  %[1]s status-page domain renew [--reason TEXT]
  %[1]s status-page preview
  %[1]s status-page uptime-report [--month YYYY-MM]
  %[1]s status-page badge <component> [--window 30d|90d] [--format md|html]
  %[1]s status-page pages list
  %[1]s status-page pages add --slug SLUG [--title T] [--enable] [--password-stdin]
  %[1]s status-page pages set <id|slug> [--enable|--disable] [--title T] [--description D] [--slug SLUG] [--accent #RRGGBB] [--logo-url URL]
                        [--about TEXT] [--website URL] [--noindex[=false]] [--powered-by[=false]] [--password-stdin|--remove-password]
  %[1]s status-page pages components <id|slug> --component ID_OR_NAME...|--none
  %[1]s status-page pages delete <id|slug>
  %[1]s status-page webhooks deliveries <id>
  %[1]s status-page webhooks missed <id>
  %[1]s status-page webhooks resend <id> [--failed] [--latest|--skip] [--yes]
  %[1]s status-page components list
  %[1]s status-page components add --kind app|domain|check --target T --name PUBLIC_NAME
  %[1]s status-page components set <id> [--group GROUP_ID_OR_NAME] [--description TEXT] [--name PUBLIC_NAME]
  %[1]s status-page components delete <id>
  %[1]s status-page subscribers list|export
  %[1]s status-page subscribers rm <id>
  %[1]s status-page group add --name NAME
  %[1]s status-page group list
  %[1]s status-page group rename <id> --name NAME
  %[1]s status-page group move <id> --position N
  %[1]s status-page group delete <id>
  %[1]s status-page incidents list
  %[1]s status-page incidents create --title T|--template ID_OR_NAME [--kind incident|maintenance] [--impact none|minor|major|critical] [--body TEXT] [--component ID_OR_NAME]... [--starts TIME --ends TIME]
  %[1]s status-page incidents update <id> --status S --body TEXT
  %[1]s status-page incidents delete <id>
  %[1]s status-page templates list
  %[1]s status-page templates create --name N --title T [--status S] [--impact I] [--body TEXT]
  %[1]s status-page templates update <id|name> [--name N] [--title T] [--status S] [--impact I] [--body TEXT]
  %[1]s status-page templates delete <id|name>
  %[1]s status-page webhooks list
  %[1]s status-page webhooks add --url HTTPS_URL [--label NAME] [--event TYPE]... [--page ID_OR_SLUG]
  %[1]s status-page webhooks rotate|pause|resume|delete|test <id>

The public page is off until "set --enable". Only the public component
names, statuses and operator-written announcements are ever published;
targets (app names, hostnames, check URLs) stay private.
`, prog)
}

func statusGetCommand() apiCmd {
	return apiCmd{label: "status-page get", usage: statusPageUsage,
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			s, err := c.GetStatusPage(ctx)
			return s, func(w io.Writer) { printStatusSettings(w, s) }, err
		}}
}

func statusUptimeReportCommand() apiCmd {
	var month string
	return apiCmd{label: "status-page uptime-report", usage: statusPageUsage,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&month, "month", "", "month as YYYY-MM (default: the current month)")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			rep, err := c.StatusUptimeReport(ctx, month)
			return rep, func(w io.Writer) {
				if len(rep.Rows) == 0 {
					_, _ = fmt.Fprintf(w, "no uptime data for %s yet\n", rep.Month)
					return
				}
				tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "COMPONENT\tKIND\tUPTIME\tPROBES\tDOWN")
				for _, r := range rep.Rows {
					up := "-"
					if r.Uptime != nil {
						up = fmt.Sprintf("%.2f%%", *r.Uptime)
					}
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\n", r.Component, r.Kind, up, r.Probes, r.DownProbe)
				}
				_ = tw.Flush()
			}, err
		}}
}

func statusSetCommand() apiCmd {
	var (
		enable, disable     bool
		title, desc, domain string
		accent, logo        string
		about, website      string
		noindex, powered    bool
		confirmRisk         bool
		fsRef               *flag.FlagSet
	)
	return apiCmd{label: "status-page set", usage: statusPageUsage,
		setup: func(fs *flag.FlagSet) {
			fsRef = fs
			fs.BoolVar(&enable, "enable", false, "publish the page")
			fs.BoolVar(&disable, "disable", false, "unpublish the page")
			fs.StringVar(&title, "title", "", "page title")
			fs.StringVar(&desc, "description", "", "short description under the title")
			fs.StringVar(&accent, "accent", "", "brand colour as #RRGGBB (empty clears)")
			fs.StringVar(&logo, "logo-url", "", "https URL of the logo image (empty clears)")
			fs.StringVar(&about, "about", "", "plain text about section (empty clears)")
			fs.StringVar(&website, "website", "", "link to your website (empty clears)")
			fs.BoolVar(&noindex, "noindex", false, "ask search engines not to index the page")
			fs.BoolVar(&powered, "powered-by", true, "show the powered by credit in the footer")
			fs.StringVar(&domain, "domain", "", "serve the page on this hostname (the ingress must route it to the control plane)")
			fs.BoolVar(&confirmRisk, "confirm-dashboard-risk", false, "use --domain even though a tunnel or proxy may serve the dashboard under it")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			if enable && disable {
				return nil, nil, newValidationError("--enable and --disable are mutually exclusive")
			}
			cur, err := c.GetStatusPage(ctx)
			if err != nil {
				return nil, nil, err
			}
			fsRef.Visit(func(f *flag.Flag) {
				switch f.Name {
				case "title":
					cur.Title = title
				case "description":
					cur.Description = desc
				case "domain":
					cur.CustomDomain = domain
				case "accent":
					cur.Accent = accent
				case "logo-url":
					cur.LogoURL = logo
				case "about":
					cur.About = about
				case "website":
					cur.Website = website
				case "noindex":
					cur.NoIndex = noindex
				case "powered-by":
					cur.PoweredBy = powered
				}
			})
			cur.ConfirmDashboardRisk = confirmRisk
			if enable {
				cur.Enabled = true
			}
			if disable {
				cur.Enabled = false
			}
			s, err := c.PutStatusPage(ctx, cur)
			return s, func(w io.Writer) { printStatusSettings(w, s) }, err
		}}
}

func printStatusSettings(w io.Writer, s apiclient.StatusPageSettings) {
	_, _ = fmt.Fprintf(w, "enabled: %t\ntitle: %s\ndescription: %s\ncustom domain: %s\npublic path: %s\n", s.Enabled, orDash(s.Title), orDash(s.Description), orDash(s.CustomDomain), orDash(s.PublicPath))
	_, _ = fmt.Fprintf(w, "accent: %s\nlogo url: %s\nabout: %s\nwebsite: %s\nnoindex: %t\npowered by: %t\n", orDash(s.Accent), orDash(s.LogoURL), orDash(s.About), orDash(s.Website), s.NoIndex, s.PoweredBy)
}

func statusPreviewCommand() apiCmd {
	return apiCmd{label: "status-page preview", usage: statusPageUsage,
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			v, err := c.StatusPagePreview(ctx)
			return v, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "%s: %s\n", v.Title, v.StatusText)
				tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
				for _, comp := range v.Components {
					up := "no data"
					if comp.Uptime90 != nil {
						up = fmt.Sprintf("%.2f%%", *comp.Uptime90)
					}
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", comp.Name, comp.Status, up)
				}
				_ = tw.Flush()
			}, err
		}}
}

func statusComponentsListCommand() apiCmd {
	return apiCmd{label: "status-page components list", usage: statusPageUsage,
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			list, err := c.ListStatusComponents(ctx)
			return list, func(w io.Writer) {
				tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "ID\tKIND\tTARGET\tPUBLIC NAME\tGROUP")
				for _, comp := range list {
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", comp.ID, comp.Kind, comp.Target, comp.DisplayName, orDash(comp.GroupID))
				}
				_ = tw.Flush()
			}, err
		}}
}

func statusComponentAddCommand() apiCmd {
	var kind, target, name string
	return apiCmd{label: "status-page components add", usage: statusPageUsage,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&kind, "kind", "", "app, domain or check (required)")
			fs.StringVar(&target, "target", "", "app name, hostname or http(s) URL (required, never published)")
			fs.StringVar(&name, "name", "", "public display name (required)")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			if kind == "" || target == "" || name == "" {
				return nil, nil, newValidationError("--kind, --target and --name are required")
			}
			comp, err := c.CreateStatusComponent(ctx, apiclient.StatusComponent{Kind: kind, Target: target, DisplayName: name})
			return comp, func(w io.Writer) { _, _ = fmt.Fprintf(w, "component %s added as %q\n", comp.ID, comp.DisplayName) }, err
		}}
}

func statusDeleteCommand(noun string, del func(context.Context, *Client, string) error) apiCmd {
	return apiCmd{label: "status-page " + noun + "s delete", usage: statusPageUsage, args: 1,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			err := del(ctx, c, pos[0])
			return map[string]string{"deleted": pos[0]}, func(w io.Writer) { _, _ = fmt.Fprintf(w, "%s %s deleted\n", noun, pos[0]) }, err
		}}
}

func statusIncidentsListCommand() apiCmd {
	return apiCmd{label: "status-page incidents list", usage: statusPageUsage,
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			list, err := c.ListStatusIncidents(ctx)
			return list, func(w io.Writer) {
				tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "ID\tKIND\tSTATUS\tIMPACT\tTITLE")
				for _, i := range list {
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", i.ID, i.Kind, i.Status, i.Impact, flattenCell(i.Title))
				}
				_ = tw.Flush()
			}, err
		}}
}

func statusIncidentCreateCommand() apiCmd {
	var (
		kind, title, impact, body, starts, ends, template string
		components                                        stringList
		fsRef                                             *flag.FlagSet
	)
	return apiCmd{label: "status-page incidents create", usage: statusPageUsage,
		setup: func(fs *flag.FlagSet) {
			fsRef = fs
			fs.StringVar(&template, "template", "", "incident template ID or name; other flags override its fields")
			fs.StringVar(&kind, "kind", "incident", "incident or maintenance")
			fs.StringVar(&title, "title", "", "headline (required)")
			fs.StringVar(&impact, "impact", "none", "none, minor, major or critical (colors affected components)")
			fs.StringVar(&body, "body", "", "first update text (markdown-lite: **bold**, `code`, - lists, [text](https://url))")
			fs.Var(&components, "component", "affected component, by id or public name (repeatable)")
			fs.StringVar(&starts, "starts", "", "RFC 3339 start (maintenance requires it)")
			fs.StringVar(&ends, "ends", "", "RFC 3339 end (maintenance requires it)")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			inc := apiclient.StatusIncident{Kind: kind, Title: title, Impact: impact, Body: body, ComponentIDs: components}
			if template != "" {
				if err := applyStatusTemplate(ctx, c, template, fsRef, &inc); err != nil {
					return nil, nil, err
				}
			}
			if inc.Title == "" {
				return nil, nil, newValidationError("--title or --template is required")
			}
			var err error
			if inc.ComponentIDs, err = resolveRefValues(ctx, c, refStatusComponent, "component", inc.ComponentIDs, os.Stderr); err != nil {
				return nil, nil, err
			}
			if inc.StartsAt, err = parseOptionalTime(starts); err != nil {
				return nil, nil, newValidationError("--starts: %v", err)
			}
			if inc.EndsAt, err = parseOptionalTime(ends); err != nil {
				return nil, nil, newValidationError("--ends: %v", err)
			}
			created, err := c.CreateStatusIncident(ctx, inc)
			return created, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "%s %s created (%s)\n", created.Kind, created.ID, created.Status)
			}, err
		}}
}

func parseOptionalTime(s string) (*time.Time, error) {
	if s == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func statusIncidentUpdateCommand() apiCmd {
	var status, body string
	return apiCmd{label: "status-page incidents update", usage: statusPageUsage, args: 1,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&status, "status", "", "investigating, identified, monitoring, resolved (incident) or scheduled, in_progress, completed (maintenance)")
			fs.StringVar(&body, "body", "", "update text (required)")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if status == "" || body == "" {
				return nil, nil, newValidationError("--status and --body are required")
			}
			inc, err := c.PostStatusIncidentUpdate(ctx, pos[0], apiclient.StatusUpdate{Status: status, Body: body})
			return inc, func(w io.Writer) { _, _ = fmt.Fprintf(w, "%s is now %s\n", inc.ID, inc.Status) }, err
		}}
}

func statusComponentSetCommand() apiCmd {
	var group, desc, name string
	var fsRef *flag.FlagSet
	return apiCmd{label: "status-page components set", usage: statusPageUsage, args: 1,
		setup: func(fs *flag.FlagSet) {
			fsRef = fs
			fs.StringVar(&group, "group", "", "group ID or name (empty ungroups)")
			fs.StringVar(&desc, "description", "", "public one-line description (empty clears)")
			fs.StringVar(&name, "name", "", "public display name")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			list, err := c.ListStatusComponents(ctx)
			if err != nil {
				return nil, nil, err
			}
			var cur *apiclient.StatusComponent
			for i := range list {
				if list[i].ID == pos[0] {
					cur = &list[i]
				}
			}
			if cur == nil {
				return nil, nil, newValidationError("no component %q", pos[0])
			}
			var visitErr error
			fsRef.Visit(func(f *flag.Flag) {
				switch f.Name {
				case "group":
					cur.GroupID, visitErr = resolveGroupID(ctx, c, group)
				case "description":
					cur.Description = desc
				case "name":
					cur.DisplayName = name
				}
			})
			if visitErr != nil {
				return nil, nil, visitErr
			}
			comp, err := c.UpdateStatusComponent(ctx, cur.ID, *cur)
			return comp, func(w io.Writer) { _, _ = fmt.Fprintf(w, "component %s updated\n", comp.ID) }, err
		}}
}

// resolveGroupID accepts a group ID or its exact name; empty means ungrouped.
func resolveGroupID(ctx context.Context, c *Client, ref string) (string, error) {
	if ref == "" {
		return "", nil
	}
	groups, err := c.ListStatusGroups(ctx)
	if err != nil {
		return "", err
	}
	for _, g := range groups {
		if g.ID == ref || g.Name == ref {
			return g.ID, nil
		}
	}
	return "", newValidationError("no group %q", ref)
}

func statusGroupListCommand() apiCmd {
	return apiCmd{label: "status-page group list", usage: statusPageUsage,
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			list, err := c.ListStatusGroups(ctx)
			return list, func(w io.Writer) {
				tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "ID\tPOSITION\tNAME")
				for _, g := range list {
					_, _ = fmt.Fprintf(tw, "%s\t%d\t%s\n", g.ID, g.Position, g.Name)
				}
				_ = tw.Flush()
			}, err
		}}
}

func statusGroupAddCommand() apiCmd {
	var name string
	var position int
	return apiCmd{label: "status-page group add", usage: statusPageUsage,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&name, "name", "", "group name (required)")
			fs.IntVar(&position, "position", 0, "display order, lowest first")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			if name == "" {
				return nil, nil, newValidationError("--name is required")
			}
			g, err := c.CreateStatusGroup(ctx, apiclient.StatusGroup{Name: name, Position: position})
			return g, func(w io.Writer) { _, _ = fmt.Fprintf(w, "group %s added as %q\n", g.ID, g.Name) }, err
		}}
}

func statusGroupRenameCommand() apiCmd {
	var name string
	return apiCmd{label: "status-page group rename", usage: statusPageUsage, args: 1,
		setup: func(fs *flag.FlagSet) { fs.StringVar(&name, "name", "", "new group name (required)") },
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if name == "" {
				return nil, nil, newValidationError("--name is required")
			}
			cur, err := findStatusGroup(ctx, c, pos[0])
			if err != nil {
				return nil, nil, err
			}
			cur.Name = name
			g, err := c.UpdateStatusGroup(ctx, cur.ID, cur)
			return g, func(w io.Writer) { _, _ = fmt.Fprintf(w, "group %s renamed to %q\n", g.ID, g.Name) }, err
		}}
}

func statusGroupMoveCommand() apiCmd {
	var position int
	return apiCmd{label: "status-page group move", usage: statusPageUsage, args: 1,
		setup: func(fs *flag.FlagSet) { fs.IntVar(&position, "position", 0, "new display order, lowest first") },
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			cur, err := findStatusGroup(ctx, c, pos[0])
			if err != nil {
				return nil, nil, err
			}
			cur.Position = position
			g, err := c.UpdateStatusGroup(ctx, cur.ID, cur)
			return g, func(w io.Writer) { _, _ = fmt.Fprintf(w, "group %s moved to position %d\n", g.ID, g.Position) }, err
		}}
}

func findStatusGroup(ctx context.Context, c *Client, id string) (apiclient.StatusGroup, error) {
	groups, err := c.ListStatusGroups(ctx)
	if err != nil {
		return apiclient.StatusGroup{}, err
	}
	for _, g := range groups {
		if g.ID == id {
			return g, nil
		}
	}
	return apiclient.StatusGroup{}, newValidationError("no group %q", id)
}

func statusBadgeCommand() apiCmd {
	var window, format string
	return apiCmd{label: "status-page badge", usage: statusPageUsage, args: 1,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&window, "window", "30d", "uptime window: 30d or 90d")
			fs.StringVar(&format, "format", "md", "snippet format: md or html")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if window != "30d" && window != "90d" {
				return nil, nil, newValidationError("--window must be 30d or 90d")
			}
			if format != "md" && format != "html" {
				return nil, nil, newValidationError("--format must be md or html")
			}
			settings, err := c.GetStatusPage(ctx)
			if err != nil {
				return nil, nil, err
			}
			list, err := c.ListStatusComponents(ctx)
			if err != nil {
				return nil, nil, err
			}
			var comp *apiclient.StatusComponent
			for i := range list {
				if list[i].ID == pos[0] || list[i].DisplayName == pos[0] {
					comp = &list[i]
					break
				}
			}
			if comp == nil {
				return nil, nil, newValidationError("no status page component %s", pos[0])
			}
			base := c.PublicURL(ctx)
			prefix := base + "/public"
			pageURL := prefix + "/status"
			if settings.PublicPath != "" {
				pageURL = base + settings.PublicPath
			}
			if settings.CustomDomain != "" {
				prefix = domainURLBuilder(ctx, c)(settings.CustomDomain)
				pageURL = prefix + "/"
			}
			badge := prefix + "/status/badge.svg?component=" + url.QueryEscape(comp.ID) + "&window=" + window
			alt := comp.DisplayName + " " + window + " uptime"
			snippet := "[![" + alt + "](" + badge + ")](" + pageURL + ")"
			if format == "html" {
				snippet = `<a href="` + html.EscapeString(pageURL) + `"><img src="` + html.EscapeString(badge) + `" alt="` + html.EscapeString(alt) + `"></a>`
			}
			return map[string]string{"snippet": snippet, "badge_url": badge}, func(w io.Writer) { _, _ = fmt.Fprintln(w, snippet) }, nil
		}}
}
