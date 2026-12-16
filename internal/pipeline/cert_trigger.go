package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const certContentType = "application/json; source=cert_renewed"

// CertRenewal is one certificate change. App and ProjectID name the app that
// owns the host, empty when there is none. It holds public data only.
type CertRenewal struct {
	Host           string    `json:"host"`
	Source         string    `json:"source"`
	OldFingerprint string    `json:"old_fingerprint,omitempty"`
	Fingerprint    string    `json:"fingerprint"`
	NotAfter       time.Time `json:"not_after"`
	Issuer         string    `json:"issuer,omitempty"`
	ChainPEM       string    `json:"chain_pem"`
	Test           bool      `json:"test,omitempty"`
	App            string    `json:"-"`
	ProjectID      string    `json:"-"`
}

// CertRenewalOf returns the renewal that started r.
func CertRenewalOf(r store.PipelineRun) (CertRenewal, bool) {
	var c CertRenewal
	if r.TriggerKind != TriggerCertRenewed || json.Unmarshal([]byte(r.TriggerPayload), &c) != nil || c.Host == "" {
		return CertRenewal{}, false
	}
	return c, true
}

// certEnv exposes the event as plain environment variables; nothing evaluates them.
func certEnv(env map[string]string, r store.PipelineRun) {
	c, ok := CertRenewalOf(r)
	if !ok {
		return
	}
	env["CERT_HOST"] = c.Host
	env["CERT_SOURCE"] = c.Source
	env["CERT_FINGERPRINT"] = c.Fingerprint
	env["CERT_OLD_FINGERPRINT"] = c.OldFingerprint
	env["CERT_NOT_AFTER"] = c.NotAfter.UTC().Format(time.RFC3339)
	env["CERT_ISSUER"] = c.Issuer
	env["CERT_CHAIN_PEM"] = c.ChainPEM
	env["CERT_TEST"] = strconv.FormatBool(c.Test)
}

// ownerSeesCert keeps a project or app pipeline to the hosts its own apps serve.
func ownerSeesCert(owner string, c CertRenewal) bool {
	scope, projectID := store.ParsePipelineOwner(owner)
	switch scope {
	case store.PipelineScopeInstance:
		return true
	case store.PipelineScopeProject:
		return c.App != "" && projectID != "" && projectID == c.ProjectID
	}
	return c.App != "" && owner == c.App
}

func (t *CertRenewedTrigger) accepts(host string) bool {
	if t == nil {
		return false
	}
	lower := make(StringList, len(t.Hosts))
	for i, h := range t.Hosts {
		lower[i] = strings.ToLower(h)
	}
	return globAny(lower, strings.ToLower(host))
}

// CertRenewed starts the enabled pipelines that listen for this host.
func (e *Engine) CertRenewed(ctx context.Context, c CertRenewal) {
	pipes, err := e.cfg.Store.ListPipelines(ctx, "")
	if err != nil {
		e.cfg.Logger.Warn("pipeline: list certificate pipelines failed", slog.String("host", c.Host), slog.String("error", err.Error()))
		return
	}
	payload, _ := json.Marshal(c)
	ev := Event{Kind: TriggerCertRenewed}
	for _, p := range pipes {
		if !p.Enabled || !ownerSeesCert(p.AppName, c) {
			continue
		}
		def, issues := Validate([]byte(p.YAML))
		if len(issues) > 0 || !def.On.CertRenewed.accepts(c.Host) {
			continue
		}
		started, err := e.Start(ctx, p, StartOptions{
			Trigger: TriggerCertRenewed, Actor: "cert:" + c.Host, Payload: payload, PayloadContentType: certContentType,
		})
		if err != nil {
			e.logTrigger(ctx, p.AppName, p.Name, ev, "", "", store.TriggerSkipped, err.Error(), "")
			e.cfg.Logger.Warn("pipeline: start certificate pipeline failed", slog.String("pipeline_id", p.ID), slog.String("error", err.Error()))
			continue
		}
		e.logTrigger(ctx, p.AppName, p.Name, ev, "", "", store.TriggerStarted, fmt.Sprintf("certificate renewed for %q", c.Host), started.ID)
	}
}
