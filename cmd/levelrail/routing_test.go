package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	ingressdriver "github.com/glincker/levelrail/internal/ingress"
)

func TestComposeMux_HealthzReachesAPIHandlerNotSPAFallback(t *testing.T) {
	apiHit := false
	apiHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiHit = true
		if r.URL.Path != "/healthz" {
			t.Errorf("apiHandler saw path %q, want /healthz unchanged", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	webHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<html>spa shell</html>"))
	})

	mux := composeMux(apiHandler, nil, webHandler)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	mux.ServeHTTP(rec, req)

	if !apiHit {
		t.Fatal("GET /healthz did not reach apiHandler, want it exact-matched ahead of the \"/\" SPA fallback")
	}
	if body := rec.Body.String(); body != `{"status":"ok"}` {
		t.Errorf("body = %q, want the API handler's JSON, not the SPA shell", body)
	}
}

func TestComposeMux_APIPrefixReachesAPIHandlerWithFullPath(t *testing.T) {
	var gotPath string
	apiHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	})
	webHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	mux := composeMux(apiHandler, nil, webHandler)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/brand", nil)
	mux.ServeHTTP(rec, req)

	if gotPath != "/api/v1/brand" {
		t.Errorf("apiHandler saw path %q, want the full original path unchanged", gotPath)
	}
}

func TestComposeMux_UnmatchedPathFallsBackToWebHandler(t *testing.T) {
	apiHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("api"))
	})
	webHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("spa"))
	})

	mux := composeMux(apiHandler, nil, webHandler)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/apps/my-app", nil)
	mux.ServeHTTP(rec, req)

	if got := rec.Body.String(); got != "spa" {
		t.Errorf("body = %q, want the SPA fallback to serve an unmatched client-side route", got)
	}
}

func TestComposeMux_NilWebhookHandler_NoWebhookRoute(t *testing.T) {
	apiHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	webHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("spa"))
	})

	mux := composeMux(apiHandler, nil, webHandler)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/webhook", nil)
	mux.ServeHTTP(rec, req)

	if got := rec.Body.String(); got != "spa" {
		t.Errorf("POST /webhook body = %q, want the SPA fallback since no webhookHandler was configured", got)
	}
}

func TestComposeMux_WebhookHandlerConfigured_ReceivesPost(t *testing.T) {
	webhookHit := false
	webhookHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		webhookHit = true
		w.WriteHeader(http.StatusOK)
	})
	apiHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	webHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

	mux := composeMux(apiHandler, webhookHandler, webHandler)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/webhook", nil)
	mux.ServeHTTP(rec, req)

	if !webhookHit {
		t.Error("POST /webhook did not reach webhookHandler")
	}
}

func TestComposeMux_RemoteMCPAndOAuthReachAPIHandler(t *testing.T) {
	var hit string
	apiHandler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { hit = r.URL.Path })
	webHandler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	mux := composeMux(apiHandler, nil, webHandler)
	for path, want := range map[string]bool{
		"/mcp": true, "/oauth/authorize": true, "/oauth/token": true,
		"/.well-known/oauth-protected-resource":     true,
		"/.well-known/oauth-protected-resource/mcp": true,
		"/.well-known/oauth-authorization-server":   true,
		"/oauth/consent": false, "/oauth/complete": false,
	} {
		hit = ""
		mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, path, nil))
		if (hit == path) != want {
			t.Errorf("%s reached the API = %v, want %v", path, hit == path, want)
		}
	}
}

func TestComposeMux_RootAPIPathsReachAPIHandler(t *testing.T) {
	for _, path := range []string{"/metrics", "/.well-known/jwks.json", ingressdriver.DiagnosticPath} {
		t.Run(path, func(t *testing.T) {
			var got string
			apiHandler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = r.URL.Path
			})
			webHandler := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
				t.Errorf("%s fell through to the SPA fallback", path)
			})
			composeMux(apiHandler, nil, webHandler).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
			if got != path {
				t.Errorf("apiHandler saw %q, want %q", got, path)
			}
		})
	}
}

// The ingress hop must reach the trusted handler, not the SPA index.
func TestComposeMux_DiagnosticEndToEnd(t *testing.T) {
	lookup := func(context.Context, string) ingressdriver.HostInfo {
		return ingressdriver.HostInfo{State: ingressdriver.StateBuilding}
	}
	api := ingressdriver.TrustedDiagnosticHandler("tok",
		ingressdriver.DiagnosticHandler(lookup, func(context.Context) bool { return true }, "B", "https://d"), "B", "https://d")
	web := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("SPA-INDEX")) })
	mux := composeMux(api, nil, web)

	req := httptest.NewRequest(http.MethodGet, ingressdriver.DiagnosticPath, nil)
	req.Header.Set("Accept", "text/html")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "SPA-INDEX") {
		t.Fatalf("tokenless request: %d %q", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, ingressdriver.DiagnosticPath, nil)
	req.Header.Set("Accept", "text/html")
	req.Header.Set(ingressdriver.DiagnosticTokenHeader, "tok")
	req.Header.Set(ingressdriver.DiagnosticHostHeader, "app.example.com")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "still building") {
		t.Fatalf("tokened request: %d %q", rec.Code, rec.Body.String())
	}
}

func TestComposeMux_ShareLinkReachesAPIHandler(t *testing.T) {
	var gotPath string
	apiHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	})
	webHandler := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		t.Error("share link fell through to the SPA")
	})
	mux := composeMux(apiHandler, nil, webHandler)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		gotPath = ""
		mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, "/s/abc", nil))
		if gotPath != "/s/abc" {
			t.Errorf("%s /s/abc reached the API with path %q", method, gotPath)
		}
	}
}

func TestComposeMux_ShareLinkBrowserGetsPageNotAPI(t *testing.T) {
	apiHits, webHits := 0, 0
	apiHandler := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) { apiHits++ })
	webHandler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		webHits++
		if r.Header.Get("Cookie") != "" {
			t.Error("share page received the session cookie")
		}
	})
	mux := composeMux(apiHandler, nil, webHandler)
	req := httptest.NewRequest(http.MethodGet, "/s/abc", nil)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	req.Header.Set("Cookie", "session=x")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if webHits != 1 || apiHits != 0 {
		t.Fatalf("browser GET: web=%d api=%d", webHits, apiHits)
	}
	if rec.Header().Get("X-Robots-Tag") == "" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("missing noindex or no-store: %v", rec.Header())
	}
	for _, h := range []struct{ method, accept string }{{http.MethodGet, "application/json"}, {http.MethodGet, ""}, {http.MethodPost, "text/html"}} {
		req := httptest.NewRequest(h.method, "/s/abc", nil)
		req.Header.Set("Accept", h.accept)
		mux.ServeHTTP(httptest.NewRecorder(), req)
	}
	if apiHits != 3 || webHits != 1 {
		t.Fatalf("api paths: web=%d api=%d", webHits, apiHits)
	}
}
