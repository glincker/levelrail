package api

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func packed(t *testing.T, zst bool, plain string) string {
	t.Helper()
	var buf bytes.Buffer
	var w io.WriteCloser = gzip.NewWriter(&buf)
	if zst {
		enc, err := zstd.NewWriter(&buf)
		if err != nil {
			t.Fatal(err)
		}
		w = enc
	}
	if _, err := io.WriteString(w, plain); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

const decompressImportPath = "/api/v1/databases/main/import"

func TestDatabaseImport_CompressedDumpIsRestoredPlain(t *testing.T) {
	const dump = "select 1; -- CANARY-PLAIN"
	for name, zst := range map[string]bool{"gzip": false, "zstd": true} {
		t.Run(name, func(t *testing.T) {
			rt, _, fake, tok := newImportFixture(t, "")
			rec := incTokenPost(rt, tok, decompressImportPath, packed(t, zst, dump))
			if rec.Code != http.StatusOK || fake.restores != 1 || !fake.replacedWith(dump) {
				t.Fatalf("import = %d restores=%d body=%s", rec.Code, fake.restores, rec.Body.String())
			}
		})
	}
}

func TestDatabaseImport_DecompressionBombIs413WithNoSpoolLeft(t *testing.T) {
	for name, zst := range map[string]bool{"gzip": false, "zstd": true} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("TMPDIR", t.TempDir())
			rt, _, fake, tok := newImportFixture(t, "")
			if _, err := rt.runtimeSettings.Set(t.Context(), runtimesettings.KeyDatabaseImportMaxBytes, json.RawMessage("1048576"), "test"); err != nil {
				t.Fatal(err)
			}
			body := packed(t, zst, strings.Repeat("x", 8<<20))
			if len(body) >= 1<<20 {
				t.Fatalf("compressed body is %d bytes, not under the cap", len(body))
			}
			rec := incTokenPost(rt, tok, decompressImportPath, body)
			if rec.Code != http.StatusRequestEntityTooLarge || fake.restores != 0 {
				t.Fatalf("bomb = %d restores=%d, want 413 and no restore", rec.Code, fake.restores)
			}
			if left, _ := os.ReadDir(os.TempDir()); len(left) != 0 {
				t.Fatalf("spool files left behind: %d", len(left))
			}
		})
	}
}

func TestDatabaseImport_UnusableUploadIs400BeforeRestore(t *testing.T) {
	gz := packed(t, false, "select 1;")
	for name, body := range map[string]string{
		"cut off gzip":     gz[:len(gz)-6],
		"damaged zstd":     "\x28\xb5\x2f\xfd\x00\x01binary",
		"compressed twice": packed(t, false, gz),
		"pg custom format": "PGDMP\x01\x0e\x00",
		"gzipped custom":   packed(t, false, "PGDMP\x01\x0e\x00"),
	} {
		t.Run(name, func(t *testing.T) {
			rt, _, fake, tok := newImportFixture(t, "")
			rec := incTokenPost(rt, tok, decompressImportPath, body)
			if rec.Code != http.StatusBadRequest || fake.restores != 0 {
				t.Fatalf("import = %d restores=%d body=%s, want 400 and no restore", rec.Code, fake.restores, rec.Body.String())
			}
		})
	}
}

func TestImportFailureMessage_OneSentencePerClass(t *testing.T) {
	seen := map[string]string{}
	for _, class := range []string{"dump_not_readable", "permission", "auth", "schema_conflict", "runtime", "engine_exit"} {
		msg := importFailureMessage(class, store.EnginePostgres)
		if other, dup := seen[msg]; dup {
			t.Errorf("%s and %s share a sentence", class, other)
		}
		seen[msg] = class
	}
}
