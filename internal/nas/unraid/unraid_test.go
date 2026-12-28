package unraid

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/tlspin"
)

func TestReadListsProblems(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "k" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprint(w, `{"data":{"array":{"state":"STARTED","capacity":{"kilobytes":{"used":"1","total":"2"}},
			"parities":[{"name":"parity","status":"DISK_OK"}],"disks":[{"name":"disk1","status":"DISK_DSBL"}],
			"caches":[],"parityCheckStatus":{"status":"completed","errors":3}},"shares":[{"name":"media","free":5,"used":"6"}]}}`)
	}))
	defer srv.Close()
	cfg := Config{URL: srv.URL, APIKey: "k"}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	var untrusted *tlspin.UntrustedError
	if _, err := Read(context.Background(), cfg, 5*time.Second); !errors.As(err, &untrusted) {
		t.Fatalf("want an untrusted certificate, got %v", err)
	}
	cfg.Fingerprint = untrusted.Fingerprint
	got, err := Read(context.Background(), cfg, 5*time.Second)
	if err != nil || len(got.Problems) != 2 || len(got.Disks) != 2 || got.Shares[0].Used != "6" {
		t.Fatalf("status = %+v, err = %v", got, err)
	}
}
