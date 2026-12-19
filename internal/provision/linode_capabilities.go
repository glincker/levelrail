package provision

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

const linodeCapProbeTimeout = 8 * time.Second

// linodeNeeds names the token scope each capability needs.
const (
	linodeNeedsRead  = "a token with linodes:read_only (or read_write)"
	linodeNeedsWrite = "a token with linodes:read_write"
	linodeNeedsAcct  = "a token with account:read_only"
)

type linodeCapEntry struct {
	id, group, path, needs string
	usedBy                 []string
}

// linodeCapabilityTable lists what a Linode token can do. Reads are probed
// with GET only. Writes stay unknown unless the token's scope header proves them.
var linodeCapabilityTable = []linodeCapEntry{
	{"account.read", "account", "/profile", linodeNeedsAcct, []string{"account status"}},
	{"regions.read", "compute", "/regions?page_size=25", linodeNeedsRead, []string{"provision form"}},
	{"sizes.read", "compute", "/linode/types?page_size=25", linodeNeedsRead, []string{"provision form", "price guard"}},
	{"instances.read", "compute", "/linode/instances?page_size=25", linodeNeedsRead, []string{"provision status"}},
	{"instances.create", "compute", "", linodeNeedsWrite, []string{"provision server"}},
	{"instances.delete", "compute", "", linodeNeedsWrite, []string{"destroy server"}},
}

func linodeCapabilityScope(id string) (string, bool) {
	// ref: efc882170a67
	for _, e := range linodeCapabilityTable {
		if e.id == id {
			return e.needs, true
		}
	}
	return "", false
}

// linodeWriteScope reports whether an X-OAuth-Scopes value grants linode
// writes: "*" for a full token, or linodes:read_write / linodes:*.
func linodeWriteScope(scopes string) bool {
	for _, s := range strings.Fields(strings.ReplaceAll(scopes, ",", " ")) {
		if s == "*" || s == "linodes:read_write" || s == "linodes:*" {
			return true
		}
	}
	return false
}

// ProbeCapabilities runs one read-only GET per read capability, at most
// concurrency at once. A 401 or 403 is missing, a 2xx is granted, anything
// else stays unknown. Write capabilities are granted only when the token's
// own scope header says so.
func (l *Linode) ProbeCapabilities(ctx context.Context, concurrency int) ProviderCapabilities {
	if concurrency < 1 {
		concurrency = 1
	}
	now := time.Now().UTC()
	out := ProviderCapabilities{
		Provider: "linode", AccountID: "linode-default", Method: "probe",
		CheckedAt: now, Capabilities: make([]Capability, len(linodeCapabilityTable)),
	}
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	failed := false
	scopes := ""
	for i, e := range linodeCapabilityTable {
		c := Capability{ID: e.id, Group: e.group, Needs: e.needs, UsedBy: e.usedBy, ObservedAt: now,
			State: CapabilityUnknown, Evidence: EvidenceNotProbed}
		if e.path == "" {
			out.Capabilities[i] = c
			continue
		}
		wg.Add(1)
		go func(i int, e linodeCapEntry, c Capability) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			pctx, cancel := context.WithTimeout(ctx, linodeCapProbeTimeout)
			defer cancel()
			hdr, err := l.client.doHeaders(pctx, http.MethodGet, e.path, nil, nil, nil)
			var pe *ProviderError
			switch {
			case err == nil:
				c.State, c.Evidence = CapabilityGranted, EvidenceProbeOK
				if s := hdr.Get("X-OAuth-Scopes"); s != "" {
					mu.Lock()
					scopes = s
					mu.Unlock()
				}
			case errors.As(err, &pe) && (pe.Status == http.StatusForbidden || pe.Status == http.StatusUnauthorized):
				c.State, c.Evidence = CapabilityMissing, EvidenceProbe403
			case errors.As(err, &pe) && pe.Status == http.StatusNotFound:
				c.Evidence = EvidenceProbe404
			default:
				c.Evidence = EvidenceProbeError
				mu.Lock()
				failed = true
				mu.Unlock()
			}
			out.Capabilities[i] = c
		}(i, e, c)
	}
	wg.Wait()
	if linodeWriteScope(scopes) {
		for i := range out.Capabilities {
			if strings.HasSuffix(out.Capabilities[i].ID, ".create") || strings.HasSuffix(out.Capabilities[i].ID, ".delete") {
				out.Capabilities[i].State, out.Capabilities[i].Evidence = CapabilityGranted, EvidenceProbeOK
			}
		}
	}
	if failed {
		out.LiveCheckError = "some probes could not reach the provider"
	}
	return out
}
