package main

import (
	"strings"
	"testing"
)

func TestDocumentDBCLI(t *testing.T) {
	if _, err := planDatabaseCreate(createDatabaseFlags{name: "docs", engine: "documentdb", version: "pg17-1.2.0"}); err != nil {
		t.Fatalf("documentdb create refused: %v", err)
	}
	if _, err := planDatabaseCreate(createDatabaseFlags{name: "pg-docs", engine: "documentdb", version: "pg17-1.2.0"}); err == nil {
		t.Error("reserved name must be refused")
	}
	for _, engine := range []string{"mongodb", "documentdb"} {
		if got := connectUser(engine, "docs"); got != "docs" {
			t.Errorf("connectUser(%s) = %q, want docs", engine, got)
		}
	}
	got := connectString(connectTarget{engine: "documentdb", user: "docs", host: "127.0.0.1", port: 5000})
	if !strings.HasPrefix(got, "mongodb://docs@127.0.0.1:5000/?tls=true") || !strings.Contains(got, "authSource=admin") {
		t.Errorf("connectString = %q", got)
	}
}
