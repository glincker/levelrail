package iac

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/spec"
)

// egressModeOpen is the explicit clear: the app's egress policy is removed.
const egressModeOpen = "open"

// EgressWeakenReason starts the reason of an App change that removes or widens
// an egress policy under allow_weaken, so reviewers and the audit can find it.
const EgressWeakenReason = "weakens an egress policy; allowed by allow_weaken"

// IsEgressWeaken reports whether c is an App change that weakens its egress policy.
func IsEgressWeaken(c Change) bool {
	// ref: d3358493a812
	return c.Kind == KindApp && c.Action == ActionUpdate && strings.HasPrefix(c.Reason, EgressWeakenReason)
}

// egressFields is the declared outbound policy; nil means unmanaged.
type egressFields struct {
	Mode  string             `json:"mode" yaml:"mode"`
	Allow []egressAllowField `json:"allow,omitempty" yaml:"allow,omitempty"`
}

type egressAllowField struct {
	Host    string `json:"host" yaml:"host"`
	Port    int    `json:"port" yaml:"port"`
	PortEnd int    `json:"port_end,omitempty" yaml:"port_end,omitempty"`
}

func (a egressAllowField) end() int {
	if a.PortEnd > a.Port {
		return a.PortEnd
	}
	return a.Port
}

// normEgress drops one-port ranges and sorts, so live and declared lists compare equal.
func normEgress(mode string, in []egressAllowField) *egressFields {
	out := make([]egressAllowField, 0, len(in))
	seen := map[egressAllowField]bool{}
	for _, a := range in {
		if a.PortEnd <= a.Port {
			a.PortEnd = 0
		}
		if !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Host != b.Host {
			return a.Host < b.Host
		}
		if a.Port != b.Port {
			return a.Port < b.Port
		}
		return a.PortEnd < b.PortEnd
	})
	return &egressFields{Mode: mode, Allow: out}
}

// takeEgress turns the egress block into fields. The explicit open form is
// removed from svc, because app.yaml validation only knows the allowlist.
func takeEgress(svc *spec.Service, s *issueSink) *egressFields {
	e := svc.Egress
	if e == nil {
		return nil
	}
	if e.Mode == egressModeOpen {
		if len(e.Allow) > 0 {
			s.at("spec.service.egress.allow", "mode open removes the policy and takes no allow list")
		}
		svc.Egress = nil
		return &egressFields{Mode: egressModeOpen}
	}
	allow := make([]egressAllowField, len(e.Allow))
	for i, a := range e.Allow {
		allow[i] = egressAllowField{Host: a.Host, Port: a.Port, PortEnd: a.PortEnd}
	}
	return normEgress(e.Mode, allow)
}

func egressFromWire(raw map[string]any) *egressFields {
	if len(raw) == 0 {
		return nil
	}
	var e egressFields
	if err := remarshal(raw, &e); err != nil || e.Mode == "" {
		return nil
	}
	return normEgress(e.Mode, e.Allow)
}

// egressWidening describes how next lets the app reach more than cur did, or "".
func egressWidening(cur, next *egressFields) string {
	if cur == nil || next == nil {
		return ""
	}
	if next.Mode == egressModeOpen {
		return "the allowlist is removed"
	}
	var wider []string
	for _, n := range next.Allow {
		// cur is sorted by host then port, so one pass finds the contiguous cover.
		need := n.Port
		for _, c := range cur.Allow {
			if strings.EqualFold(c.Host, n.Host) && c.Port <= need && c.end() >= need {
				need = c.end() + 1
			}
		}
		if need <= n.end() {
			wider = append(wider, fmt.Sprintf("%s:%d", n.Host, need))
		}
	}
	if len(wider) == 0 {
		return ""
	}
	return "new destinations " + strings.Join(wider, ", ")
}

// syncEgress writes a declared policy that differs from live; undeclared is left alone.
func (x *executor) syncEgress(ctx context.Context, app string, want *egressFields, live *wireApp) error {
	if want == nil {
		return nil
	}
	var have *egressFields
	if live != nil {
		have = egressFromWire(live.Egress)
	}
	path := "/api/v1/apps/" + esc(app) + "/egress-policy"
	if want.Mode == egressModeOpen {
		if have == nil {
			return nil
		}
		if err := x.do(ctx, http.MethodDelete, path, nil, nil); err != nil {
			return fmt.Errorf("clear egress policy: %w", err)
		}
		return nil
	}
	if have != nil && fmt.Sprint(*have) == fmt.Sprint(*want) {
		return nil
	}
	if err := x.do(ctx, http.MethodPut, path, want, nil); err != nil {
		return fmt.Errorf("set egress policy: %w", err)
	}
	return nil
}
