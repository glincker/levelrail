package truenas

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/coder/websocket"

	"github.com/glincker/levelrail/internal/tlspin"
)

func TestSessionPinsCertificateAndDropsDismissedAlerts(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = ws.CloseNow() }()
		results := map[string]string{
			"auth.login_with_api_key": `true`, "pool.query": `[{"name":"tank","healthy":true}]`,
			"pool.dataset.query": `[]`, "disk.query": `[]`,
			"alert.list": `[{"level":"WARNING","formatted":"a"},{"level":"INFO","formatted":"b","dismissed":true}]`,
		}
		for {
			_, raw, err := ws.Read(r.Context())
			if err != nil {
				return
			}
			var req struct {
				ID     int    `json:"id"`
				Method string `json:"method"`
			}
			if json.Unmarshal(raw, &req) != nil {
				return
			}
			res, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": json.RawMessage(results[req.Method])})
			if err != nil || ws.Write(r.Context(), websocket.MessageText, res) != nil {
				return
			}
		}
	}))
	defer srv.Close()
	cfg := Config{Host: strings.TrimPrefix(srv.URL, "https://"), APIKey: "k"}
	var untrusted *tlspin.UntrustedError
	if _, err := Dial(context.Background(), cfg); !errors.As(err, &untrusted) {
		t.Fatalf("want an untrusted certificate, got %v", err)
	}
	cfg.Fingerprint = untrusted.Fingerprint
	s, err := Dial(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.Overview(context.Background())
	if err != nil || len(got.Pools) != 1 || len(got.Alerts) != 1 {
		t.Fatalf("overview = %+v, err = %v", got, err)
	}
	if CheckShare("tank", ProtocolNFS) == nil || CheckShare("tank/../x", ProtocolNFS) == nil {
		t.Fatal("bad dataset names must be refused")
	}
}

func TestDialDoesNotFollowRedirects(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer other.Close()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusFound)
	}))
	defer srv.Close()
	cfg := Config{Host: strings.TrimPrefix(srv.URL, "https://"), APIKey: "k"}
	var untrusted *tlspin.UntrustedError
	if _, err := Dial(context.Background(), cfg); !errors.As(err, &untrusted) {
		t.Fatalf("want an untrusted certificate, got %v", err)
	}
	cfg.Fingerprint = untrusted.Fingerprint
	if _, err := Dial(context.Background(), cfg); err == nil || hits.Load() != 0 {
		t.Fatalf("err = %v, hits = %d", err, hits.Load())
	}
}
