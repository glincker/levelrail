package database

import (
	"strings"
	"testing"
)

func TestMongoOplogCommandFailsUntilWritablePrimary(t *testing.T) {
	cmd := mongoOplogCommand("db-x", []string{"--quiet"})
	js := cmd[4]
	for _, want := range []string{`host: "db-x:27017"`, "if (i.ok !== 1) { quit(1) }", "d.hello().isWritablePrimary", "if (n >= 60) { quit(1) }"} {
		if !strings.Contains(js, want) {
			t.Errorf("initiate script lacks %q: %s", want, js)
		}
	}
	if cmd[len(cmd)-1] != "--quiet" {
		t.Errorf("extra args dropped: %v", cmd)
	}
}
