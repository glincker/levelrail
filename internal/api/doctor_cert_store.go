package api

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/diskfree"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// certWriteFailures is a seam so tests do not share the process-wide tracker.
var certWriteFailures = func() []ingress.CertWriteFailure { return ingress.DefaultCertWriteHealth().Failures() }

// doctorCheckCertStore reports why certificates may stop renewing: a failed write, low free
// space on the store disk, or an expiring certificate whose newest write failed.
func (rt *Router) doctorCheckCertStore(ctx context.Context) doctorCheckResource {
	const code, name = "cert_store", "Certificate storage"
	failures := certWriteFailures()
	byDomain := make(map[string]ingress.CertWriteFailure, len(failures))
	var parts []string
	for _, f := range failures {
		byDomain[f.Domain] = f
		parts = append(parts, fmt.Sprintf("%s (%s)", f.Domain, strings.ReplaceAll(f.Class, "_", " ")))
	}

	var expiring []string
	if rt.certs != nil && len(failures) > 0 {
		days := 30
		if rt.runtimeSettings != nil {
			days = rt.runtimeSettings.Limit(ctx, runtimesettings.KeyDashboardCertWindowDays)
		}
		now := time.Now()
		infos, err := alerting.ListCertificates(ctx, rt.certs, rt.certExpiryWarningWindow, now, rt.logger)
		if err == nil {
			for _, info := range infos {
				if _, bad := byDomain[info.Domain]; bad && info.NotAfter.Before(now.AddDate(0, 0, days)) {
					expiring = append(expiring, info.Domain)
				}
			}
		}
	}

	lowSpace := ""
	if rt.dataDir != "" {
		minMB := 200
		if rt.runtimeSettings != nil {
			minMB = rt.runtimeSettings.Int(ctx, runtimesettings.KeyDoctorCertStoreMinFreeMB)
		}
		if st, err := diskfree.Stat(rt.dataDir); err == nil && minMB > 0 && st.Free>>20 < int64(minMB) {
			lowSpace = fmt.Sprintf("only %d MiB free where certificates are stored, under the %d MiB threshold", st.Free>>20, minMB)
		}
	}

	if len(failures) == 0 && lowSpace == "" {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "No certificate write has failed and the store has room."}
	}
	msg := make([]string, 0, 3)
	if len(parts) > 0 {
		msg = append(msg, "The last certificate write failed for "+strings.Join(parts, ", "))
	}
	if len(expiring) > 0 {
		msg = append(msg, "these expire inside the warning window: "+strings.Join(expiring, ", "))
	}
	if lowSpace != "" {
		msg = append(msg, lowSpace)
	}
	status := doctorStatusWarn
	if len(expiring) > 0 {
		status = doctorStatusFail
	}
	return doctorCheckResource{
		Code: code, Name: name, Status: status,
		Message:  strings.Join(msg, "; ") + ".",
		Fix:      "Free disk space on the data volume, then renew the certificate from Certificates or restart the control plane.",
		DocsPath: "/troubleshooting",
	}
}
