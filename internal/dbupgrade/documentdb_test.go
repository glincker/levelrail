package dbupgrade

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestDocumentDBCatalogAndRevert(t *testing.T) {
	c, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	ec, ok := c.Engine(store.EngineDocumentDB)
	if !ok || ec.ImageRevert || ec.AutoMax != autoNone {
		t.Fatalf("catalog = %+v ok = %v", ec, ok)
	}
	from, ok1 := parseVersion("pg17-1.0.1")
	to, ok2 := parseVersion("pg17-1.2.0")
	if !ok1 || !ok2 || from.prefix != "pg17-" || compareVersions(to, from) <= 0 || classify(ec.Levels, from, to) != KindMinor {
		t.Fatalf("from = %+v to = %+v", from, to)
	}
	ec.ImageRevert = true
	c.engines[store.EngineDocumentDB] = ec
	r := &Runner{Catalog: c}
	if r.imageRevert(store.EngineDocumentDB) {
		t.Fatal("an older documentdb release must never be put back on an upgraded volume")
	}
}
