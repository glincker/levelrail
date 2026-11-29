package addons

import (
	"context"
	"testing"
)

func TestAutoUpdateDoesNotResurrectRemovedAddon(t *testing.T) {
	e := autoUpdateEnv(t)
	e.publishVersion(t, 2, "1.1.0", e.f.rootPriv, false)
	inner := e.client.FetchFile
	e.client.FetchFile = func(ctx context.Context, u string, limit int64) ([]byte, error) {
		if err := e.store.Remove(KindLanguage, "lang-de"); err != nil {
			t.Fatal(err)
		}
		return inner(ctx, u, limit)
	}
	if _, err := e.autoUpdate(); err != nil {
		t.Fatal(err)
	}
	if got := e.installedVersion(t); got != "" {
		t.Fatalf("a removed add-on came back as %s", got)
	}
}

func TestAutoUpdateSkipsVersionsKeptForRollback(t *testing.T) {
	e := autoUpdateEnv(t)
	e.publishVersion(t, 2, "1.1.0", e.f.rootPriv, false)
	if _, err := e.autoUpdate(); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Rollback(KindLanguage, "lang-de"); err != nil {
		t.Fatal(err)
	}
	res, err := e.autoUpdate()
	if err != nil || len(res.Updated) != 0 || len(res.Failed) != 0 {
		t.Fatalf("a rolled-back version must not be retried: %v %+v", err, res)
	}
	if got := e.installedVersion(t); got != "1.0.0" {
		t.Fatalf("current: %s", got)
	}
}
