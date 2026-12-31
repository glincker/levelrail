package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func statusTemplateSubs() map[string]apiCmd {
	// ref: c92b73015bf7
	return map[string]apiCmd{
		"list":   statusTemplatesListCommand(),
		"create": statusTemplateCreateCommand(),
		"update": statusTemplateUpdateCommand(),
		"delete": statusDeleteCommand("template", func(ctx context.Context, c *Client, ref string) error {
			t, err := findStatusTemplate(ctx, c, ref)
			if err != nil {
				return err
			}
			return c.DeleteStatusIncidentTemplate(ctx, t.ID)
		}),
	}
}

func statusTemplatesListCommand() apiCmd {
	return apiCmd{label: "status-page templates list", usage: statusPageUsage,
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			list, err := c.ListStatusIncidentTemplates(ctx)
			return list, func(w io.Writer) {
				tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "ID\tNAME\tSTATUS\tIMPACT\tTITLE")
				for _, t := range list {
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", t.ID, t.Name, t.Status, t.Impact, t.Title)
				}
				_ = tw.Flush()
			}, err
		}}
}

func statusTemplateFlags(fs *flag.FlagSet, t *apiclient.StatusIncidentTemplate) {
	fs.StringVar(&t.Name, "name", "", "template name")
	fs.StringVar(&t.Title, "title", "", "incident headline")
	fs.StringVar(&t.Status, "status", "", "investigating, identified, monitoring or resolved")
	fs.StringVar(&t.Impact, "impact", "", "none, minor, major or critical")
	fs.StringVar(&t.Body, "body", "", "first update text")
}

func statusTemplateCreateCommand() apiCmd {
	var in apiclient.StatusIncidentTemplate
	return apiCmd{label: "status-page templates create", usage: statusPageUsage,
		setup: func(fs *flag.FlagSet) { statusTemplateFlags(fs, &in) },
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			if in.Name == "" || in.Title == "" {
				return nil, nil, newValidationError("--name and --title are required")
			}
			t, err := c.CreateStatusIncidentTemplate(ctx, in)
			return t, func(w io.Writer) { _, _ = fmt.Fprintf(w, "template %s saved as %q\n", t.ID, t.Name) }, err
		}}
}

func statusTemplateUpdateCommand() apiCmd {
	var in apiclient.StatusIncidentTemplate
	var fsRef *flag.FlagSet
	return apiCmd{label: "status-page templates update", usage: statusPageUsage, args: 1,
		setup: func(fs *flag.FlagSet) {
			fsRef = fs
			statusTemplateFlags(fs, &in)
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			cur, err := findStatusTemplate(ctx, c, pos[0])
			if err != nil {
				return nil, nil, err
			}
			// The API replaces the whole template, so unset flags keep the saved value.
			fsRef.Visit(func(f *flag.Flag) {
				switch f.Name {
				case "name":
					cur.Name = in.Name
				case "title":
					cur.Title = in.Title
				case "status":
					cur.Status = in.Status
				case "impact":
					cur.Impact = in.Impact
				case "body":
					cur.Body = in.Body
				}
			})
			t, err := c.UpdateStatusIncidentTemplate(ctx, cur.ID, cur)
			return t, func(w io.Writer) { _, _ = fmt.Fprintf(w, "template %s updated\n", t.ID) }, err
		}}
}

// findStatusTemplate accepts a template ID or its exact name.
func findStatusTemplate(ctx context.Context, c *Client, ref string) (apiclient.StatusIncidentTemplate, error) {
	list, err := c.ListStatusIncidentTemplates(ctx)
	if err != nil {
		return apiclient.StatusIncidentTemplate{}, err
	}
	for _, t := range list {
		if t.ID == ref || t.Name == ref {
			return t, nil
		}
	}
	return apiclient.StatusIncidentTemplate{}, newValidationError("no incident template %q", ref)
}

// applyStatusTemplate fills inc from the template, keeping any field set by a flag.
func applyStatusTemplate(ctx context.Context, c *Client, ref string, fs *flag.FlagSet, inc *apiclient.StatusIncident) error {
	if inc.Kind != "incident" {
		return newValidationError("--template applies to incidents only")
	}
	t, err := findStatusTemplate(ctx, c, ref)
	if err != nil {
		return err
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	inc.Status = t.Status
	if !set["title"] {
		inc.Title = t.Title
	}
	if !set["impact"] {
		inc.Impact = t.Impact
	}
	if !set["body"] {
		inc.Body = t.Body
	}
	return nil
}
