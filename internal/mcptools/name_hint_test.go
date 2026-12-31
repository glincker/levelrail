package mcptools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestCloseNames(t *testing.T) {
	got := closeNames("shpo", []string{"shop", "blog", "shpo-worker"})
	if want := []string{"shop", "shpo-worker"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := closeNames("zzzzzz", []string{"shop"}); len(got) != 0 {
		t.Fatalf("got %v, want none", got)
	}
}

func TestHintSourceListsDatabasesForDatabaseErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/databases" {
			t.Errorf("path = %s, want the database list", r.URL.Path)
		}
		_, _ = w.Write([]byte(`[{"name":"orders"}]`))
	}))
	defer srv.Close()
	keys, list := hintSource(apiclient.NewClient(srv.URL, "t"), "database not found")
	if list == nil || askedName([]byte(`{"database":"ordres"}`), keys) != "ordres" {
		t.Fatalf("keys = %v, list nil = %v", keys, list == nil)
	}
	names, err := list(context.Background())
	if err != nil || !slices.Equal(closeNames("ordres", names), []string{"orders"}) {
		t.Fatalf("names = %v, err = %v", names, err)
	}
	if _, none := hintSource(nil, "node not found"); none != nil {
		t.Fatal("unrelated error must get no hint")
	}
}
