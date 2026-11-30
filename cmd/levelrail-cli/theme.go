package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/clistyle"
)

const (
	settingTheme = "theme"
	// settingAccountTheme caches the account theme so normal runs never touch the network.
	settingAccountTheme = "account_theme"
)

// themeFlag is the global --theme value for the current run.
var themeFlag string

// activeTheme is resolved once per run in runDispatch; the zero value means default.
var activeTheme clistyle.Theme

// extractThemeFlag strips a global --theme. "auth" keeps its own dashboard --theme.
func extractThemeFlag(args []string) (remaining []string, value string) {
	if len(args) > 0 && args[0] == "auth" {
		return args, ""
	}
	remaining = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--":
			return append(remaining, args[i:]...), value
		case args[i] == "--theme" && i+1 < len(args):
			value = args[i+1]
			i++
		case strings.HasPrefix(args[i], "--theme="):
			value = strings.TrimPrefix(args[i], "--theme=")
		default:
			remaining = append(remaining, args[i])
		}
	}
	return remaining, value
}

// resolveActiveTheme applies flag, env, saved, default and warns once on stderr for an unknown name.
func resolveActiveTheme(prog string, stderr io.Writer, lookup func(string) (string, bool)) {
	themeChoice := clistyle.ResolveTheme(themeFlag, clistyle.Lookup(lookup), readSetting(prog, settingAccountTheme), readSetting(prog, settingTheme))
	activeTheme = themeChoice.Theme
	if themeChoice.Unknown != "" && stderr != nil {
		_, _ = fmt.Fprintf(stderr, "warning: unknown theme %q, using default (see: %s theme list)\n", themeChoice.Unknown, prog)
	}
}

func currentThemeChoice(prog string) clistyle.ThemeChoice {
	lookup := rawLookupEnv
	if lookup == nil {
		lookup = func(string) (string, bool) { return "", false }
	}
	return clistyle.ResolveTheme(themeFlag, clistyle.Lookup(lookup), readSetting(prog, settingAccountTheme), readSetting(prog, settingTheme))
}

func themeUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s theme list [--json]
  %[1]s theme show [NAME] [--json]
  %[1]s theme set NAME [--account]
  %[1]s theme sync
  %[1]s theme preview [NAME] [--json]

