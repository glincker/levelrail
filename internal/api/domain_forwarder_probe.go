package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

const (
	forwarderTestTimeout     = 5 * time.Second
	auditActionForwarderTest = "domain_forwarder.test"
)

// forwarderTestLimiters keeps one limiter per router so the capacity can follow the live setting.
var forwarderTestLimiters sync.Map

func (rt *Router) forwarderTestLimiter() *apiRateLimiter {
	// ref: 094c705d64f7
	if l, ok := forwarderTestLimiters.Load(rt); ok {
		return l.(*apiRateLimiter)
	}
	l := newAPIRateLimiter(runtimesettings.ClampLimit(runtimesettings.KeyIngressForwarderTestsPerMin, 0))
	l.source = func() int {
		if rt.runtimeSettings == nil {
			return 0
		}
		return rt.runtimeSettings.Limit(context.Background(), runtimesettings.KeyIngressForwarderTestsPerMin)
	}
	actual, _ := forwarderTestLimiters.LoadOrStore(rt, l)
	return actual.(*apiRateLimiter)
}

// handleTestDomainForwarder handles POST .../domains/{domain}/forwarders/test:
// one request to an external rule's target, before the rule is saved.
func (rt *Router) handleTestDomainForwarder(w http.ResponseWriter, r *http.Request) {
	domain, ok := rt.requireOwnedDomain(w, r)
	if !ok {
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPolicyBody))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	var rule trafficpolicy.Forwarder
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rule); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid forwarder rule: %v", err))
		return
	}
	if rule.Action != trafficpolicy.ActionURL {
		writeError(w, http.StatusBadRequest, "only a rule that forwards to an external URL can be tested")
		return
	}
	pctx, err := rt.policyContext(r.Context(), domain)
	if err != nil {
		rt.internalError(w, "api: test forwarder failed", err, slog.String("domain", domain))
		return
	}
	set := trafficpolicy.Forwarders{Rules: []trafficpolicy.Forwarder{rule}}
	if err := set.Validate(rt.domainPolicy.limits(), pctx); err != nil {
		writePolicyError(w, err)
		return
	}
	auditForwarderTest(w, domain, set.Rules[0].URL)
	caller, ok := rt.probeCaller(w, r)
	if !ok {
		return
	}
	if allowed, retry := rt.forwarderTestLimiter().allow(caller); !allowed {
		writeRateLimited(w, retry)
		return
	}
	writeJSON(w, http.StatusOK, ingress.ProbeForwarder(r.Context(), ingress.ForwardProbe{
		Forwarder: set.Rules[0], Domain: domain,
		Guard:    rt.forwarderGuard(r.Context()),
		Resolver: rt.domainPolicy.dns(),
		Timeout:  forwarderTestTimeout,
		Logger:   rt.logger,
	}))
}

// auditForwarderTest names the audit row and records where the request goes,
// host and port only because a path can carry a secret.
func auditForwarderTest(w http.ResponseWriter, domain, rawURL string) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return
	}
	if sr, ok := w.(*statusRecorder); ok {
		sr.auditAction = auditActionForwarderTest
	}
	setAuditDetail(w, map[string]string{"domain": domain, "target": net.JoinHostPort(u.Hostname(), trafficpolicy.TargetPort(u))})
}
