package api

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// previewCertHealth is what the status read and the alert share about the wildcard certificate.
type previewCertHealth struct {
	// State is ok, failing or unknown, the same words previewDomainCertState uses.
	State string
	// Warn is true when the certificate is inside previews.domain_cert_warn_days of expiry.
	Warn     bool
	HasCert  bool
	NotAfter time.Time
	DaysLeft int
	WarnDays int
	WildHost string
}

func (rt *Router) previewWarnWindow(ctx context.Context) (int, time.Duration) {
	days := 14
	if rt.runtimeSettings != nil {
		days = rt.runtimeSettings.Int(ctx, runtimesettings.KeyPreviewsDomainCertWarnDays)
	}
	return days, time.Duration(days) * 24 * time.Hour
}

func (rt *Router) previewCertHealth(ctx context.Context, domain string) previewCertHealth {
	days, window := rt.previewWarnWindow(ctx)
	now := time.Now()
	h := previewCertHealth{State: rt.previewDomainCertState(ctx, domain), WarnDays: days, WildHost: "*." + domain}
	if rt.certs == nil {
		return h
	}
	infos, err := alerting.ListCertificates(ctx, rt.certs, window, now, rt.logger)
	if err != nil {
		return h
	}
	for _, info := range infos {
		if strings.EqualFold(info.Domain, h.WildHost) {
			h.HasCert, h.NotAfter = true, info.NotAfter
			h.DaysLeft = int(info.NotAfter.Sub(now).Hours() / 24)
			h.Warn = alerting.CertExpiryStatus(info.NotAfter, now, window) != "healthy"
			break
		}
	}
	return h
}

// warning is the one-line text shown beside the status, empty when nothing needs attention.
func (h previewCertHealth) warning() string {
	switch {
	case h.State == "failing":
		return "the wildcard certificate has a problem: check the domain issues and the DNS credential"
	case h.Warn && h.DaysLeft < 0:
		return "the wildcard certificate has expired"
	case h.Warn:
		return fmt.Sprintf("the wildcard certificate expires in %d days, inside the %d day warning window", h.DaysLeft, h.WarnDays)
	}
	return ""
}

// previewOverall folds the record, certificate and warning into ok, warn or failing for agents.
func (h previewCertHealth) overall() string {
	switch {
	case h.State == "failing":
		return "failing"
	case h.Warn:
		return "warn"
	}
	return "ok"
}

// PreviewWildcardWatch feeds the cert_expiry alert: the wildcard subject, its lead time and whether issuance is failing.
func (rt *Router) PreviewWildcardWatch(ctx context.Context) alerting.PreviewWildcardWatch {
	domain := rt.previewDomainSetting(ctx)
	if domain == "" {
		return alerting.PreviewWildcardWatch{}
	}
	_, window := rt.previewWarnWindow(ctx)
	return alerting.PreviewWildcardWatch{
		Host: "*." + domain, Window: window,
		Failing: rt.previewDomainCertState(ctx, domain) == "failing",
	}
}
