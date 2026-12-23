package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAnnounceSetupLink(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("APP_DATA_DIR", dir)
	t.Setenv("APP_HTTP_ADDR", "192.168.1.20:18081")
	t.Setenv(envSetupLinkLog, "")
	db, err := store.Open(ctx, filepath.Join(dir, storeFilename))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	run := func(inContainer bool) string {
		var b bytes.Buffer
		announceSetupLink(ctx, &b, db, inContainer)
		return b.String()
	}
	if got := run(true); !strings.Contains(got, "http://192.168.1.20:18081/login#setup=") {
		t.Fatalf("container link missing: %q", got)
	} else if !strings.Contains(got, "\ntoken: ") {
		t.Fatalf("token not on its own line: %q", got)
	}
	if got := run(false); got != "" {
		t.Fatalf("bare metal printed %q", got)
	}
	for v, printed := range map[string]bool{"true": true, "1": true, "false": false, "0": false, "off": false, "no": false, "disabled": false, " ": false} {
		t.Setenv(envSetupLinkLog, v)
		if got := run(true); (got != "") != printed {
			t.Fatalf("switch %q: printed %q", v, got)
		}
	}
	t.Setenv(envSetupLinkLog, "")
	if err := db.CreateUser(ctx, store.User{ID: "u1", Email: "admin", DisplayName: "admin"}); err != nil {
		t.Fatal(err)
	}
	if got := run(true); got != "" {
		t.Fatalf("printed after a user exists: %q", got)
	}
}
