package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

func settingsBrandUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s settings brand get [flags]
  %[1]s settings brand set [--name N] [--color HEX] [--color-dark HEX] [--logo-file PATH]
      [--support-url URL] [--support-email ADDR] [--docs-url URL] [--discussions-url URL]
      [--reset] [flags]

The name, accent colors, logo and links the dashboard shows. A field you do not pass
keeps its stored edit. Pass an empty value, such as --name "", to inherit the brand
file again, or --reset to clear every edit. --logo-file reads an SVG file.
`, prog)
}

func runSettingsBrand(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, settingsBrandUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, settingsBrandUsage(prog))
		return exitOK
	case "get":
		return runListCommand(prog, args[1:], stdout, stderr, lookupEnv, listCommandParams[brandSettingsResource]{
			cmdLabel:  "settings brand get",
			jsonUsage: "print the setting as JSON to stdout and nothing else",
			usageText: fmt.Sprintf("Usage:\n  %s settings brand get [flags]\n\nShows the brand edits next to the brand file values.\n\nFlags:\n", prog),
			fetch: func(c *Client, ctx context.Context) (brandSettingsResource, error) {
				return c.GetBrandSettings(ctx)
			},
			errVerb: "get brand settings",
			print:   printBrandSettingsHuman,
		})
	case "set":
		return runSettingsBrandSet(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown settings brand subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, settingsBrandUsage(prog))
		return exitUsage
	}
}

func runSettingsBrandSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "settings brand set", "print the setting as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, settingsBrandUsage(prog)) }
	name := fs.String("name", "", "product name shown in the dashboard")
	color := fs.String("color", "", "accent color, six digit hex")
	colorDark := fs.String("color-dark", "", "accent color in dark mode, six digit hex")
	logoFile := fs.String("logo-file", "", "path to an SVG logo file")
	supportURL := fs.String("support-url", "", "support link")
	supportEmail := fs.String("support-email", "", "support email address")
	docsURL := fs.String("docs-url", "", "documentation link")
	discussionsURL := fs.String("discussions-url", "", "community link")
	reset := fs.Bool("reset", false, "clear every edit and inherit the brand file")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	var next brandOverrides
	if !*reset {
		cur, err := client.GetBrandSettings(ctx)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("get brand settings: %w", err))
		}
		next = cur.Overrides
		targets := map[string]*string{
			"name": &next.Name, "color": &next.PrimaryColor, "color-dark": &next.PrimaryColorDark,
			"support-url": &next.SupportURL, "support-email": &next.SupportEmail,
			"docs-url": &next.DocsURL, "discussions-url": &next.DiscussionsURL,
		}
		values := map[string]string{
			"name": *name, "color": *color, "color-dark": *colorDark, "support-url": *supportURL,
			"support-email": *supportEmail, "docs-url": *docsURL, "discussions-url": *discussionsURL,
		}
		seen := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { seen[f.Name] = true })
		changed := 0
		for flagName, dst := range targets {
			if seen[flagName] {
				*dst = values[flagName]
				changed++
			}
		}
		if seen["logo-file"] {
			changed++
			next.LogoSVG = ""
			if *logoFile != "" {
				svg, err := os.ReadFile(*logoFile) //nolint:gosec // operator-chosen local file
				if err != nil {
					return reportError(stdout, stderr, jsonOut, newValidationError("read logo file: %v", err))
				}
				next.LogoSVG = strings.TrimSpace(string(svg))
			}
		}
		if changed == 0 {
			return reportError(stdout, stderr, jsonOut, newValidationError("pass at least one field to change, or --reset"))
		}
	}
	res, err := client.SetBrandSettings(ctx, next)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set brand settings: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() { printBrandSettingsHuman(stdout, res) })
}

func printBrandSettingsHuman(out io.Writer, r brandSettingsResource) {
	row := func(label, edit, eff string) {
		src := "file"
		if edit != "" {
			src = "edited"
		}
		if label == "logo" {
			eff = fmt.Sprintf("%d bytes", len(eff))
		}
		_, _ = fmt.Fprintf(out, "%-16s %s (%s)\n", label+":", eff, src)
	}
	o, e := r.Overrides, r.Effective
	row("name", o.Name, e.Name)
	row("color", o.PrimaryColor, e.PrimaryColor)
	row("color-dark", o.PrimaryColorDark, e.PrimaryColorDark)
	row("logo", o.LogoSVG, e.LogoSVG)
	row("support-url", o.SupportURL, e.SupportURL)
	row("support-email", o.SupportEmail, e.SupportEmail)
	row("docs-url", o.DocsURL, e.DocsURL)
	row("discussions-url", o.DiscussionsURL, e.DiscussionsURL)
}
