package iac

import (
	"os"
	"path/filepath"
	"testing"
)

// The TypeScript package under sdk/iac-typescript writes these files; they
// must parse, build against the schema and plan cleanly with the real code.
func TestSDKGoldenDocumentsPlanCleanly(t *testing.T) {
	root := filepath.Join("..", "..", "sdk", "iac-typescript", "test", "golden")
	cases, err := filepath.Glob(filepath.Join(root, "*"))
	if err != nil || len(cases) == 0 {
		t.Fatalf("no sdk golden cases under %s: %v", root, err)
	}
	enableCompose(t)
	for _, dir := range cases {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			var srcs []Source
			files, err := filepath.Glob(filepath.Join(dir, "*", "*.yaml"))
			for _, p := range files {
				data, rerr := os.ReadFile(filepath.Clean(p))
				if rerr != nil {
					t.Fatal(rerr)
				}
				srcs = append(srcs, Source{Name: p, Data: data})
			}
			if err != nil || len(srcs) == 0 {
				t.Fatalf("read goldens: %v", err)
			}
			docs, issues := ParseDocuments(srcs)
			if len(issues) > 0 {
				t.Fatalf("parse issues: %v", issues)
			}
			opts := Options{Vars: map[string]string{"IMAGE_TAG": "1.0.0"}, Secrets: map[string]string{"STRIPE_KEY": "x"},
				Attachments: map[string][]byte{"shop/compose.yaml": []byte("services: {web: {image: nginx}}\n")}}
			res, issues := Build(docs, opts)
			if len(issues) > 0 {
				t.Fatalf("build issues: %v", issues)
			}
			if len(res) != len(docs) {
				t.Fatalf("built %d resources from %d documents", len(res), len(docs))
			}
		})
	}
}
