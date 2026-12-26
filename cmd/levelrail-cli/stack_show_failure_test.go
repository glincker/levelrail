package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStackShow_SaysWhyTheLatestRevisionFailed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body := `{"name":"shop","latest_revision":7,"latest_status":"failed"}`
		switch {
		case strings.HasSuffix(r.URL.Path, "/revisions/7"):
			body = `{"number":7,"status":"failed","result":{"error":"lease lost","result":{"results":[{"kind":"App","name":"api","status":"failed","error":"no image"}]}}}`
		case strings.HasSuffix(r.URL.Path, "/revisions"):
			body = `{"stack":"shop","revisions":[{"number":7,"status":"failed"},{"number":6,"status":"partial"},{"number":5,"status":"applied"}]}`
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	code, out, errOut := runIaC([]string{"stack", "show", "shop", "--api-url", srv.URL}, nil)
	if code != exitOK {
		t.Fatalf("exit = %d\n%s%s", code, out, errOut)
	}
	for _, want := range []string{"lease lost", "App api: no image", "stack rollback shop 5"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}
