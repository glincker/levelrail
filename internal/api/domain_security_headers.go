package api

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/domaindoctor"
)

const (
	envSecurityHeadersCacheTTL     = "APP_DOMAIN_SECURITY_HEADERS_CACHE_TTL"
	defaultSecurityHeadersCacheTTL = 10 * time.Second
)

var (
	// securityHeaderClient is shared, so repeated checks reuse one connection pool.
	securityHeaderClient  = sync.OnceValue(domaindoctor.NewSecurityHeaderClient)
	securityHeaderReports = &viewerCache{entries: map[string]viewerCacheEntry{}, gen: map[string]uint64{}}
)

// domainSecurityHeaderReport reads the domain at most once per TTL and never waits longer than one probe may take.
func domainSecurityHeaderReport(ctx context.Context, client *http.Client, domain string) domaindoctor.SecurityHeaderReport {
	// ref: 6159cc65f2bb
	ttl := envDuration(envSecurityHeadersCacheTTL, defaultSecurityHeadersCacheTTL)
	val, _, _, err := securityHeaderReports.do(ttl, domain, domain, func() (any, error) {
		probeCtx, cancel := context.WithTimeout(ctx, envDuration(envDomainDoctorProbeTimeout, defaultDomainDoctorProbe))
		defer cancel()
		// A caller that left says nothing about the domain, so its result is not kept.
		return domaindoctor.CheckSecurityHeaders(probeCtx, client, domain), ctx.Err()
	})
	rep, ok := val.(domaindoctor.SecurityHeaderReport)
	if err != nil || !ok {
		return domaindoctor.SecurityHeaderReport{Reason: domaindoctor.SecurityHeadersUnreachable}
	}
	return rep
}

type domainSecurityHeader struct {
	Name    string `json:"name"`
	Present bool   `json:"present"`
	// Command sets a missing header. It is a suggestion, nothing runs it.
	Command string `json:"command,omitempty"`
}

type domainSecurityHeadersResource struct {
	Domain  string                 `json:"domain"`
	URL     string                 `json:"url"`
	Checked bool                   `json:"checked"`
	Reason  string                 `json:"reason,omitempty"`
	Status  int                    `json:"status,omitempty"`
	Headers []domainSecurityHeader `json:"headers"`
}

// handleGetDomainSecurityHeaders does a read only HTTPS request to the domain and lists the
// recommended security headers it sends and lacks.
func (rt *Router) handleGetDomainSecurityHeaders(w http.ResponseWriter, r *http.Request) {
	domain, ok := rt.requireOwnedDomain(w, r)
	if !ok {
		return
	}
	rep := domainSecurityHeaderReport(r.Context(), securityHeaderClient(), domain)
	out := domainSecurityHeadersResource{Domain: domain, URL: "https://" + domain + "/", Checked: rep.Reason == "",
		Reason: rep.Reason, Status: rep.Status, Headers: []domainSecurityHeader{}}
	for _, h := range rep.Headers {
		item := domainSecurityHeader{Name: h.Name, Present: h.Present}
		if !h.Present {
			item.Command = fmt.Sprintf("%s domains headers add %s %s --side response --op set --name %s --value %q",
				rt.cliName(), r.PathValue("name"), domain, h.Name, h.Value)
		}
		out.Headers = append(out.Headers, item)
	}
	writeJSON(w, http.StatusOK, out)
}
