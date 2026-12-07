// Command gen-cli-api-parity writes docs/cli-api-parity.md: the API routes no
// CLI source file names by path. With --check it writes nothing and exits 1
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
	"regexp"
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
	body := render(gaps, total)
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
		if !covered(r.Path, lits) {
			gaps = append(gaps, r)
		}
	}
	return gaps, len(routes), nil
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

var verbRe = regexp.MustCompile(`%[sdv]`)

// cliPathLiterals collects "/api/v1/..." paths from non-test sources of the CLI
// and the API client: plain literals, printf formats and "+" chains, with
// verbs and non-literal operands turned into "{}" wildcards.
func cliPathLiterals(dir string) ([]string, error) {
	var files []string
	for _, d := range []string{dir, filepath.Join(dir, "../../internal/apiclient")} {
		m, err := filepath.Glob(filepath.Join(d, "*.go"))
		if err != nil {
			return nil, err
		}
		files = append(files, m...)
	}
	seen := map[string]bool{}
	for _, p := range files {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
		if err != nil {
			return nil, err
		}
		inner := map[ast.Node]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			if inner[n] {
				return true
			}
			e, ok := n.(ast.Expr)
			if !ok {
				return true
			}
			switch x := e.(type) {
			case *ast.BasicLit:
			case *ast.BinaryExpr:
				if x.Op != token.ADD {
					return true
				}
				markInner(x, inner)
			default:
				return true
			}
			s := flatten(e)
			if !strings.HasPrefix(s, "/api/v1/") {
				return true
			}
			if i := strings.IndexAny(s, "? #"); i >= 0 {
				s = s[:i]
			}
			s = strings.ReplaceAll(verbRe.ReplaceAllString(s, "{}"), "{}{}", "{}")
			seen[s] = true
			return true
		})
	}
	out := make([]string, 0, len(seen))
	for s := range seen {
		out = append(out, s)
	}
	sort.Strings(out)
	return out, nil
}

func markInner(b *ast.BinaryExpr, inner map[ast.Node]bool) {
	for _, o := range []ast.Expr{b.X, b.Y} {
		inner[o] = true
		if c, ok := o.(*ast.BinaryExpr); ok && c.Op == token.ADD {
			markInner(c, inner)
		}
	}
}

func flatten(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind == token.STRING {
			s, _ := strconv.Unquote(x.Value)
			return s
		}
	case *ast.BinaryExpr:
		if x.Op == token.ADD {
			return flatten(x.X) + flatten(x.Y)
		}
	}
	return "{}"
}

// covered: a literal matches segment by segment ({} on either side is a
// wildcard); a literal ending in "/" is a prefix built up by concatenation and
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
		if a[i] == b[i] || strings.HasPrefix(a[i], "{") || strings.HasPrefix(b[i], "{") {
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

func render(gaps []route, total int) []byte {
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
	var b bytes.Buffer
	b.WriteString("<!-- Code generated by scripts/gen-cli-api-parity; DO NOT EDIT. -->\n\n# CLI and API parity\n\n")
	fmt.Fprintf(&b, "%d of %d API routes have no CLI verb that names their path. ", len(gaps), total)
	b.WriteString("Call any of them with the raw verb: `levelrail-cli api <path>` (add `-X POST` and `-f key=value` or `--input` where the route needs a body).\n\n")
	b.WriteString("The count is matched by path literals in the CLI sources, so it can over-report routes the CLI builds dynamically. A ratchet test fails when the count grows.\n\n")
	b.WriteString("## Most useful gaps\n\n| Method | Path | Ability |\n| --- | --- | --- |\n")
	for _, r := range top {
		fmt.Fprintf(&b, "| %s | `%s` | %s |\n", r.Method, r.Path, r.Ability)
	}
	return b.Bytes()
}
