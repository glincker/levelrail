package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/dohub"
	"github.com/glincker/levelrail/internal/hetznerhub"
	"github.com/glincker/levelrail/internal/hubs"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// failingSecrets refuses to store one value, so a rotation to it fails after the check.
type failingSecrets struct {
	hetznerMemSecrets
	failValue string
}

func (f *failingSecrets) SetValue(ctx context.Context, s, k, v string) error {
	if v == f.failValue {
		return errors.New("store unavailable")
	}
	return f.hetznerMemSecrets.SetValue(ctx, s, k, v)
}

func hubListBody(key string) []byte {
	body, _ := json.Marshal(map[string]any{key: []any{}, "meta": map[string]any{"pagination": map[string]any{"page": 1, "next_page": nil}, "total": 0}})
	return body
}

type rotateHub struct {
	name, path, slot string
	wide, narrow     string
	lostKind         string
	wire             func(rt *Router, mem hubs.TokenSlots, base string)
	readPath         func(r *http.Request) string
}

func TestHubRotateKeepsOldTokenOnFailureAndGuardsNarrower(t *testing.T) {
	hubsUnderTest := []rotateHub{
		{
			name: "hetzner", path: "/api/v1/hetzner", slot: hetznerhub.SecretService + "/" + hetznerhub.SecretKey,
			wide: "hz-wide-token", narrow: "hz-narrow-token", lostKind: "volumes",
			wire: func(rt *Router, mem hubs.TokenSlots, base string) { rt.hetznerHub = hetznerhub.New(mem).WithBase(base) },
			readPath: func(r *http.Request) string {
				return strings.TrimPrefix(r.URL.Path, "/")
			},
		},
		{
			name: "digitalocean", path: "/api/v1/digitalocean", slot: dohub.SecretService + "/" + dohub.SecretKey,
			wide: "dop_v1_wide", narrow: "dop_v1_narrow", lostKind: "volumes",
			wire: func(rt *Router, mem hubs.TokenSlots, base string) {
				rt.digitalOceanHub = dohub.New(mem, secrets.ErrValueNotFound).WithBase(base)
			},
			readPath: func(r *http.Request) string {
				return strings.TrimPrefix(strings.ReplaceAll(r.URL.Path, "/v2/kubernetes/clusters", "/v2/kubernetes_clusters"), "/v2/")
			},
		},
	}
	for _, h := range hubsUnderTest {
		t.Run(h.name, func(t *testing.T) {
			fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				auth := r.Header.Get("Authorization")
				if auth != "Bearer "+h.wide && auth != "Bearer "+h.narrow {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				key := h.readPath(r)
				if auth == "Bearer "+h.narrow && key == h.lostKind {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				if key == "account" {
					_, _ = w.Write([]byte(`{"account":{"status":"active"}}`))
					return
				}
				_, _ = w.Write(hubListBody(key))
			}))
			defer fake.Close()

			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			mem := &failingSecrets{hetznerMemSecrets: hetznerMemSecrets{}, failValue: h.narrow}
			h.wire(rt, mem, fake.URL)
			put := func(body string) *httptest.ResponseRecorder {
				return doPolicy(t, rt, cookie, http.MethodPut, h.path, body)
			}

			if rec := put(`{"token":"` + h.wide + `"}`); rec.Code != http.StatusOK {
				t.Fatalf("connect %d: %s", rec.Code, rec.Body)
			}

			// (a) a rejected token and a failed store both leave the old token working.
			if rec := put(`{"token":"bad-token-value"}`); rec.Code < 400 || rec.Code >= 500 || mem.hetznerMemSecrets[h.slot] != h.wide {
				t.Fatalf("invalid token %d stored %q", rec.Code, mem.hetznerMemSecrets[h.slot])
			}
			if rec := put(`{"token":"` + h.narrow + `","allow_narrower":true}`); rec.Code < 400 || mem.hetznerMemSecrets[h.slot] != h.wide {
				t.Fatalf("failed store %d stored %q", rec.Code, mem.hetznerMemSecrets[h.slot])
			}
			if rec := doPolicy(t, rt, cookie, http.MethodPost, h.path+"/recheck", ""); rec.Code != http.StatusOK {
				t.Fatalf("old token stopped working %d: %s", rec.Code, rec.Body)
			}

			// (b) a narrower token answers 409 with the lost right and stores nothing.
			mem.failValue = ""
			rec := put(`{"token":"` + h.narrow + `"}`)
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"token_narrower"`) ||
				!strings.Contains(rec.Body.String(), h.lostKind) || strings.Contains(rec.Body.String(), h.narrow) ||
				mem.hetznerMemSecrets[h.slot] != h.wide {
				t.Fatalf("narrower %d: %s stored %q", rec.Code, rec.Body, mem.hetznerMemSecrets[h.slot])
			}

			// (c) allow_narrower stores it.
			if rec = put(`{"token":"` + h.narrow + `","allow_narrower":true}`); rec.Code != http.StatusOK || mem.hetznerMemSecrets[h.slot] != h.narrow {
				t.Fatalf("allowed %d: %s", rec.Code, rec.Body)
			}

			// (d) the rotation is audited and no token value reaches the detail.
			entries, err := rt.auditLog.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
			if err != nil {
				t.Fatal(err)
			}
			rows := 0
			for _, e := range entries {
				if e.Action != h.name+".token.rotate" {
					continue
				}
				rows++
				for _, tok := range []string{h.wide, h.narrow} {
					if strings.Contains(e.Detail, tok) {
						t.Fatalf("token in audit detail: %s", e.Detail)
					}
				}
			}
			if rows == 0 {
				t.Fatal("no rotate audit row")
			}
		})
	}
}
