package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// perAppAutoUpdates reads one row per app, which is what the images class did before the batch read.
type perAppAutoUpdates struct {
	ImageAutoUpdateStore
	names []string
}

func (p perAppAutoUpdates) ListImageAutoUpdates(ctx context.Context) (map[string]store.ImageAutoUpdate, error) {
	out := make(map[string]store.ImageAutoUpdate, len(p.names))
	for _, name := range p.names {
		u, err := p.GetImageAutoUpdate(ctx, name)
		if err != nil {
			return nil, err
		}
		out[name] = u
	}
	return out, nil
}

// BenchmarkUpdateCenterImages500 builds the images class for 500 apps, per app and batched, and requires the same JSON.
func BenchmarkUpdateCenterImages500(b *testing.B) {
	ctx := context.Background()
	rt, db := newTestRouter(b)
	cookie, err := loginTestSessionSlow(rt, db)
	if err != nil {
		b.Fatal(err)
	}
	benchSeedApps(b, db, 500)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	names := make([]string, 500)
	for i := range names {
		names[i] = fmt.Sprintf("app-%05d", i)
		if i%2 != 0 {
			continue
		}
		result := imageUpdateUpToDate
		if i%20 == 0 {
			result = imageUpdateAvailable
		}
		if err := db.RecordImageAutoUpdateCheck(ctx, names[i], result, at); err != nil {
			b.Fatal(err)
		}
	}
	batched := rt.imageAutoUpdates
	perApp := perAppAutoUpdates{ImageAutoUpdateStore: batched, names: names}
	get := func(s ImageAutoUpdateStore) string {
		rt.imageAutoUpdates = s
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, benchAuthedRequest(cookie, http.MethodGet, "/api/v1/update-center", ""))
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	before, after := get(perApp), get(batched)
	if before != after {
		b.Fatalf("batched JSON differs:\n%.600s\n%.600s", before, after)
	}
	b.Logf("response bytes: %d", len(after))
	req := benchAuthedRequest(cookie, http.MethodGet, "/api/v1/update-center", "")
	for _, c := range []struct {
		name string
		s    ImageAutoUpdateStore
	}{{"per_app", perApp}, {"batched", batched}} {
		b.Run(c.name, func(b *testing.B) {
			rt.imageAutoUpdates = c.s
			for b.Loop() {
				class := newUpdateClass(updateClassImages, "/apps")
				// Each request gets the per request auth memo the middleware adds.
				r := req.WithContext(context.WithValue(req.Context(), authMemoKey{}, newAuthMemo(req)))
				if err := rt.updateCenterImages(r, &class); err != nil {
					b.Fatal(err)
				}
				if len(class.Items) != 25 || class.Unknown != 250 {
					b.Fatalf("items %d, unknown %d", len(class.Items), class.Unknown)
				}
			}
		})
	}
}
