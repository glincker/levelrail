// Command gen-runtime-settings-docs writes docs/runtime-settings*.md and the
// generated env seed block in docs/environment-variables.md from the real
// runtime settings registry, so the docs cannot drift from the code.
//
// Usage (from the repo root): go run ./scripts/gen-runtime-settings-docs
// It exits non-zero when a registry entry has no description.
package main

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode"

	// The api package registers its own settings in init, so import it for the full registry.
	_ "github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	pagePath    = "docs/runtime-settings.md"
	envPath     = "docs/environment-variables.md"
	markerStart = "{/* runtime-settings:start */}"
	markerEnd   = "{/* runtime-settings:end */}"
)

var categoryOrder = []runtimesettings.Category{
	runtimesettings.CategorySecurity, runtimesettings.CategoryNetworking, runtimesettings.CategoryDeploys,
	runtimesettings.CategoryObservability, runtimesettings.CategoryRetention, runtimesettings.CategoryExperimental,
}

var categoryTitle = map[runtimesettings.Category]string{
	runtimesettings.CategorySecurity:      "Security",
	runtimesettings.CategoryNetworking:    "Networking",
	runtimesettings.CategoryDeploys:       "Deploys",
	runtimesettings.CategoryObservability: "Observability",
	runtimesettings.CategoryRetention:     "Data retention",
	runtimesettings.CategoryExperimental:  "Experimental",
}

func main() {
	defs := runtimesettings.Definitions()
	var missing []string
	for _, d := range defs {
		if strings.TrimSpace(d.Description) == "" {
			missing = append(missing, d.Key)
		}
	}
	if len(missing) > 0 {
		fmt.Fprintf(os.Stderr, "runtime settings without a description: %s\n", strings.Join(missing, ", "))
		os.Exit(1)
	}
	if err := writePages(defs); err != nil {
		fatal(err)
	}
	if err := patchEnvDoc(defs); err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "gen-runtime-settings-docs:", err)
	os.Exit(1)
}

func slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
			b.WriteRune(r)
		case r == ' ' || r == '-':
			b.WriteRune('-')
		}
	}
	return b.String()
}

func byCategory(defs []runtimesettings.Definition) map[runtimesettings.Category][]runtimesettings.Definition {
	m := map[runtimesettings.Category][]runtimesettings.Definition{}
	for _, d := range defs {
		m[d.Category] = append(m[d.Category], d)
	}
	for c := range m {
		list := m[c]
		sort.SliceStable(list, func(i, j int) bool { return list[i].Key < list[j].Key })
	}
	return m
}

func orderedCategories(m map[runtimesettings.Category][]runtimesettings.Definition) []runtimesettings.Category {
	var out []runtimesettings.Category
	seen := map[runtimesettings.Category]bool{}
	for _, c := range categoryOrder {
		if len(m[c]) > 0 {
			out = append(out, c)
			seen[c] = true
		}
	}
	var rest []runtimesettings.Category
	for c := range m {
		if !seen[c] {
			rest = append(rest, c)
		}
	}
	sort.Slice(rest, func(i, j int) bool { return rest[i] < rest[j] })
	return append(out, rest...)
}

func titleOf(c runtimesettings.Category) string {
	if t, ok := categoryTitle[c]; ok {
		return t
	}
	s := string(c)
	return strings.ToUpper(s[:1]) + s[1:]
}

var mdxReplacer = strings.NewReplacer("<", "&lt;", "{", "&#123;", "}", "&#125;")

func esc(s string) string {
	// The docs site reads these pages as MDX: outside code a bare angle bracket starts a tag and a brace an expression.
	parts := strings.Split(strings.ReplaceAll(strings.TrimSpace(s), "|", `\|`), "`")
	for i := 0; i < len(parts); i += 2 {
		parts[i] = mdxReplacer.Replace(parts[i])
	}
	return strings.Join(parts, "`")
}

func defaultText(d runtimesettings.Definition) string {
	if d.Default == "" {
		return "empty"
	}
	return "`" + strings.ReplaceAll(d.Default, "|", `\|`) + "`"
}

// rangeText probes the validators with out-of-range values, since they are opaque funcs.
func rangeText(d runtimesettings.Definition) string {
	var parts []string
	if len(d.AllowedInts) > 0 {
		var xs []string
		for _, n := range d.AllowedInts {
			xs = append(xs, strconv.Itoa(n))
		}
		parts = append(parts, "one of "+strings.Join(xs, ", "))
	}
	if len(d.AllowedStrings) > 0 {
		parts = append(parts, "one of "+strings.Join(d.AllowedStrings, ", "))
	}
	if d.CheckValue != nil {
		probes := []string{"-1", "0", "1ns"}
		for _, p := range probes {
			if err := d.CheckValue(p); err != nil {
				parts = append(parts, err.Error())
				break
			}
		}
	}
	if d.Kind == runtimesettings.KindStringList {
		parts = append(parts, "colon separated list")
	}
	if len(parts) == 0 {
		return "any valid " + string(d.Kind)
	}
	return esc(strings.Join(parts, "; "))
}

func envText(d runtimesettings.Definition) string {
	if d.Env == "" {
		return "none"
	}
	return "`" + d.Env + "`"
}

func frontMatter(b *strings.Builder, title, desc, name string) {
	fmt.Fprintf(b, "---\ntitle: %q\ndescription: %s\n\"og:url\": \"https://docs.levelrail.com/%s\"\n---\n\n", title, desc, name)
	b.WriteString("{/* Generated by scripts/gen-runtime-settings-docs from internal/runtimesettings. Do not edit by hand. */}\n\n")
}

