package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/buildrunners"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

type fakeElasticDemand []buildrunners.Demand

func (f fakeElasticDemand) ElasticDemands(context.Context) []buildrunners.Demand { return f }

func TestElasticPreviewEmptyIsListShaped(t *testing.T) {
	rt := &Router{}
	rec := httptest.NewRecorder()
	rt.handleElasticRunnersPreview(rec, httptest.NewRequest(http.MethodGet, "/api/v1/builds/runners/elastic/preview", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"demands", "runners", "provisions", "destroys", "refusals"} {
		if string(got[k]) != "[]" {
			t.Errorf("%s = %s, want []", k, got[k])
		}
	}
	if string(got["enabled"]) != "false" {
		t.Errorf("enabled = %s", got["enabled"])
	}
}

func TestElasticPreviewRefusesWithoutCaps(t *testing.T) {
	rt := &Router{}
	rt.SetElasticRunnerSources(fakeElasticDemand{{App: "web", Arch: "linux/arm64", Kind: buildrunners.KindPlatform}}, nil)
	rec := httptest.NewRecorder()
	rt.handleElasticRunnersPreview(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	var got elasticPreviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Provisions) != 0 || len(got.Refusals) != 1 || got.Refusals[0].Code != buildrunners.CodeNoAccount {
		t.Fatalf("got %+v", got)
	}
}

func TestElasticSettingsDefaultsFailClosed(t *testing.T) {
	want := map[string]string{
		KeyElasticRunnersEnabled: "false", KeyElasticRunnersDryRun: "true", KeyElasticRunnersMax: "1",
		KeyElasticRunnersMaxUSD: "0", KeyElasticRunnersRegions: "", KeyElasticRunnersSizes: "",
	}
	for _, d := range runtimesettings.Definitions() {
		if w, ok := want[d.Key]; ok {
			if d.Default != w {
				t.Errorf("%s default %q, want %q", d.Key, d.Default, w)
			}
			delete(want, d.Key)
		}
	}
	if len(want) != 0 {
		t.Errorf("not registered: %v", want)
	}
}
