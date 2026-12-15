package api

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEndpointCatalogUsesBase(t *testing.T) {
	req := httptest.NewRequest("GET", "http://lr.example:8080/api/v1/system/endpoints", nil)
	rows := endpointCatalog(requestBase(req))
	if len(rows) == 0 {
		t.Fatal("empty catalog")
	}
	for _, e := range rows {
		if !strings.HasPrefix(e.URL, "http://lr.example:8080/") || !strings.HasSuffix(e.URL, e.Path) {
			t.Errorf("bad url %+v", e)
		}
	}
}
