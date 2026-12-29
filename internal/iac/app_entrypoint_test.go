package iac

import (
	"strings"
	"testing"
)

const entrypointDoc = `version: 1
kind: App
metadata: {name: web}
spec:
  service:
    build: {type: image, image: nginx:1.27}
    port: 80
    entrypoint: ["/entry", "-v"]
`

func TestEntrypointApplyAndReplan(t *testing.T) {
	f := newFake()
	if out := applyAll(t, f, entrypointDoc, Options{}); !out.OK() {
		t.Fatalf("apply = %+v", out.Results)
	}
	if f.apps["web"]["entrypoint"] == nil {
		t.Fatalf("entrypoint not sent: %v", f.apps["web"])
	}
	if p := planFor(t, f, entrypointDoc, Options{}); p.Pending() {
		t.Fatalf("replan = %+v", p.Changes)
	}
	undeclared := strings.Replace(entrypointDoc, `    entrypoint: ["/entry", "-v"]`+"\n", "", 1)
	if p := planFor(t, f, undeclared, Options{}); p.Pending() {
		t.Fatalf("an undeclared entrypoint must stay unmanaged: %+v", p.Changes)
	}
}

func TestBuildTargetIsRefused(t *testing.T) {
	doc := strings.Replace(gitAppDoc, "path: Dockerfile}", "path: Dockerfile, target: runtime}", 1)
	docs, issues := ParseDocuments([]Source{{Name: "t.yaml", Data: []byte(doc)}})
	if len(issues) == 0 {
		_, issues = Build(docs, Options{})
	}
	for _, i := range issues {
		if strings.Contains(i.Message, "build stage") {
			return
		}
	}
	t.Fatalf("issues = %+v, want build.target refused", issues)
}
