package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/diskhistory"
)

func TestPrintDaysBought(t *testing.T) {
	until := 40.0
	h := apiclient.DiskHistory{
		Samples:  []diskhistory.Sample{{FreeBytes: 20480}},
		Forecast: apiclient.DiskForecast{DaysUntilFull: &until, BasisDays: 8},
	}
	var out bytes.Buffer
	printDaysBought(&out, h, 2048)
	if got := out.String(); got != "at the current growth this buys about 4 more days\n" {
		t.Fatalf("out = %q", got)
	}
	out.Reset()
	h.Forecast.BasisDays = 3
	printDaysBought(&out, h, 2048)
	if out.Len() != 0 {
		t.Fatalf("short history must print nothing, got %q", out.String())
	}
}

func TestJanitorStatusAutoReclaimInactive(t *testing.T) {
	st := apiclient.JanitorStatus{AutoReclaimInactive: "cleanup policy is off"}
	var out bytes.Buffer
	printJanitorStatus(&out, "levelrail", st)
	for _, want := range []string{"warning: cleanup policy is off", "next: levelrail janitor policy --enabled=true"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in %q", want, out.String())
		}
	}
	raw, err := json.Marshal(st)
	if err != nil || !strings.Contains(string(raw), `"auto_reclaim_inactive":"cleanup policy is off"`) {
		t.Fatalf("json = %s, err = %v", raw, err)
	}
}

func TestJanitorKeepListsRoundTrip(t *testing.T) {
	var got apiclient.JanitorPolicyPatch
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"keep_images":[],"keep_volumes":["media-*"]}`))
	}))
	defer srv.Close()
	var out, errOut bytes.Buffer
	code := runJanitor("levelrail", []string{"policy", "--keep-volume", "media-*", "--keep-image", "", "--api-url", srv.URL, "--token", "t"}, &out, &errOut, func(string) (string, bool) { return "", false })
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if got.KeepVolumes == nil || len(*got.KeepVolumes) != 1 || got.KeepImages == nil || len(*got.KeepImages) != 0 {
		t.Fatalf("patch = %+v, want one volume pattern and a cleared image list", got)
	}
	if !strings.Contains(out.String(), "keep-volumes: media-*") {
		t.Errorf("output = %q", out.String())
	}
}
