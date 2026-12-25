package apiclient

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestDryRunHandBuiltRequestsSendNothing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			t.Errorf("dry run sent %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "t", WithDryRun())
	ctx := context.Background()
	body := func() io.Reader { return strings.NewReader("x") }
	event := func(AIChatSSEEvent) error { return nil }

	tests := []struct {
		name, method string
		call         func() error
	}{
		{"compose stack", http.MethodPost, func() error {
			_, err := c.DeployComposeStack(ctx, "a", []byte("x"), nil)
			return err
		}},
		{"compose template", http.MethodPost, func() error {
			_, err := c.DeployComposeFromTemplate(ctx, "a", []byte("x"), "tpl")
			return err
		}},
		{"organization avatar", http.MethodPut, func() error {
			_, err := c.SetOrganizationAvatar(ctx, "o", []byte("x"))
			return err
		}},
		{"ai message", http.MethodPost, func() error { return c.SendAIChatMessage(ctx, "s", "hi", event) }},
		{"ai confirmation", http.MethodPost, func() error { return c.ResolveAIChatConfirmation(ctx, "s", "c", true, event) }},
		{"env reveal", http.MethodPost, func() error {
			_, err := c.ExportEnvRevealed(ctx, "a", "dotenv", nil)
			return err
		}},
		{"tls export", http.MethodPost, func() error {
			_, _, err := c.ExportTLSCertificate(ctx, TLSExportRequest{})
			return err
		}},
		{"project archive", http.MethodPost, func() error {
			_, err := c.ExportProjectArchiveTo(ctx, "p", ProjectArchiveExportRequest{}, io.Discard)
			return err
		}},
		{"source upload", http.MethodPost, func() error {
			_, err := c.UploadSource(ctx, "a", body(), 1, nil)
			return err
		}},
		{"site upload", http.MethodPost, func() error {
			_, err := c.UploadSiteZip(ctx, "a", body(), 1, nil)
			return err
		}},
		{"asset direct", http.MethodPut, func() error {
			_, _, err := c.UploadAssetDirect(ctx, "b", "k", "text/plain", 1, body())
			return err
		}},
		{"asset presigned", http.MethodPut, func() error {
			return c.PutPresigned(ctx, AssetUpload{URL: srv.URL + "/bucket/k?sig=hidden"}, 1, body())
		}},
		{"volume file", http.MethodPut, func() error {
			_, err := c.UploadVolumeFile(ctx, "a", "v", "f", body())
			return err
		}},
		{"volume import", http.MethodPost, func() error {
			_, err := c.ImportVolume(ctx, "a", "v", body(), true)
			return err
		}},
		{"database import", http.MethodPost, func() error {
			_, err := c.ImportDatabase(ctx, "d", body(), false, "")
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var dry *DryRunError
			if err := tt.call(); !errors.As(err, &dry) {
				t.Fatalf("want a DryRunError, got %v", err)
			}
			if dry.Method != tt.method || !strings.HasPrefix(dry.Path, "/") || strings.Contains(dry.Path, "hidden") {
				t.Fatalf("got %s %s", dry.Method, dry.Path)
			}
		})
	}
}

func TestDryRunAllowsComposePreview(t *testing.T) {
	if err := RefuseDryRun(true, http.MethodPost, composePreviewPath+"?profiles=a"); err != nil {
		t.Fatal(err)
	}
}

// A function that builds a writing request must apply the dry-run rule itself or use newRequest.
func TestWritingRequestsApplyDryRun(t *testing.T) {
	// A sign-in without a client, so there is no dry-run setting to apply.
	exempt := map[string]bool{"RedeemLoginLink": true}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || exempt[fn.Name.Name] {
				continue
			}
			writes, checked := false, false
			ast.Inspect(fn, func(n ast.Node) bool {
				switch v := n.(type) {
				case *ast.Ident:
					checked = checked || v.Name == "RefuseDryRun" || v.Name == "dryRun"
				case *ast.CallExpr:
					writes = writes || buildsWrite(v)
				}
				return true
			})
			if writes && !checked {
				t.Errorf("%s: %s builds a writing request without the dry-run rule, use c.newRequest", name, fn.Name.Name)
			}
		}
	}
}

func buildsWrite(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "http" {
		return false
	}
	arg := 0
	switch sel.Sel.Name {
	case "NewRequest":
	case "NewRequestWithContext":
		arg = 1
	default:
		return false
	}
	method, ok := call.Args[arg].(*ast.SelectorExpr)
	return !ok || (method.Sel.Name != "MethodGet" && method.Sel.Name != "MethodHead")
}
