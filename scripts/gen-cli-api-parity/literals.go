package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	// maxValues and maxDepth bound the cross product and the call inlining.
	maxValues = 64
	maxDepth  = 6
	wildcard  = "{}"
	// pending marks a parameter only a caller can fill; such paths are dropped.
	pending = "\x00"
)

var verbRe = regexp.MustCompile(`%[sdvq]`)

// source is one parsed package: its string constants and declared functions.
type source struct {
	consts map[string]ast.Expr
	funcs  map[string]*ast.FuncDecl
	decls  []*ast.FuncDecl
}

type resolver struct {
	client *source
	// shared holds constants of packages the client builds paths from, looked up by name.
	shared *source
	// methods are looked up by name alone, since there is no type information.
	methods map[string][]*ast.FuncDecl
	owner   map[*ast.FuncDecl]*source
	called  map[*ast.FuncDecl]bool
	// done keeps the shallowest depth each binding was walked at.
	done map[string]int
	// memo caches returns, which otherwise re-walks callees exponentially.
	memo  map[string][]string
	paths map[string]bool
}

// scope is the string values visible while walking one function body.
type scope struct {
	src   *source
	vars  map[string][]string
	depth int
}

// cliPathLiterals collects the "/api/v1/..." paths the CLI and the API client
// build, following constants, locals, path helpers and call arguments, with
// anything unknown turned into a "{}" wildcard.
func cliPathLiterals(dir string) ([]string, error) {
	cli, err := parseSource(dir)
	if err != nil {
		return nil, err
	}
	client, err := parseSource(filepath.Join(dir, "../../internal/apiclient"))
	if err != nil {
		return nil, err
	}
	shared, err := parseSource(filepath.Join(dir, "../../internal/trafficpolicy"))
	if err != nil {
		return nil, err
	}
	r := &resolver{
		shared: shared, client: client, methods: map[string][]*ast.FuncDecl{}, owner: map[*ast.FuncDecl]*source{},
		called: map[*ast.FuncDecl]bool{}, done: map[string]int{}, memo: map[string][]string{}, paths: map[string]bool{},
	}
	for _, src := range []*source{cli, client} {
		for _, fn := range src.decls {
			r.owner[fn] = src
			if fn.Recv != nil {
				r.methods[fn.Name.Name] = append(r.methods[fn.Name.Name], fn)
			}
		}
	}
	for fn, src := range r.owner {
		ast.Inspect(fn, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				for _, callee := range r.callees(call, src) {
					r.called[callee] = true
				}
			}
			return true
		})
	}
	for _, src := range []*source{cli, client} {
		for _, fn := range src.decls {
			// A called function's raw parameters are filled in by its callers,
			// so they do not turn into match-anything segments here.
			vars := map[string][]string{}
			if r.called[fn] {
				for _, p := range stringParams(fn) {
					vars[p] = []string{pending}
				}
			}
			r.walk(fn, vars, 0)
		}
		for _, e := range src.consts {
			r.record(r.eval(e, &scope{src: src}))
		}
	}
	out := make([]string, 0, len(r.paths))
	for s := range r.paths {
		out = append(out, s)
	}
	sort.Strings(out)
	return out, nil
}

func parseSource(dir string) (*source, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	src := &source{consts: map[string]ast.Expr{}, funcs: map[string]*ast.FuncDecl{}}
	for _, p := range files {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
		if err != nil {
			return nil, err
		}
		for _, d := range f.Decls {
			switch x := d.(type) {
			case *ast.FuncDecl:
				if x.Body == nil {
					continue
				}
				src.decls = append(src.decls, x)
				if x.Recv == nil {
					src.funcs[x.Name.Name] = x
				}
			case *ast.GenDecl:
				for _, spec := range x.Specs {
					v, ok := spec.(*ast.ValueSpec)
					if !ok || len(v.Names) != len(v.Values) {
						continue
					}
					for i, n := range v.Names {
						src.consts[n.Name] = v.Values[i]
					}
				}
			}
		}
	}
	return src, nil
}

