package api

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/reconcile/application"
)

// Port suggestion sources, shown to the user as plain words.
const (
	portSourceListener = "running listener"
	portSourceExpose   = "image EXPOSE"
	portSourceSaved    = "saved setting"
)

// domainHintRecord is the DNS record the user should add.
type domainHintRecord struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// domainDNSHint is a non-blocking preview of whether a new domain already points at this server.
type domainDNSHint struct {
	// Status is ok, mismatch, missing, unknown or wildcard.
	Status   string            `json:"status"`
	Found    []string          `json:"found,omitempty"`
	Expected []string          `json:"expected,omitempty"`
	Record   *domainHintRecord `json:"record,omitempty"`
}

// domainPortHint suggests a container port; it never changes the saved one.
type domainPortHint struct {
	Port         int    `json:"port"`
	Source       string `json:"source"`
	Saved        int    `json:"saved"`
	Matches      bool   `json:"matches"`
	Alternatives []int  `json:"alternatives,omitempty"`
}

// domainAddHint is returned with a domain add; it never blocks the add.
type domainAddHint struct {
	Domain string          `json:"domain"`
	DNS    *domainDNSHint  `json:"dns,omitempty"`
	Port   *domainPortHint `json:"port,omitempty"`
}

// newDomainDNSHint resolves domain and compares it with the server addresses; errors become "unknown", never a failure.
func newDomainDNSHint(ctx context.Context, lookup lookupHostFunc, domain string, expected []string) *domainDNSHint {
	// ref: cba2720e459d
	if strings.HasPrefix(domain, "*.") {
		return &domainDNSHint{Status: "wildcard", Expected: expected}
	}
	hint := &domainDNSHint{Expected: expected}
	if len(expected) == 0 {
		hint.Status = "unknown"
		return hint
	}
	lctx, cancel := context.WithTimeout(ctx, domainCheckLookupTimeout)
	defer cancel()
	found, err := lookup(lctx, domain)
	hint.Found = found
	switch {
	case err != nil && len(found) == 0 && (lctx.Err() != nil || errors.Is(err, context.DeadlineExceeded)):
		hint.Status = "unknown"
		return hint
	case len(found) == 0:
		hint.Status = "missing"
	case hostsOverlap(found, expected):
		hint.Status = "ok"
		return hint
	default:
		hint.Status = "mismatch"
	}
	v4, v6 := splitByFamily(expected)
	switch {
	case len(v4) > 0:
		hint.Record = &domainHintRecord{Type: "A", Name: domain, Value: v4[0]}
	case len(v6) > 0:
		hint.Record = &domainHintRecord{Type: "AAAA", Name: domain, Value: v6[0]}
	}
	return hint
}

// suggestDomainPort picks the port the app most likely serves on. A running
// listener beats image EXPOSE; with neither, the saved port stands.
func suggestDomainPort(saved int, listening []int, exposed []string) *domainPortHint {
	var exposedPorts []int
	for _, e := range exposed {
		num, proto, _ := strings.Cut(e, "/")
		if n, err := strconv.Atoi(num); err == nil && n > 0 && (proto == "" || proto == "tcp") {
			exposedPorts = append(exposedPorts, n)
		}
	}
	hint := &domainPortHint{Saved: saved}
	switch {
	case len(listening) == 1:
		hint.Port, hint.Source = listening[0], portSourceListener
	case len(exposedPorts) == 1:
		hint.Port, hint.Source = exposedPorts[0], portSourceExpose
	case saved > 0:
		hint.Port, hint.Source = saved, portSourceSaved
	default:
		return nil
	}
	hint.Matches = hint.Port == saved
	seen := map[int]bool{hint.Port: true}
	for _, p := range append(append([]int{}, listening...), exposedPorts...) {
		if !seen[p] {
			seen[p] = true
			hint.Alternatives = append(hint.Alternatives, p)
		}
	}
	sort.Ints(hint.Alternatives)
	return hint
}

// domainAddHints builds hints for each added domain; any failure just drops that part.
func (rt *Router) domainAddHints(ctx context.Context, r *http.Request, name string, added []string) []domainAddHint {
	if len(added) == 0 {
		return nil
	}
	lookup := rt.lookupHost
	if lookup == nil {
		lookup = defaultLookupHost
	}
	host, _ := advertisedHost(r, rt.advertisedPublicHost(ctx))
	expected := expectedIPs(ctx, lookup, host)
	if len(expected) == 0 {
		expected = rt.detectedPublicIPs(ctx)
	}
	port := rt.appPortHint(ctx, name)
	out := make([]domainAddHint, 0, len(added))
	for _, d := range added {
		out = append(out, domainAddHint{Domain: d, DNS: newDomainDNSHint(ctx, lookup, d, expected), Port: port})
	}
	return out
}

func (rt *Router) appPortHint(ctx context.Context, name string) *domainPortHint {
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil || svc == nil {
		return nil
	}
	var listening []int
	var exposed []string
	if rt.execRuntime != nil && (svc.NodeID == "" || rt.isLocalNode(svc.NodeID)) {
		if nodeRuntime, rerr := rt.execRuntime(svc.NodeID); rerr == nil {
			ictx, cancel := context.WithTimeout(ctx, dockerInspectTimeout)
			defer cancel()
			exposed = rt.imageExposedPorts(ictx, nodeRuntime, svc.Image)
			state, _ := nodeRuntime.InspectByName(ictx, application.ContainerName(svc.Name, application.NameImage(*svc), svc.RestartNonce))
			if state != nil && state.Running {
				listening, _ = application.ListeningPorts(ictx, nodeRuntime, state.ID)
			}
		}
	}
	return suggestDomainPort(svc.Port, listening, exposed)
}
