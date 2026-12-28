package redfish

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/tlspin"
)

func TestPowerUsesAnAllowedResetType(t *testing.T) {
	var sent string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redfish/v1/Systems":
			_, _ = fmt.Fprint(w, `{"Members":[{"@odata.id":"/redfish/v1/Systems/1"}]}`)
		case "/redfish/v1/Systems/1":
			_, _ = fmt.Fprint(w, `{"PowerState":"On","Actions":{"#ComputerSystem.Reset":{"target":"/redfish/v1/Systems/1/reset","ResetType@Redfish.AllowableValues":["On","ForceRestart"]}}}`)
		case "/redfish/v1/Systems/1/reset":
			b, _ := io.ReadAll(r.Body)
			sent = string(b)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	cfg := Config{URL: srv.URL, Username: "u", Password: "p"}
	var untrusted *tlspin.UntrustedError
	if err := New(cfg, 5*time.Second).Power(context.Background(), ActionCycle); !errors.As(err, &untrusted) {
		t.Fatalf("want an untrusted certificate, got %v", err)
	}
	cfg.Fingerprint = untrusted.Fingerprint
	if err := New(cfg, 5*time.Second).Power(context.Background(), ActionCycle); err != nil || !strings.Contains(sent, "ForceRestart") {
		t.Fatalf("sent = %q, err = %v", sent, err)
	}
}