func (r *resolver) callees(call *ast.CallExpr, src *source) []*ast.FuncDecl {
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		if d := src.funcs[fn.Name]; d != nil {
			return []*ast.FuncDecl{d}
		}
	case *ast.IndexExpr:
		return r.callees(&ast.CallExpr{Fun: fn.X}, src)
	case *ast.SelectorExpr:
		if pkg, ok := fn.X.(*ast.Ident); ok && pkg.Name == "apiclient" {
			if d := r.client.funcs[fn.Sel.Name]; d != nil {
				return []*ast.FuncDecl{d}
			}
			return nil
		}
		return r.methods[fn.Sel.Name]
	}
	return nil
}

func stringParams(fn *ast.FuncDecl) []string {
	var out []string
	for _, f := range fn.Type.Params.List {
		t := f.Type
		if v, ok := t.(*ast.Ellipsis); ok {
			t = v.Elt
		}
		if id, ok := t.(*ast.Ident); ok && id.Name == "string" {
			for _, n := range f.Names {
				out = append(out, n.Name)
			}
		}
	}
	return out
}

// bind maps a call's arguments onto the callee's string parameters.
func (r *resolver) bind(fn *ast.FuncDecl, args []ast.Expr, sc *scope) map[string][]string {
	vars := map[string][]string{}
	i := 0
	for _, f := range fn.Type.Params.List {
		for _, n := range f.Names {
			if id, ok := f.Type.(*ast.Ident); ok && id.Name == "string" && i < len(args) {
				vars[n.Name] = r.eval(args[i], sc)
			}
			i++
		}
	}
	return vars
}

// walk records every path a function body builds with the given parameters.
func (r *resolver) walk(fn *ast.FuncDecl, vars map[string][]string, depth int) {
	if name, _ := variadicParam(fn); name != "" {
		return
	}
	key := bindingKey(fn, vars)
	if at, ok := r.done[key]; (ok && at <= depth) || depth > maxDepth {
		return
	}
	r.done[key] = depth
	sc := &scope{src: r.owner[fn], vars: map[string][]string{}, depth: depth}
	for k, v := range vars {
		sc.vars[k] = v
	}
	for k, v := range allowListed(fn, sc.src) {
		sc.vars[k] = v
	}
	inner := map[ast.Node]bool{}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			r.assign(x, sc)
		case *ast.BinaryExpr:
			if x.Op == token.ADD && !inner[x] {
				markInner(x, inner)
				r.record(r.eval(x, sc))
			}
		case *ast.BasicLit:
			if !inner[x] {
				r.record(r.eval(x, sc))
			}
		case *ast.CallExpr:
			if isSprintf(x) && len(x.Args) > 0 {
				inner[x.Args[0]] = true
				if !inner[x] {
					r.record(r.eval(x, sc))
				}
				return true
			}
			for _, callee := range r.callees(x, sc.src) {
				bound := r.bind(callee, x.Args, sc)
				if len(bound) > 0 {
					r.walk(callee, bound, depth+1)
				}
				if !inner[x] {
					r.record(r.returns(callee, bound, r.spread(callee, x, sc), depth+1))
				}
			}
		}
		return true
	})
}

// allowListed narrows a parameter the function rejects unless it is a key of a
// package map ("if !views[view]"), so it does not match every segment.
func allowListed(fn *ast.FuncDecl, src *source) map[string][]string {
	out := map[string][]string{}
	for _, stmt := range fn.Body.List {
		cond, ok := stmt.(*ast.IfStmt)
		if !ok {
			continue
		}
		not, ok := cond.Cond.(*ast.UnaryExpr)
		if !ok || not.Op != token.NOT {
			continue
		}
		idx, ok := not.X.(*ast.IndexExpr)
		if !ok {
			continue
		}
		table, ok := idx.X.(*ast.Ident)
		param, isIdent := idx.Index.(*ast.Ident)
		if !ok || !isIdent {
			continue
		}
		lit, ok := src.consts[table.Name].(*ast.CompositeLit)
		if !ok {
			continue
		}
		for _, e := range lit.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				if k, ok := kv.Key.(*ast.BasicLit); ok && k.Kind == token.STRING {
					key, _ := strconv.Unquote(k.Value)
					out[param.Name] = append(out[param.Name], key)
				}
			}
		}
	}
	return out
}

