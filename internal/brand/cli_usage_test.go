package brand_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/clitree"
)

// Subcommands of the server binary, run on the host (see cmd/levelrail).
var serverCommands = map[string]bool{
	"setup-token": true, "recover-admin": true, "approve-signin": true, "emergency-token": true,
	"access-policy-reset": true, "emergency-unlock": true, "restore-db": true, "wrap-master-key": true,
	"restore-snapshot": true, "restore": true, "enable-https": true, "self-upgrade": true, "rollback": true,
	"restore-point": true, "security": true, "version": true, "retain": true, "upgrade-note": true,
	"migrate-check": true, "demo": true, "plugin-egress": true, "healthcheck": true, "telemetry": true,
}

// Phrases where the words after the product name are prose or data, not a command.
var allowedProse = []string{"managed by levelrail mail", "the levelrail label", "in the levelrail context", "docker --context levelrail ps"}

func TestClientCommandsNeverUseServerBinary(t *testing.T) {
	name, verbs := clientVerbs(t)
	bad := regexp.MustCompile(`(?:^|[^\w./-])` + name + ` (?:` + verbs + `)(?:$|[^\w-])`)
	for _, root := range []string{"../../web/src", "../../internal", "../../cmd"} {
		goTree := !strings.Contains(root, "web")
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			ext := filepath.Ext(path)
			if strings.Contains(path, ".test.") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			if goTree && ext != ".go" || !goTree && ext != ".ts" && ext != ".tsx" && ext != ".json" {
				return nil
			}
			data, err := os.ReadFile(path) //nolint:gosec // repo sources
			if err != nil {
				return err
			}
			for i, line := range strings.Split(string(data), "\n") {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "*") {
					continue
				}
				if goTree && !strings.ContainsAny(line, "\"`") {
					continue
				}
				for _, p := range allowedProse {
					line = strings.ReplaceAll(line, p, "")
				}
				if bad.MatchString(line) {
					t.Errorf("%s:%d shows a client command with the server binary name: %s", path, i+1, trimmed)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// In Markdown only code fences and inline code spans are commands; prose is left alone.
func TestDocsClientCommandsNeverUseServerBinary(t *testing.T) {
	name, verbs := clientVerbs(t)
	bad := regexp.MustCompile(`(?:^|[^\w./-])` + name + ` (?:` + verbs + `)(?:$|[\s)\x60])`)
	span := regexp.MustCompile("`[^`]+`")
	err := filepath.WalkDir("../../docs", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".md" {
			return err
		}
		data, err := os.ReadFile(path) //nolint:gosec // repo sources
		if err != nil {
			return err
		}
		fenced := false
		for i, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "```") {
				fenced = !fenced
				continue
			}
			code := []string{line}
			if !fenced {
				code = span.FindAllString(line, -1)
			}
			for _, c := range code {
				for _, p := range allowedProse {
					c = strings.ReplaceAll(c, p, "")
				}
				if bad.MatchString(c) && !strings.Contains(c, "git remote ") {
					t.Errorf("%s:%d shows a client command with the server binary name: %s", path, i+1, c)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// clientVerbs returns the quoted server binary name and an alternation of client-only verbs.
func clientVerbs(t *testing.T) (string, string) {
	t.Helper()
	b, err := brand.LoadEmbedded()
	if err != nil {
		t.Fatal(err)
	}
	var verbs []string
	for v := range clitree.Tree {
		if !serverCommands[v] {
			verbs = append(verbs, regexp.QuoteMeta(v))
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(verbs)))
	return regexp.QuoteMeta(b.BinaryName), strings.Join(verbs, "|")
}

func TestClientNames(t *testing.T) {
	b, err := brand.LoadEmbedded()
	if err != nil {
		t.Fatal(err)
	}
	if b.CLIBinaryName != b.BinaryName+"-cli" || b.ClientCommand() == b.BinaryName {
		t.Fatalf("client names = %q, %q", b.CLIBinaryName, b.ClientCommand())
	}
	t.Setenv("APP_BRAND_BINARY_NAME", "acme")
	b, err = brand.LoadEmbedded()
	if err != nil {
		t.Fatal(err)
	}
	if b.ClientCommand() != "acme-cli" {
		t.Fatalf("renamed client = %q", b.ClientCommand())
	}
}
