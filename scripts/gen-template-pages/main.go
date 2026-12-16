// Command gen-template-pages writes one docs page per template from
// internal/catalog.Templates(). Pages are only written for the ids given, so
// a page is never published without a proven date next to it.
//
// Usage (from the repo root):
//
//	go run ./scripts/gen-template-pages -proven 2026-10-25 bookstack adminer
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/catalog"
)

func main() {
	proven := flag.String("proven", "", "date these templates last passed the smoke run (YYYY-MM-DD), required")
	out := flag.String("out", "docs/templates", "output directory")
	flag.Parse()
	if *proven == "" || flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: gen-template-pages -proven YYYY-MM-DD <id>...")
		os.Exit(2)
	}
	byID := map[string]catalog.Template{}
	for _, t := range catalog.Templates() {
		byID[t.ID] = t
	}
	if err := os.MkdirAll(*out, 0o750); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, id := range flag.Args() {
		t, ok := byID[id]
		if !ok {
			fmt.Fprintf(os.Stderr, "unknown template %q\n", id)
			os.Exit(1)
		}
		path := filepath.Join(*out, id+".md")
		if err := os.WriteFile(path, []byte(page(t, *proven)), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("wrote", path)
	}
}

func page(t catalog.Template, proven string) string {
	var b strings.Builder
	title := "Run " + t.Name + " on Levelrail"
	desc := "Deploy " + t.Name + " from the template catalog: command, ports, required settings and when it was last proven."
	fmt.Fprintf(&b, "---\ntitle: %q\ndescription: %q\n\"og:url\": \"https://docs.levelrail.com/templates/%s\"\n---\n\n", title, desc, t.ID)
	fmt.Fprintf(&b, "%s\n\n", strings.TrimSpace(t.Slogan))
	fmt.Fprintf(&b, "| | |\n| --- | --- |\n| Template id | `%s` |\n| Category | %s |\n| Last proven | %s, by the catalog smoke run, see [Template status](/templates-status) |\n", t.ID, t.Category, proven)
	if tags := t.Tags(); len(tags) > 0 {
		fmt.Fprintf(&b, "| Tags | %s |\n", strings.Join(tags, ", "))
	}
	if len(t.Platforms) > 0 {
		fmt.Fprintf(&b, "| Platforms | %s |\n", strings.Join(t.Platforms, ", "))
	}
	if t.RecommendedMemoryBytes > 0 {
		fmt.Fprintf(&b, "| Recommended memory | %d MB |\n", t.RecommendedMemoryBytes/(1<<20))
	}
	b.WriteString("\n## Deploy\n\n```bash\n")
	fmt.Fprintf(&b, "levelrail-cli templates deploy %s --name my-%s\n```\n\n", t.ID, t.ID)
	if m := t.Manifest; m != nil {
		if len(m.Domains) > 0 {
			b.WriteString("## Ports and domains\n\n| Service | Port | Use |\n| --- | --- | --- |\n")
			for _, d := range m.Domains {
				fmt.Fprintf(&b, "| `%s` | %d | %s |\n", d.Service, d.Port, d.Description)
			}
			b.WriteString("\n")
		}
		if len(m.Env) > 0 {
			b.WriteString("## Settings\n\n| Variable | Required | Notes |\n| --- | --- | --- |\n")
			for _, e := range m.Env {
				req := "no"
				if e.Required {
					req = "yes"
				}
				fmt.Fprintf(&b, "| `%s` | %s | %s |\n", e.Key, req, strings.ReplaceAll(e.Description, "|", "/"))
			}
			b.WriteString("\n")
		}
		if len(m.FirstRun) > 0 {
			b.WriteString("## First run\n\n")
			for i, s := range m.FirstRun {
				fmt.Fprintf(&b, "%d. %s\n", i+1, s)
			}
			b.WriteString("\n")
		}
	}
	if t.DocumentationURL != "" {
		fmt.Fprintf(&b, "## Upstream\n\n[%s documentation](%s)\n\n", t.Name, t.DocumentationURL)
	}
	b.WriteString("## See also\n\n- [Template catalog](/template-catalog)\n- [Template status](/templates-status)\n- [Domains and ingress](/domains-and-ingress)\n")
	return b.String()
}
