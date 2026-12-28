package landns

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMikrotikRemovesOnlyTheExactEntry(t *testing.T) {
	var deleted []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deleted = append(deleted, r.URL.Path)
			return
		}
		_, _ = fmt.Fprint(w, `[{".id":"*1","name":"app.home.arpa","address":"10.0.0.9"},
			{".id":"*2","name":"app.home.arpa","address":"10.0.0.2"},{".id":"*3","regexp":"x"}]`)
	}))
	defer srv.Close()
	m := &mikrotik{t: &transport{base: srv.URL, http: srv.Client()}}
	got, err := m.list(context.Background(), "home.arpa")
	if err != nil || len(got) != 2 {
		t.Fatalf("list = %v, err = %v", got, err)
	}
	if err := m.remove(context.Background(), newEntry("app.home.arpa", "10.0.0.2")); err != nil {
		t.Fatal(err)
	}
	if len(deleted) != 1 || deleted[0] != "/rest/ip/dns/static/*2" {
		t.Fatalf("deleted = %v", deleted)
	}
}
