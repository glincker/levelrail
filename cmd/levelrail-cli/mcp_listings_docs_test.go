package main

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile("../../" + rel) //nolint:gosec // fixed repo-relative test path
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The listing page states tool counts, so they must equal the numbers the budget tests generate.
func TestMCPListingsDocMatchesToolCounts(t *testing.T) {
	var counts map[string]struct{ Tools, AllTools int }
	if err := json.Unmarshal([]byte(readRepoFile(t, "web/src/lib/agentModes.gen.json")), &counts); err != nil {
		t.Fatal(err)
	}
	doc := readRepoFile(t, "docs/mcp-listings.md")
	for mode, c := range counts {
		row := fmt.Sprintf("| `%s` | %d | %d |", mode, c.Tools, c.AllTools)
		if !strings.Contains(doc, row) {
			t.Errorf("docs/mcp-listings.md is missing the row %q", row)
		}
	}
	for _, client := range printConfigClients {
		if !strings.Contains(doc, "`"+client+"`") {
			t.Errorf("docs/mcp-listings.md does not name client %s", client)
		}
	}
	if !strings.Contains(readRepoFile(t, "llms.txt"), "mcp print-config") {
		t.Error("llms.txt lacks the print-config pointer")
	}
}

func TestServerJSONIsListable(t *testing.T) {
	var sj struct {
		Schema      string `json:"$schema"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Remotes     []struct {
			Type, URL string
			Headers   []struct {
				Name     string
				IsSecret bool
				Value    string
			}
		} `json:"remotes"`
	}
	raw := readRepoFile(t, "server.json")
	if err := json.Unmarshal([]byte(raw), &sj); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[a-zA-Z0-9.-]+/[a-zA-Z0-9._-]+$`).MatchString(sj.Name) || len(sj.Description) > 100 || len(sj.Description) == 0 {
		t.Fatalf("name or description breaks the registry schema: %q %q", sj.Name, sj.Description)
	}
	if !strings.Contains(sj.Schema, "static.modelcontextprotocol.io/schemas/") {
		t.Fatalf("schema %q", sj.Schema)
	}
	if len(sj.Remotes) != 1 || sj.Remotes[0].Type != "streamable-http" || !strings.HasSuffix(sj.Remotes[0].URL, "/mcp") {
		t.Fatalf("remote %+v", sj.Remotes)
	}
	h := sj.Remotes[0].Headers
	if len(h) != 1 || h[0].Name != "Authorization" || !h[0].IsSecret || !strings.HasPrefix(h[0].Value, "Bearer {") {
		t.Fatalf("remote header %+v", h)
	}
}
