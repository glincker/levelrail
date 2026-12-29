package eventhook

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/dataexport"
)

func TestSendDoesNotFollowRedirect(t *testing.T) {
	t.Setenv(dataexport.AllowPrivateEnv, "true")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hook" {
			http.Redirect(w, r, "/login", http.StatusFound)
		}
	}))
	defer srv.Close()

	svc, _ := newTestService(t, nil)
	ctx := context.Background()
	hook, _, err := svc.Create(ctx, Input{Name: "siem", URL: srv.URL + "/hook", Enabled: true, Events: []string{"apps.*"}})
	if err != nil {
		t.Fatal(err)
	}
	status, err := svc.send(ctx, hook, "evt-1", "apps.deploy", []byte("{}"))
	if err != nil || status != http.StatusFound {
		t.Fatalf("status = %d, err = %v", status, err)
	}
}
