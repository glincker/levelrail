package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/hostdiag"
)

type fakeHostReader map[string]string

func (f fakeHostReader) ReadFile(name string) ([]byte, error) {
	if v, ok := f[name]; ok {
		return []byte(v), nil
	}
	return nil, errors.New("missing")
}

func TestDoctorHostReadinessRouteAndWarnings(t *testing.T) {
	prevR, prevOS := hostReadinessReader, hostReadinessGOOS
	hostReadinessReader = fakeHostReader{"/proc/sys/vm/max_map_count": "65530"}
	hostReadinessGOOS = "linux"
	t.Cleanup(func() { hostReadinessReader, hostReadinessGOOS = prevR, prevOS })

	rt := &Router{}
	rec := httptest.NewRecorder()
	rt.handleDoctorHostReadiness(rec, httptest.NewRequest(http.MethodGet, "/api/v1/doctor/host-readiness", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "sysctl -w vm.max_map_count=262144") {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}

	tpl := catalog.Template{Manifest: &catalog.Manifest{HostRequirements: []catalog.HostRequirement{{Check: hostdiag.CheckMaxMapCount, Min: 262144}}}}
	if w := hostRequirementWarnings(tpl); len(w) != 1 {
		t.Fatalf("warnings = %v", w)
	}
	hostReadinessGOOS = "darwin"
	if w := hostRequirementWarnings(tpl); len(w) != 0 {
		t.Fatalf("non linux must not warn: %v", w)
	}
}

func TestHostRequirementChecksMatchHostdiag(t *testing.T) {
	for _, tpl := range catalog.Templates() {
		if tpl.Manifest == nil {
			continue
		}
		for _, h := range tpl.Manifest.HostRequirements {
			if !hostdiag.ValidRequirementCheck(h.Check) {
				t.Errorf("%s: %s is not a hostdiag check", tpl.ID, h.Check)
			}
		}
	}
}

func TestHostReadinessSummaryAndInstallWarnings(t *testing.T) {
	prevR, prevOS := hostReadinessReader, hostReadinessGOOS
	hostReadinessReader = fakeHostReader{"/proc/sys/vm/max_map_count": "65530", "/proc/sys/fs/inotify/max_user_instances": "128"}
	hostReadinessGOOS = "linux"
	t.Cleanup(func() { hostReadinessReader, hostReadinessGOOS = prevR, prevOS })

	rt := &Router{}
	for _, c := range rt.doctorCheckHostReadiness(context.Background()) {
		if len(c.Name)+len(c.Message) > 70 {
			t.Errorf("row too long for 80 columns: %q %q", c.Name, c.Message)
		}
		if c.Code == "host_readiness:vm.max_map_count" && !strings.Contains(c.Fix, "99-zz-levelrail-vm.max_map_count.conf") {
			t.Errorf("fix %q is not a per-setting file", c.Fix)
		}
	}

	rtI, db := newTestRouterWithComposeSecrets(t)
	cookie := loginTestSession(t, rtI, db)
	var resp templateInstallResponse
	_ = json.Unmarshal(composeDo(t, rtI, cookie, http.MethodPost, "/api/v1/service-templates/opensearch/install", `{"name":"os-warn"}`, http.StatusOK), &resp)
	if len(resp.HostWarnings) != 1 || !strings.Contains(resp.HostWarnings[0], "vm.max_map_count") {
		t.Fatalf("host_warnings = %v", resp.HostWarnings)
	}
	hostReadinessReader = fakeHostReader{"/proc/sys/vm/max_map_count": "1048576"}
	resp = templateInstallResponse{}
	_ = json.Unmarshal(composeDo(t, rtI, cookie, http.MethodPost, "/api/v1/service-templates/opensearch/install", `{"name":"os-ok"}`, http.StatusOK), &resp)
	if len(resp.HostWarnings) != 0 {
		t.Fatalf("healthy host warned: %v", resp.HostWarnings)
	}
}
