package api

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/clitree"
)

// maxBareRefusals only goes down: a new refusal needs a guide or a family match.
const maxBareRefusals = 1159

var refusalStatuses = map[string]int{
	"StatusConflict":           http.StatusConflict,
	"StatusNotImplemented":     http.StatusNotImplemented,
	"StatusServiceUnavailable": http.StatusServiceUnavailable,
}

func TestRefusalFamiliesCarryAFix(t *testing.T) {
	for _, tc := range []struct {
		status        int
		msg, id, code string
	}{
		{http.StatusNotImplemented, "alerting is not configured on this control plane", "features.enable", errorCodeForStatus(http.StatusNotImplemented)},
		{http.StatusServiceUnavailable, "default alerts are not enabled", "features.enable", errorCodeForStatus(http.StatusServiceUnavailable)},
		{http.StatusNotImplemented, "vault is not configured on this control plane (no master key set)", "settings.master_key", errCodeMasterKeyMissing},
		{http.StatusConflict, "the upgrade is still running", "upgrade.wait", errorCodeForStatus(http.StatusConflict)},
	} {
		rec := httptest.NewRecorder()
		writeError(rec, tc.status, tc.msg)
		var body typedError
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Error != tc.msg || body.Code != tc.code || body.Fix == nil || body.Fix.ID != tc.id || body.Fix.Command == "" {
			t.Errorf("%q: %+v fix %+v", tc.msg, body, body.Fix)
		}
	}
	if _, ok := guideFor(http.StatusBadRequest, "alerting is not configured on this control plane"); ok {
		t.Error("family must only match 501 and 503")
	}
}

func TestNoNewBareRefusals(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	bare := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			if status, msg, ok := literalRefusal(n); ok {
				if _, guided := guideFor(status, msg); !guided {
					bare++
				}
			}
			return true
		})
	}
	if bare == 0 || bare > maxBareRefusals {
		t.Errorf("bare 409/501/503 refusals = %d, want 1..%d: add a guide in errfix.go", bare, maxBareRefusals)
	}
}

func TestFixCommandsNameRealVerbs(t *testing.T) {
	for _, msg := range []string{"no git source connected for this app", "project not found", "environment not found", "deploy attempt not found"} {
		g, ok := guideFor(http.StatusNotFound, msg)
		if !ok || g.fix().Command == "" {
			t.Errorf("%q: no command", msg)
			continue
		}
		words := strings.Fields(g.fix().Command)[1:]
		nodes := clitree.Tree
		for i, w := range words {
			// Arguments start at the first placeholder or flag, or once a verb takes no sub-verbs.
			if nodes == nil || strings.HasPrefix(w, "<") || strings.HasPrefix(w, "-") {
				break
			}
			node, known := nodes[w]
			if !known {
				t.Errorf("%q: unknown verb %q at %d in %q", msg, w, i, g.fix().Command)
				break
			}
			nodes = nil
			if node != nil {
				nodes = node.Subs
			}
		}
	}
}

// literalRefusal reads writeError(w, http.StatusX, "text") calls.
func literalRefusal(n ast.Node) (int, string, bool) {
	call, ok := n.(*ast.CallExpr)
	if !ok || len(call.Args) != 3 {
		return 0, "", false
	}
	if fn, ok := call.Fun.(*ast.Ident); !ok || fn.Name != "writeError" {
		return 0, "", false
	}
	sel, ok := call.Args[1].(*ast.SelectorExpr)
	if !ok {
		return 0, "", false
	}
	status, ok := refusalStatuses[sel.Sel.Name]
	lit, isLit := call.Args[2].(*ast.BasicLit)
	if !ok || !isLit {
		return 0, "", false
	}
	msg, err := strconv.Unquote(lit.Value)
	return status, msg, err == nil
}
