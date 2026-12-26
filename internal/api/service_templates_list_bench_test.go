package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/catalog"
)

func BenchmarkListServiceTemplates(b *testing.B) {
	rt, _ := newTestRouter(b)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/service-templates", nil)
	var size int
	b.ReportAllocs()
	for b.Loop() {
		rec := httptest.NewRecorder()
		rt.handleListServiceTemplates(rec, req)
		size = rec.Body.Len()
	}
	b.ReportMetric(float64(size)/1024, "response-KB")
	b.ReportMetric(float64(len(availableTemplates())), "templates")
}

// uncachedTemplateList is the golden: every field computed fresh per template.
// It is derived, not a committed file, so a new template does not stale it.
func uncachedTemplateList(t *testing.T, rt *Router, req *http.Request) string {
	t.Helper()
	filter, bad := parseTemplateFilter(req)
	if bad != "" {
		t.Fatal(bad)
	}
	now, window := time.Now(), rt.proofWindow(req.Context())
	out := []serviceTemplateListItem{}
	for _, tpl := range availableTemplates() {
		facts := factsFor(tpl)
		if !filter.keep(facts) || !filter.keepTag(tpl.Tags()) {
			continue
		}
		needsDB, hasVol := templateResourceHints(tpl.Compose)
		proof := catalog.ProofFor(tpl, now, window)
		provenOn := ""
		if proof.Status == catalog.ProofProven {
			provenOn = proof.PassedAt
		}
		out = append(out, serviceTemplateListItem{
			ID: tpl.ID, Name: tpl.Name, Slogan: tpl.Slogan, Description: tpl.Description,
			Category: tpl.Category, Tags: tpl.Tags(), DocumentationURL: tpl.DocumentationURL,
			RecommendedMemoryBytes: tpl.RecommendedMemoryBytes, RequiresGPU: tpl.RequiresGPU,
			RequiresConfiguration: composeNeedsConfiguration(tpl.Compose),
			Icon:                  manifestIcon(tpl.Manifest), Installable: tpl.Manifest != nil,
			NeedsDatabase: needsDB, HasVolume: hasVol, Verified: catalog.IsVerified(tpl.ID),
			ProvenOn: provenOn, ProofStatus: proof.Status, PassedAt: proof.PassedAt,
			ProofAgeDays: proof.AgeDays, ImageBytes: proof.ImageBytes, FailReason: proof.FailReason,
			templateFacts: facts,
		})
	}
	rec := httptest.NewRecorder()
	writeJSON(rec, http.StatusOK, out)
	return rec.Body.String()
}

func TestListServiceTemplatesMatchesUncachedJSON(t *testing.T) {
	rt, _ := newTestRouter(t)
	check := func(query string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/service-templates"+query, nil)
		rec := httptest.NewRecorder()
		rt.handleListServiceTemplates(rec, req)
		if rec.Body.String() != uncachedTemplateList(t, rt, req) {
			t.Errorf("list JSON for %q differs from the uncached build", query)
		}
	}
	for _, q := range []string{"", "?verified=true", "?arch=arm64&include_deprecated=false", "?needs_domain=false", ""} {
		check(q)
	}

	// A swapped catalog must not be answered from the previous snapshot.
	cur := catalog.Templates()
	catalog.SetTemplatesForTest(t, cur[:len(cur)/2:len(cur)/2])
	check("")
}