Picks the terminal color theme, shared with the dashboard theme ids. Order:
--theme flag, LEVELRAIL_THEME, the cached account theme ("theme sync" or
"theme set NAME --account"), the local "theme set" value, then "default".
Normal commands never fetch the account theme. NO_COLOR, non-TTY output, --json and CI still turn
color off, and every status is also spelled out in words.
`, prog)
}

func runTheme(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, themeUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, themeUsage(prog))
		return exitOK
	case "list":
		return runThemeView(prog, "list", args[1:], stdout, stderr)
	case "show":
		return runThemeView(prog, "show", args[1:], stdout, stderr)
	case "preview":
		return runThemeView(prog, "preview", args[1:], stdout, stderr)
	case "set":
		return runThemeSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "sync":
		return runThemeSync(prog, args[1:], stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown theme subcommand %q\n\n%s", prog, args[0], themeUsage(prog))
	return exitUsage
}

type themeRoleJSON struct {
	Role   string `json:"role"`
	C256   int    `json:"ansi256"`
	ANSI16 int    `json:"ansi16"`
	RGB    string `json:"rgb,omitempty"`
	Bold   bool   `json:"bold"`
	Dim    bool   `json:"dim"`
}

type themeJSON struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Active      bool            `json:"active"`
	Roles       []themeRoleJSON `json:"roles,omitempty"`
}

func themeToJSON(t clistyle.Theme, active string, withRoles bool) themeJSON {
	out := themeJSON{Name: t.Name, Description: t.Description, Active: t.Name == active}
	if !withRoles {
		return out
	}
	for _, r := range clistyle.Roles() {
		rs := t.Role(r, false)
		out.Roles = append(out.Roles, themeRoleJSON{Role: clistyle.RoleName(r), C256: rs.C256, ANSI16: rs.ANSI16, RGB: rs.RGB, Bold: rs.Bold, Dim: rs.Dim})
	}
	return out
}

func runThemeView(prog, verb string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("theme "+verb, flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOut := fs.Bool("json", false, "print JSON to stdout and nothing else")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, themeUsage(prog)) }
	if err := fs.Parse(reorderThemeArgs(args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	choice := currentThemeChoice(prog)
	active := choice.Theme.Name
	if verb == "list" {
		if fs.NArg() != 0 {
			_, _ = fmt.Fprint(stderr, themeUsage(prog))
			return exitUsage
		}
		return printThemeList(stdout, active, *jsonOut)
	}
	if fs.NArg() > 1 {
		_, _ = fmt.Fprint(stderr, themeUsage(prog))
		return exitUsage
	}
	name := active
	if fs.NArg() == 1 {
		name = fs.Arg(0)
	}
	t, ok := clistyle.LookupTheme(name)
	if !ok {
		return reportError(stdout, stderr, *jsonOut, withGuidance(newValidationError("unknown theme %q", name), "built-in themes: "+strings.Join(clistyle.ThemeNames(), ", "), prog+" theme list"))
	}
	if *jsonOut {
		if err := writeJSONValue(stdout, themeToJSON(t, active, true)); err != nil {
			return reportError(stdout, stderr, true, err)
		}
		return exitOK
	}
	st := themeStyler(stdout, t)
	if verb == "show" {
		printThemeShow(stdout, t, active)
	} else {
		printThemePreview(stdout, st, t)
	}
	return exitOK
}

// reorderThemeArgs lets --json sit after the name.
func reorderThemeArgs(args []string) []string {
	var flags, rest []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
		} else {
			rest = append(rest, a)
		}
	}
	return append(flags, rest...)
}

// themeStyler paints with t when stdout allows color, and plain otherwise.
func themeStyler(w io.Writer, t clistyle.Theme) clistyle.Styler {
	return errorStyler(w, false).WithTheme(t)
}

func printThemeList(stdout io.Writer, active string, jsonOut bool) int {
	themes := clistyle.Themes()
	if jsonOut {
		rows := make([]themeJSON, 0, len(themes))
		for _, t := range themes {
			rows = append(rows, themeToJSON(t, active, false))
		}
		if err := writeJSONValue(stdout, rows); err != nil {
			return exitCheckFailed
		}
		return exitOK
	}
	for _, t := range themes {
		mark := " "
		if t.Name == active {
			mark = "*"
		}
		_, _ = fmt.Fprintf(stdout, "%s %-14s %s\n", mark, t.Name, t.Description)
		if t.Name == active {
			_, _ = fmt.Fprintf(stdout, "  %-14s active\n", "")
		}
	}
	return exitOK
}

func printThemeShow(stdout io.Writer, t clistyle.Theme, active string) {
	state := ""
	if t.Name == active {
		state = " (active)"
	}
	_, _ = fmt.Fprintf(stdout, "%s%s\n%s\n\n", t.Name, state, t.Description)
	_, _ = fmt.Fprintf(stdout, "%-8s %-8s %-6s %-6s %s\n", "ROLE", "ANSI256", "ANSI16", "STYLE", "RGB")
	for _, r := range clistyle.Roles() {
		rs := t.Role(r, false)
		style := "plain"
		switch {
		case rs.Bold && rs.Dim:
			style = "bold,dim"
		case rs.Bold:
			style = "bold"
		case rs.Dim:
			style = "dim"
		}
		rgb := rs.RGB
		if rgb == "" {
			rgb = "-"
		}
		_, _ = fmt.Fprintf(stdout, "%-8s %-8d %-6d %-6s %s\n", clistyle.RoleName(r), rs.C256, rs.ANSI16, style, rgb)
	}
}

func printThemePreview(stdout io.Writer, st clistyle.Styler, t clistyle.Theme) {
	_, _ = fmt.Fprintf(stdout, "Theme %s\n", t.Name)
	paint := map[clistyle.Role]func(string) string{
		clistyle.RoleOK: st.OK, clistyle.RoleWarn: st.Warn, clistyle.RoleFail: st.Fail, clistyle.RoleHint: st.Hint,
		clistyle.RoleMuted: st.Muted, clistyle.RoleBrand: st.Brand, clistyle.RoleAccent: st.Accent,
	}
	samples := map[clistyle.Role]string{
		clistyle.RoleOK: "ok       check passed", clistyle.RoleWarn: "warn     check needs attention", clistyle.RoleFail: "fail     check failed",
		clistyle.RoleHint: "hint     next step suggestion", clistyle.RoleMuted: "muted    secondary detail", clistyle.RoleBrand: "brand    levelrail", clistyle.RoleAccent: "accent   highlighted value",
	}
	for _, r := range clistyle.Roles() {
		_, _ = fmt.Fprintln(stdout, paint[r](samples[r]))
	}
}

func runThemeSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "theme set", "print JSON to stdout and nothing else", stderr)
	account := fs.Bool("account", false, "also save the theme to your account so the dashboard uses it")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, themeUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, _, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprint(stderr, themeUsage(prog))
		return exitUsage
	}
	value := strings.ToLower(strings.TrimSpace(fs.Arg(0)))
	if value == "unset" && !*account {
		value = ""
	} else if _, found := clistyle.LookupTheme(value); !found {
		return reportError(stdout, stderr, jsonOut, withGuidance(newValidationError("unknown theme %q", fs.Arg(0)), "built-in themes: "+strings.Join(clistyle.ThemeNames(), ", "), prog+" theme list"))
	}
	if *account && !webThemeID(value) {
		return reportError(stdout, stderr, jsonOut, withGuidance(newValidationError("theme %q has no dashboard equivalent", value), "account themes: light, dark, oled, system"))
	}
	if *account {
		client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
		if err := saveAccountTheme(context.Background(), client, value); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("theme set --account: %w", err))
		}
		if err := writeSetting(prog, settingAccountTheme, value); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}
	if err := writeSetting(prog, settingTheme, value); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	cached := readSetting(prog, settingAccountTheme)
	if jsonOut {
		if err := writeJSONValue(stdout, map[string]any{"theme": value, "account": *account, "account_cached": cached}); err != nil {
			return reportError(stdout, stderr, true, err)
		}
		return exitOK
	}
	if value == "" {
		_, _ = fmt.Fprintln(stdout, "Saved theme cleared.")
	} else {
		_, _ = fmt.Fprintf(stdout, "Theme set to %s.\n", value)
	}
	if cached != "" && cached != value {
		_, _ = fmt.Fprintf(stdout, "note: your account theme %s still wins over the local setting, run: %s theme set %s --account\n", cached, prog, nonEmptyTheme(value))
	}
	return exitOK
}

func nonEmptyTheme(v string) string {
	if v == "" {
		return clistyle.DefaultThemeName
	}
	return v
}

// webThemeID is true for the ids the dashboard accepts.
func webThemeID(id string) bool {
	switch id {
	case "light", "dark", "oled", "system":
		return true
	}
	return false
}

// saveAccountTheme merges the theme into the account appearance so other keys survive.
func saveAccountTheme(ctx context.Context, c *Client, theme string) error {
	doc := map[string]json.RawMessage{}
	cur, err := c.GetMeAppearance(ctx)
	if err != nil {
		return err
	}
	if len(cur.Value) > 0 && string(cur.Value) != "null" {
		if err := json.Unmarshal(cur.Value, &doc); err != nil {
			return fmt.Errorf("read account appearance: %w", err)
		}
	}
	enc, err := json.Marshal(theme)
	if err != nil {
		return err
	}
	doc["theme"] = enc
	body, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	_, err = c.SetMeAppearance(ctx, body)
	return err
}

// runThemeSync is the one explicit API call that refreshes the cached account theme.
func runThemeSync(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "theme sync", "print JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, themeUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, _, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	cur, err := client.GetMeAppearance(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("theme sync: %w", err))
	}
	var doc struct {
		Theme string `json:"theme"`
	}
	if len(cur.Value) > 0 && string(cur.Value) != "null" {
		_ = json.Unmarshal(cur.Value, &doc)
	}
	theme := strings.ToLower(strings.TrimSpace(doc.Theme))
	if _, found := clistyle.LookupTheme(theme); !found {
		theme = ""
	}
	if err := writeSetting(prog, settingAccountTheme, theme); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if jsonOut {
		if err := writeJSONValue(stdout, map[string]string{"account_theme": theme}); err != nil {
			return reportError(stdout, stderr, true, err)
		}
		return exitOK
	}
	if theme == "" {
		_, _ = fmt.Fprintln(stdout, "No account theme saved, cleared the cached one.")
	} else {
		_, _ = fmt.Fprintf(stdout, "Account theme %s cached.\n", theme)
	}
	return exitOK
}
