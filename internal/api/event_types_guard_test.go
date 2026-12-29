package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/eventhook/eventtypes"
)

var dottedEventType = regexp.MustCompile(`^[a-z_]+\.[a-z_]+$`)

// Families that name audit actions or internal signals, never webhook event types.
var notWebhookFamilies = []string{"account", "preferences", "onboarding", "policy", "git"}

// emittedEventTypes reads the source for event type names: constants called like
// an event, every constant of the eventtypes package, and literals passed to emit.
func emittedEventTypes(t *testing.T) map[string]string {
	t.Helper()
	found := map[string]string{}
	add := func(e ast.Expr, path string) {
		lit, ok := e.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return
		}
		v, err := strconv.Unquote(lit.Value)
		if err != nil || !dottedEventType.MatchString(v) {
			return
		}
		family, _, _ := strings.Cut(v, ".")
		if !slices.Contains(notWebhookFamilies, family) {
			found[v] = path
		}
	}
	fset := token.NewFileSet()
	for _, root := range []string{"..", "../../cmd"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			inTypes := file.Name.Name == "eventtypes"
			ast.Inspect(file, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.ValueSpec:
					for i, name := range x.Names {
						// Setting keys, cleanup targets and certificate audit abilities are not events.
						skip := strings.HasPrefix(name.Name, "Key") || strings.HasPrefix(name.Name, "Target") || strings.HasPrefix(name.Name, "CertEventAbility")
						if i < len(x.Values) && !skip && (inTypes || strings.Contains(strings.ToLower(name.Name), "event")) {
							add(x.Values[i], path)
						}
					}
				case *ast.CallExpr:
					var fn string
					switch f := x.Fun.(type) {
					case *ast.Ident:
						fn = f.Name
					case *ast.SelectorExpr:
						fn = f.Sel.Name
					}
					if fn == "emit" || fn == "Emit" || fn == "EmitEvent" {
						for _, arg := range x.Args {
							add(arg, path)
						}
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatalf("read source under %s: %v", root, err)
		}
	}
	return found
}

func TestEveryEmittedEventTypeIsListed(t *testing.T) {
	found := emittedEventTypes(t)
	// Proves the scan sees constants and emit literals, so it cannot pass empty.
	for _, want := range []string{"host.pressure", "release_binding.unbound", eventtypes.AttentionOpened} {
		if _, ok := found[want]; !ok {
			t.Fatalf("source scan missed %q", want)
		}
	}
	listed := eventtypes.All()
	for typ, path := range found {
		if !slices.Contains(listed, typ) {
			t.Errorf("%s emits %q, which is not in eventtypes", path, typ)
		}
	}
}
