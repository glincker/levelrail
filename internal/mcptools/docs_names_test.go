package mcptools

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var docNameRe = regexp.MustCompile("`([a-z]+(?:_[a-z]+)+)`")

// Parameter, field and state names that share a first word with some tool.
var docNonToolNames = map[string]bool{
	"deploy_id": true, "read_only": true, "read_write": true, "list_changed": true,
}

// A backticked name that looks like a tool must be a registered tool or prompt.
func TestDocsToolNamesExist(t *testing.T) {
	known := map[string]bool{}
	verbs := map[string]bool{}
	for name := range toolTable {
		known[name] = true
		verb, _, _ := strings.Cut(name, "_")
		verbs[verb] = true
	}
	session := newTestSession(t, func(http.ResponseWriter, *http.Request) {})
	for p, err := range session.Prompts(context.Background(), nil) {
		if err != nil {
			t.Fatalf("list prompts: %v", err)
		}
		known[p.Name] = true
	}
	for _, name := range isToolsetMetaToolNames() {
		known[name] = true
	}
	var paths []string
	for _, pattern := range []string{"../../docs/mcp*.md", "../../skills/*/SKILL.md"} {
		found, err := filepath.Glob(pattern)
		if err != nil || len(found) == 0 {
			t.Fatalf("%s: no files: %v", pattern, err)
		}
		paths = append(paths, found...)
	}
	for _, path := range paths {
		raw, err := os.ReadFile(path) //nolint:gosec // fixed repo path
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(raw), "\n") {
			for _, m := range docNameRe.FindAllStringSubmatch(line, -1) {
				verb, _, _ := strings.Cut(m[1], "_")
				if verbs[verb] && !known[m[1]] && !docNonToolNames[m[1]] {
					t.Errorf("%s:%d: unknown MCP tool %q", path, i+1, m[1])
				}
			}
		}
	}
}