func (r *resolver) assign(a *ast.AssignStmt, sc *scope) {
	for i, lhs := range a.Lhs {
		id, ok := lhs.(*ast.Ident)
		// A call with several results only gives its first one a value.
		if !ok || i >= len(a.Rhs) {
			continue
		}
		val := r.eval(a.Rhs[i], sc)
		switch a.Tok {
		case token.ADD_ASSIGN:
			val = union(sc.vars[id.Name], product(sc.vars[id.Name], val))
			r.record(val)
		case token.ASSIGN:
			val = union(sc.vars[id.Name], val)
		}
		sc.vars[id.Name] = val
	}
}

// variadicParam is the name and position of a trailing "...string" parameter.
func variadicParam(fn *ast.FuncDecl) (string, int) {
	pos := 0
	for _, f := range fn.Type.Params.List {
		if v, ok := f.Type.(*ast.Ellipsis); ok {
			if id, ok := v.Elt.(*ast.Ident); ok && id.Name == "string" && len(f.Names) == 1 {
				return f.Names[0].Name, pos
			}
		}
		pos += len(f.Names)
	}
	return "", 0
}

// spread evaluates a call's variadic arguments one segment at a time.
func (r *resolver) spread(fn *ast.FuncDecl, call *ast.CallExpr, sc *scope) [][]string {
	name, pos := variadicParam(fn)
	if name == "" || pos >= len(call.Args) {
		return nil
	}
	var out [][]string
	for _, a := range call.Args[pos:] {
		out = append(out, r.eval(a, sc))
	}
	return out
}

// returns is every value the callee's first result can take.
func (r *resolver) returns(fn *ast.FuncDecl, vars map[string][]string, rest [][]string, depth int) []string {
	res := fn.Type.Results
	if res == nil || depth > maxDepth {
		return nil
	}
	if id, ok := res.List[0].Type.(*ast.Ident); !ok || id.Name != "string" {
		return nil
	}
	key := fmt.Sprintf("%d %s %q", depth, bindingKey(fn, vars), rest)
	if out, ok := r.memo[key]; ok {
		return out
	}
	sc := &scope{src: r.owner[fn], vars: map[string][]string{}, depth: depth}
	for k, v := range vars {
		sc.vars[k] = v
	}
	variadic, _ := variadicParam(fn)
	var out []string
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			r.assign(x, sc)
		case *ast.RangeStmt:
			if id, ok := x.X.(*ast.Ident); ok && variadic != "" && id.Name == variadic {
				r.unroll(x, rest, sc)
				return false
			}
		case *ast.ReturnStmt:
			if len(x.Results) > 0 {
				out = union(out, r.eval(x.Results[0], sc))
			}
		}
		return true
	})
	r.memo[key] = out
	return out
}

// unroll runs a "for _, s := range parts" body once per argument.
func (r *resolver) unroll(loop *ast.RangeStmt, rest [][]string, sc *scope) {
	val, ok := loop.Value.(*ast.Ident)
	if !ok {
		return
	}
	for _, elem := range rest {
		sc.vars[val.Name] = elem
		for _, stmt := range loop.Body.List {
			a, ok := stmt.(*ast.AssignStmt)
			if !ok || a.Tok != token.ADD_ASSIGN {
				continue
			}
			if id, ok := a.Lhs[0].(*ast.Ident); ok {
				sc.vars[id.Name] = product(sc.vars[id.Name], r.eval(a.Rhs[0], sc))
			}
		}
	}
}

func (r *resolver) eval(e ast.Expr, sc *scope) []string {
	unknown := []string{wildcard}
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind == token.STRING {
			s, _ := strconv.Unquote(x.Value)
			return []string{s}
		}
	case *ast.ParenExpr:
		return r.eval(x.X, sc)
	case *ast.BinaryExpr:
		if x.Op == token.ADD {
			return product(r.eval(x.X, sc), r.eval(x.Y, sc))
		}
	case *ast.Ident:
		if v := sc.vars[x.Name]; len(v) > 0 {
			return v
		}
		if c := sc.src.consts[x.Name]; c != nil && sc.depth <= maxDepth {
			return r.eval(c, &scope{src: sc.src, depth: sc.depth + 1})
		}
	case *ast.SelectorExpr:
		if _, isPkg := x.X.(*ast.Ident); isPkg && r.shared != nil && sc.depth <= maxDepth {
			if c := r.shared.consts[x.Sel.Name]; c != nil {
				return r.eval(c, &scope{src: r.shared, depth: sc.depth + 1})
			}
		}
	case *ast.CallExpr:
		if isSprintf(x) && len(x.Args) > 0 {
			return r.sprintf(x.Args, sc)
		}
		if isPathEscape(x) {
			return escaped(r.eval(x.Args[0], sc))
		}
		var out []string
		for _, callee := range r.callees(x, sc.src) {
			out = union(out, r.returns(callee, r.bind(callee, x.Args, sc), r.spread(callee, x, sc), sc.depth+1))
		}
		if len(out) > 0 {
			return out
		}
	}
	return unknown
}

