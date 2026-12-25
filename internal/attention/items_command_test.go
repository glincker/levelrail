package attention

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestCommandFor(t *testing.T) {
	t.Parallel()
	items := Build(Input{Failed: []apiclient.FailedDeployResource{{DeployAttemptResource: apiclient.DeployAttemptResource{ServiceName: "api"}}}})
	if len(items) != 1 || !strings.HasSuffix(items[0].Command, " attention fix deploy:api") {
		t.Fatalf("items = %+v", items)
	}
	for _, tc := range []struct{ kind, subject, suffix string }{
		{KindBackupOverdue, "pg", " attention fix backup_overdue:pg"},
		{"doctor", "a 'b'; rm", ` attention fix 'doctor:a '\''b'\''; rm'`},
		{KindDeviceLogin, "x", ""},
		{"app", "-rf", ""},
		{"app", "a\nb", ""},
	} {
		got := commandFor(newItem(Warning, tc.kind, tc.subject, ""))
		if (tc.suffix == "") != (got == "") || !strings.HasSuffix(got, tc.suffix) {
			t.Errorf("commandFor(%s, %q) = %q", tc.kind, tc.subject, got)
		}
	}
}

func TestCommandFor_EveryKindHasCommandOrReason(t *testing.T) {
	t.Parallel()
	params := map[string]string{"app": "web", "scope": "team", "scope_id": "t1", "project": "p1"}
	for _, kind := range Kinds() {
		cmd := commandFor(Item{ID: kind + ":x", Kind: kind, Subject: "x", Params: params})
		if (cmd == "") == (NoCommandReason(kind) == "") {
			t.Errorf("kind %s: command %q, reason %q, want exactly one", kind, cmd, NoCommandReason(kind))
		}
	}
}

// A new Kind constant must be listed, or the table above never sees it.
func TestKinds_ListsEveryKindConstant(t *testing.T) {
	t.Parallel()
	for _, file := range []string{"attention.go", "items.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, name := range spec.Names {
				if !strings.HasPrefix(name.Name, "Kind") || i >= len(spec.Values) {
					continue
				}
				lit, ok := spec.Values[i].(*ast.BasicLit)
				if !ok {
					continue
				}
				if v, err := strconv.Unquote(lit.Value); err != nil || !slices.Contains(Kinds(), v) {
					t.Errorf("%s (%s) is missing from Kinds()", name.Name, lit.Value)
				}
			}
			return true
		})
	}
}
