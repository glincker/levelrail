// Command gen-cli-api-parity writes docs/cli-api-parity.md: the API routes no
// CLI source, and no dashboard source, names by path. With --check it writes nothing and exits 1
// when the committed file is stale.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	cliDir    = "cmd/levelrail-cli"
	routesSrc = "internal/api/openapi_gen.go"
	outRel    = "docs/cli-api-parity.md"
	topN      = 20
)

type route struct{ Method, Path, Ability string }

func main() {
	check := flag.Bool("check", false, "write nothing, exit 1 when the committed file is stale")
	flag.Parse()
	gaps, total, err := Uncovered(".")
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen-cli-api-parity:", err)
		os.Exit(2)
	}
	screens, err := unreachable(".")
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen-cli-api-parity:", err)
		os.Exit(2)
	}
	body := append(render(gaps, total), renderDashboard(screens)...)
	if *check {
		cur, _ := os.ReadFile(outRel)
		if !bytes.Equal(cur, body) {
			fmt.Fprintf(os.Stderr, "gen-cli-api-parity: %s is stale, run: go run ./scripts/gen-cli-api-parity\n", outRel)
			os.Exit(1)
		}
		return
	}
	if err := os.WriteFile(outRel, body, 0o644); err != nil { //nolint:gosec // generated doc file
		fmt.Fprintln(os.Stderr, "gen-cli-api-parity:", err)
		os.Exit(2)
	}
}

// Uncovered returns routes that no CLI path literal matches, plus the route total.
func Uncovered(root string) ([]route, int, error) {
	routes, err := loadRoutes(filepath.Join(root, routesSrc))
	if err != nil {
		return nil, 0, err
	}
	lits, err := cliPathLiterals(filepath.Join(root, cliDir))
	if err != nil {
		return nil, 0, err
	}
	var gaps []route
	for _, r := range routes {
		if !covered(r.Path, lits) && !covered(canonicalPath(r.Path), lits) {
			gaps = append(gaps, r)
		}
	}
	return gaps, len(routes), nil
}

// canonicalPath maps the legacy scheduled-tasks alias onto jobs, which serves the same handlers.
func canonicalPath(path string) string {
	return strings.Replace(path, "/apps/{name}/scheduled-tasks", "/apps/{name}/jobs", 1)
}

func loadRoutes(path string) ([]route, error) {
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		return nil, err
	}
	var out []route
	ast.Inspect(f, func(n ast.Node) bool {
		cl, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		var r route
		for _, e := range cl.Elts {
			kv, ok := e.(*ast.KeyValueExpr)
			if !ok {
				return true
			}
			key, _ := kv.Key.(*ast.Ident)
			val, ok := kv.Value.(*ast.BasicLit)
			if key == nil || !ok || val.Kind != token.STRING {
				continue
			}
			s, _ := strconv.Unquote(val.Value)
			switch key.Name {
			case "Method":
				r.Method = s
			case "Path":
				r.Path = s
			case "Ability":
				r.Ability = s
			}
		}
		if r.Path != "" && r.Method != "" {
			out = append(out, r)
		}
		return true
	})
	return out, nil
}

// covered: a literal matches segment by segment (only a route parameter
// accepts anything, so an unknown CLI value never hides a fixed route); a literal ending in "/" is a prefix built up by concatenation and
// covers routes that add one parameter segment (plus an optional fixed tail).
func covered(routePath string, lits []string) bool {
	rs := strings.Split(strings.Trim(routePath, "/"), "/")
	for _, l := range lits {
		prefix := strings.HasSuffix(l, "/")
		ls := strings.Split(strings.Trim(l, "/"), "/")
		if prefix {
			if len(rs) == len(ls)+1 && segsMatch(rs[:len(ls)], ls) && strings.HasPrefix(rs[len(ls)], "{") {
				return true
			}
			continue
		}
		if len(rs) == len(ls) && segsMatch(rs, ls) {
			return true
		}
	}
	return false
}

func segsMatch(a, b []string) bool {
	for i := range a {
		if a[i] == b[i] || strings.HasPrefix(a[i], "{") {
			continue
		}
		return false
	}
	return true
}

var priority = []string{"apps", "deploys", "databases", "nodes", "domains"}

func rank(r route) int {
	seg := strings.Split(strings.TrimPrefix(r.Path, "/api/v1/"), "/")
	for i, p := range priority {
		if seg[0] == p {
			return i
		}
	}
	return len(priority)
}

// topGaps orders gaps by how often people reach for them and keeps the first topN.
func topGaps(gaps []route) []route {
	top := append([]route(nil), gaps...)
	sort.SliceStable(top, func(i, j int) bool {
		ri, rj := rank(top[i]), rank(top[j])
		if ri != rj {
			return ri < rj
		}
		di, dj := strings.Count(top[i].Path, "/"), strings.Count(top[j].Path, "/")
		if di != dj {
			return di < dj
		}
		if (top[i].Method == "GET") != (top[j].Method == "GET") {
			return top[i].Method == "GET"
		}
		return top[i].Path < top[j].Path
	})
	if len(top) > topN {
		top = top[:topN]
	}
	return top
}

func writeTable(b *bytes.Buffer, gaps []route) {
	b.WriteString("| Method | Path | Ability |\n| --- | --- | --- |\n")
	for _, r := range topGaps(gaps) {
		fmt.Fprintf(b, "| %s | `%s` | %s |\n", r.Method, r.Path, r.Ability)
	}
}

func render(gaps []route, total int) []byte {
	var b bytes.Buffer
	b.WriteString("<!-- Code generated by scripts/gen-cli-api-parity; DO NOT EDIT. -->\n\n# CLI and API parity\n\n")
	fmt.Fprintf(&b, "%d of %d API routes have no CLI verb that names their path. ", len(gaps), total)
	b.WriteString("Call any of them with the raw verb: `levelrail-cli api <path>` (add `-X POST` and `-f key=value` or `--input` where the route needs a body).\n\n")
	b.WriteString("The count is matched by path literals in the CLI sources, so it can over-report routes the CLI builds dynamically. A ratchet test fails when the count grows.\n\n")
	b.WriteString("## Most useful gaps\n\n")
	writeTable(&b, gaps)
	return b.Bytes()
}