func areaName(c runtimesettings.Category) string { return "runtime-settings-" + slug(titleOf(c)) }

func prefixOf(key string) string {
	p, _, _ := strings.Cut(key, ".")
	return p
}

// prefixes returns each key prefix once with its count, in key order.
func prefixes(list []runtimesettings.Definition) ([]string, map[string]int) {
	var order []string
	count := map[string]int{}
	for _, d := range list {
		p := prefixOf(d.Key)
		if count[p] == 0 {
			order = append(order, p)
		}
		count[p]++
	}
	return order, count
}

func renderIndex(defs []runtimesettings.Definition) string {
	m := byCategory(defs)
	var b strings.Builder
	frontMatter(&b, "Runtime settings", "Find a runtime setting by area and key prefix, and change it from the dashboard or CLI.", "runtime-settings")
	b.WriteString("Runtime settings are the controls operators change in production. A stored value always wins, the environment variable only seeds the default while nothing is stored, and a setting marked live applies without a restart. ")
	fmt.Fprintf(&b, "There are %d settings.\n\n", len(defs))
	b.WriteString("Change one in the dashboard under Settings > Runtime settings, or with the CLI:\n\n```bash\nlevelrail-cli settings runtime list\nlevelrail-cli settings runtime get <key>\nlevelrail-cli settings runtime set <key> <value>\nlevelrail-cli settings runtime reset <key>\n```\n\n")
	b.WriteString("Search the docs for a key or an environment variable to jump to its row. Seed variables are also listed on [Environment variables](/environment-variables#runtime-settings).\n\n")
	b.WriteString("| Area | Settings | Key prefixes |\n| --- | --- | --- |\n")
	for _, c := range orderedCategories(m) {
		order, count := prefixes(m[c])
		links := make([]string, 0, len(order))
		for _, p := range order {
			links = append(links, fmt.Sprintf("[`%s`](/%s#%s) %d", p, areaName(c), slug(p), count[p]))
		}
		fmt.Fprintf(&b, "| [%s](/%s) | %d | %s |\n", titleOf(c), areaName(c), len(m[c]), strings.Join(links, ", "))
	}
	return b.String()
}

func renderArea(c runtimesettings.Category, list []runtimesettings.Definition) string {
	var b strings.Builder
	title := titleOf(c) + " runtime settings"
	frontMatter(&b, title, fmt.Sprintf("The %d runtime settings in the %s area, with defaults, ranges and environment seed variables.", len(list), titleOf(c)), areaName(c))
	b.WriteString("[All areas](/runtime-settings). Change a value with `levelrail-cli settings runtime set <key> <value>` or under Settings > Runtime settings.\n")
	last := ""
	for _, d := range list {
		if p := prefixOf(d.Key); p != last {
			last = p
			fmt.Fprintf(&b, "\n## %s\n\n| Key | Default | Description | Type, range, seed |\n| --- | --- | --- | --- |\n", p)
		}
		desc := esc(d.Description)
		if d.Risk == runtimesettings.RiskWeakensSecurity {
			desc += " Weakening it asks for confirmation."
		}
		facts := []string{string(d.Kind), rangeText(d)}
		if d.Env != "" {
			facts = append(facts, "seed "+envText(d))
		}
		if d.Apply != runtimesettings.ApplyLive {
			facts = append(facts, "needs a restart")
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", d.Key, defaultText(d), desc, strings.Join(facts, "; "))
	}
	return b.String()
}

func writePages(defs []runtimesettings.Definition) error {
	pages := map[string]string{pagePath: renderIndex(defs)}
	for c, list := range byCategory(defs) {
		pages["docs/"+areaName(c)+".md"] = renderArea(c, list)
	}
	for path, body := range pages {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil { //nolint:gosec // docs file
			return err
		}
	}
	return nil
}

func envBlock(defs []runtimesettings.Definition) string {
	m := byCategory(defs)
	var b strings.Builder
	b.WriteString(markerStart + "\n")
	b.WriteString("{/* Generated by scripts/gen-runtime-settings-docs. Do not edit by hand. */}\n")
	b.WriteString("These variables only seed the default of a [runtime setting](/runtime-settings). A stored value wins and applies without a restart unless the setting says otherwise.\n\n")
	b.WriteString("| Variable | Setting | Default |\n| --- | --- | --- |\n")
	for _, c := range orderedCategories(m) {
		for _, d := range m[c] {
			if d.Env == "" {
				continue
			}
			fmt.Fprintf(&b, "| `%s` | [`%s`](/%s#%s) | %s |\n", d.Env, d.Key, areaName(c), slug(prefixOf(d.Key)), defaultText(d))
		}
	}
	b.WriteString(markerEnd)
	return b.String()
}

func patchEnvDoc(defs []runtimesettings.Definition) error {
	raw, err := os.ReadFile(envPath)
	if err != nil {
		return err
	}
	s := string(raw)
	i, j := strings.Index(s, markerStart), strings.Index(s, markerEnd)
	if i < 0 || j < i {
		return fmt.Errorf("%s is missing the %s / %s markers", envPath, markerStart, markerEnd)
	}
	out := s[:i] + envBlock(defs) + s[j+len(markerEnd):]
	return os.WriteFile(envPath, []byte(out), 0o644) //nolint:gosec // docs file
}
