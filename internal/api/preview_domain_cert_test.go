package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// A wildcard certificate inside previews.domain_cert_warn_days shows a warning on the status
// read and in the alert watch, and system status reports the one word an agent needs.
func TestPreviewDomainCertWarning(t *testing.T) {
	f := previewDomainFixture(t)
	ctx := context.Background()
	setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomain, `"preview.example.com"`)
	setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomainCertWarnDays, `10`)
	now := time.Now()
	seedCert(t, f.db, "*.preview.example.com", now.Add(-80*24*time.Hour), now.Add(5*24*time.Hour))

	rec := httptest.NewRecorder()
	f.rt.handlePreviewDomainStatus(rec, httptest.NewRequest(http.MethodGet, "/api/v1/settings/previews/domain/status", nil))
	var st previewDomainStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if st.Warning == "" || st.CertificateDaysLeft == nil || *st.CertificateDaysLeft != 4 && *st.CertificateDaysLeft != 5 {
		t.Fatalf("want a warning with days left near 5, got %+v", st)
	}

	w := f.rt.PreviewWildcardWatch(ctx)
	if w.Host != "*.preview.example.com" || w.Window != 10*24*time.Hour {
		t.Fatalf("watch = %+v", w)
	}

	rec = httptest.NewRecorder()
	f.rt.handleSystemStatus(rec, httptest.NewRequest(http.MethodGet, "/api/v1/system/status", nil))
	var sys systemStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &sys); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if sys.PreviewsDomain != "preview.example.com" || sys.PreviewsStatus != "warn" {
		t.Fatalf("system status = %q %q", sys.PreviewsDomain, sys.PreviewsStatus)
	}
}
