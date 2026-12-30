package main

import "testing"

func TestDrillFixCommandNamesTheLinkedDatabase(t *testing.T) {
	for database, want := range map[string]string{
		"pg": "cli backups trigger pg --target ID",
		"":   "cli backups trigger DATABASE --target ID",
	} {
		if got := drillFixCommand("cli", "shop", "app", "web", database, "no_backup"); got != want {
			t.Errorf("database %q: got %q, want %q", database, got, want)
		}
	}
}