func (r *resolver) sprintf(args []ast.Expr, sc *scope) []string {
	var out []string
	for _, format := range r.eval(args[0], sc) {
		vals := []string{""}
		last := 0
		for i, loc := range verbRe.FindAllStringIndex(format, -1) {
			arg := []string{wildcard}
			if i+1 < len(args) {
				arg = r.eval(args[i+1], sc)
			}
			vals = product(product(vals, []string{format[last:loc[0]]}), arg)
			last = loc[1]
		}
		out = union(out, product(vals, []string{format[last:]}))
	}
	return out
}

func (r *resolver) record(vals []string) {
	for _, s := range vals {
		// A base URL or path prefix in front of the route does not change it.
		s = strings.TrimPrefix(s, wildcard)
		if !strings.HasPrefix(s, "/api/v1/") || strings.Contains(s, pending) {
			continue
		}
		if i := strings.IndexAny(s, "? #"); i >= 0 {
			s = s[:i]
		}
		// An unknown suffix glued to a fixed segment is a query or nothing.
		parts := strings.Split(s, "/")
		for i, p := range parts {
			for strings.Contains(p, wildcard+wildcard) {
				p = strings.ReplaceAll(p, wildcard+wildcard, wildcard)
			}
			if p != wildcard && !strings.HasPrefix(p, "{") {
				p = strings.TrimSuffix(p, wildcard)
			}
			parts[i] = p
		}
		r.paths[strings.Join(parts, "/")] = true
	}
}

func isPathEscape(c *ast.CallExpr) bool {
	var name string
	switch fn := c.Fun.(type) {
	case *ast.Ident:
		name = fn.Name
	case *ast.SelectorExpr:
		name = fn.Sel.Name
	}
	return name == "PathEscape" && len(c.Args) == 1
}

// escaped keeps literal segments and turns every other value into a wildcard.
func escaped(vals []string) []string {
	var out []string
	for _, v := range vals {
		if v == "" || strings.ContainsAny(v, "{"+pending) {
			v = wildcard
		}
		out = union(out, []string{v})
	}
	return out
}

func isSprintf(c *ast.CallExpr) bool {
	s, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || s.Sel.Name != "Sprintf" {
		return false
	}
	pkg, ok := s.X.(*ast.Ident)
	return ok && pkg.Name == "fmt"
}

func markInner(b *ast.BinaryExpr, inner map[ast.Node]bool) {
	for _, o := range []ast.Expr{b.X, b.Y} {
		inner[o] = true
		if c, ok := o.(*ast.BinaryExpr); ok && c.Op == token.ADD {
			markInner(c, inner)
		}
	}
}

func product(a, b []string) []string {
	if len(a) == 0 {
		a = []string{wildcard}
	}
	var out []string
	for _, x := range a {
		for _, y := range b {
			if len(out) < maxValues {
				out = append(out, x+y)
			}
		}
	}
	return out
}

func union(a, b []string) []string {
	out := append([]string(nil), a...)
	seen := map[string]bool{}
	for _, s := range a {
		seen[s] = true
	}
	for _, s := range b {
		if !seen[s] && len(out) < maxValues {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func bindingKey(fn *ast.FuncDecl, vars map[string][]string) string {
	names := make([]string, 0, len(vars))
	for k := range vars {
		names = append(names, k)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString(strconv.Itoa(int(fn.Pos())) + fn.Name.Name)
	for _, n := range names {
		b.WriteString("|" + n + "=" + strings.Join(vars[n], "\x01"))
	}
	return b.String()
}
