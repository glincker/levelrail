package main

import (
	"strings"
	"testing"
)

func TestLoopbackNotes(t *testing.T) {
	got := loopbackNotes(map[string]string{ //nolint:gosec // fake test value
		"DATABASE_URL": "postgres://u:hunter2@localhost:5432/app",
		"REDIS":        "127.0.0.1:6379",
		"MYSQL_DSN":    "u:hunter2@tcp(localhost:3306)/app",
		"HOST":         "127.0.0.1",
		"BIND":         "0.0.0.0",
		"API":          "https://api.example.com/localhost-docs",
	})
	all := strings.Join(got, "\n")
	if len(got) != 4 || strings.Contains(all, "hunter2") || !strings.Contains(all, "port 5432") || !strings.Contains(all, "use 0.0.0.0") {
		t.Fatalf("%v", got)
	}
}
