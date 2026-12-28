package runtimesettings

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Keys with no static reader when the ratchet started (some are built by name). Only shrink this.
var keysWithoutReader = map[string]bool{
	"branches.activity_interval":            true,
	"branches.mask_preview_rows":            true,
	"branches.preview_default_ttl":          true,
	"branches.size_interval":                true,
	"build.buildkitd_cpu_shares":            true,
	"build.buildkitd_pids_limit":            true,
	"cloudflare.cache_ttl_access":           true,
	"cloudflare.cache_ttl_analytics":        true,
	"cloudflare.cache_ttl_certs":            true,
	"cloudflare.cache_ttl_dns":              true,
	"cloudflare.cache_ttl_overview":         true,
	"cloudflare.cache_ttl_r2":               true,
	"cloudflare.cache_ttl_registrar":        true,
	"cloudflare.cache_ttl_security":         true,
	"cloudflare.cache_ttl_tokens":           true,
	"cloudflare.cache_ttl_tunnels":          true,
	"cloudflare.cache_ttl_workers":          true,
	"cloudflare.cache_ttl_zones":            true,
	"k8s.in_cluster_enabled":                true,
	"nodes.agent_buffer_max_bytes":          true,
	"nodes.agent_buffer_max_items":          true,
	"runtime.cap_add_enabled":               true,
	"runtime.dns_max":                       true,
	"runtime.extra_hosts_max":               true,
	"runtime.no_new_privileges_off_enabled": true,
	"runtime.pids_limit_max":                true,
	"runtime.shm_max_bytes":                 true,
	"runtime.stop_timeout_max_seconds":      true,
	"runtime.tmpfs_default_bytes":           true,
	"runtime.tmpfs_max":                     true,
	"runtime.tmpfs_max_bytes":               true,
	"runtime.ulimit_bytes_max":              true,
	"runtime.ulimit_count_max":              true,
	"stacks.oidc_ttl":                       true,
	"ui.outbound_utm":                       true,
}

var quotedKeyRe = regexp.MustCompile(`'([a-z0-9_]+(?:\.[a-z0-9_]+)+)'`)

type settingReaders struct {
	// consts maps a key to the constant names that hold it.
	consts map[string][]string
	names  map[string]bool
	keys   map[string]bool
}

// A reader is any use of a key or its constant outside the registration itself.
func TestEveryRegisteredKeyHasAReader(t *testing.T) {
	r := settingReaders{consts: map[string][]string{}, names: map[string]bool{}, keys: map[string]bool{}}
	for _, root := range []string{".", "../../cmd", "../../internal", "../../kit", "../../web/src"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if root != "." && d.Name() == "runtimesettings" {
					return filepath.SkipDir
				}
				return nil
			}
			switch {
			case strings.HasSuffix(path, "_test.go"), strings.Contains(path, ".test."):
			case strings.HasSuffix(path, ".go"):
				return r.addGo(path, root == ".")
			case strings.HasSuffix(path, ".ts"), strings.HasSuffix(path, ".tsx"):
				raw, err := os.ReadFile(path) //nolint:gosec // walking the checked-out tree
				if err != nil {
					return err
				}
				for _, m := range quotedKeyRe.FindAllStringSubmatch(string(raw), -1) {
					r.keys[m[1]] = true
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("scan %s: %v", root, err)
		}
	}
	for _, key := range registeredKeys() {
		read := r.keys[key]
		for _, name := range r.consts[key] {
			read = read || r.names[name]
		}
		switch {
		case !read && !keysWithoutReader[key]:
			t.Errorf("setting %q is registered but nothing reads it: wire it or remove it", key)
		case read && keysWithoutReader[key]:
			t.Errorf("setting %q has a reader now: drop it from keysWithoutReader", key)
		}
	}
}

func (r *settingReaders) addGo(path string, own bool) error {
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		return err
	}
	for _, decl := range f.Decls {
		if own {
			if g, ok := decl.(*ast.GenDecl); ok && g.Tok == token.CONST {
				r.addConsts(g)
				continue
			}
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "init" {
				continue
			}
		}
		ast.Inspect(decl, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.BasicLit:
				if s, err := strconv.Unquote(v.Value); v.Kind == token.STRING && err == nil {
					r.keys[s] = true
				}
			case *ast.Ident:
				if own {
					r.names[v.Name] = true
				}
			case *ast.SelectorExpr:
				if x, ok := v.X.(*ast.Ident); ok && x.Name == "runtimesettings" {
					r.names[v.Sel.Name] = true
				}
			}
			return true
		})
	}
	return nil
}

func (r *settingReaders) addConsts(g *ast.GenDecl) {
	for _, spec := range g.Specs {
		v, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for i, value := range v.Values {
			lit, ok := value.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING || i >= len(v.Names) {
				continue
			}
			if s, err := strconv.Unquote(lit.Value); err == nil {
				r.consts[s] = append(r.consts[s], v.Names[i].Name)
			}
		}
	}
}
