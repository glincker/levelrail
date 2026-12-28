package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/landns"
	"github.com/glincker/levelrail/internal/lanname"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	lanAddressSeenKey = "network.lan_address_seen"
	kindLANMoved      = attention.KindLANAddressMoved

	lanStepPinned      = "pinned_address"
	lanStepDNS         = "lan_dns"
	lanStepDomain      = "lan_domain_record"
	lanStepOpenSources = "lan_open_sources"
)

// lanAddressStep is one thing the move broke. Fixed reports that applying handles it.
type lanAddressStep struct {
	ID    string `json:"id"`
	Fixed bool   `json:"fixed"`
	Count int    `json:"count,omitempty"`
}

type lanAddressReport struct {
	Current lanname.SeenAddress `json:"current"`
	Seen    lanname.SeenAddress `json:"seen"`
	lanname.AddressMove
	Steps []lanAddressStep `json:"steps"`
}

func (rt *Router) currentLANAddress() lanname.SeenAddress {
	// ref: e35fedefaf09
	ip, subnet := privateLANNetwork()
	return lanname.SeenAddress{IP: ip, Subnet: subnet}
}

// lanAddressState compares the detected address with the accepted one, accepting the first one seen.
func (rt *Router) lanAddressState(ctx context.Context) (lanAddressReport, error) {
	out := lanAddressReport{Current: rt.currentLANAddress(), Steps: []lanAddressStep{}}
	if rt.fixit.store == nil {
		return out, nil
	}
	raw, found, err := rt.fixit.store.GetFixitSetting(ctx, lanAddressSeenKey)
	if err != nil {
		return out, fmt.Errorf("read accepted lan address: %w", err)
	}
	if found {
		if err := json.Unmarshal([]byte(raw), &out.Seen); err != nil {
			return out, fmt.Errorf("decode accepted lan address: %w", err)
		}
	}
	if out.Seen.IP == "" {
		if out.Current.IP != "" {
			return out, rt.acceptLANAddress(ctx, out.Current, "system")
		}
		return out, nil
	}
	out.AddressMove = lanname.CompareAddress(out.Seen, out.Current)
	if !out.Moved {
		return out, nil
	}
	if rt.runtimeSettings.String(ctx, runtimesettings.KeyIngressLANAddress) == out.Seen.IP {
		out.Steps = append(out.Steps, lanAddressStep{ID: lanStepPinned, Fixed: true})
	}
	if rt.LANDNSConnected(ctx) {
		st, err := rt.lanDNSManager().Status(ctx)
		if err != nil {
			return out, fmt.Errorf("read local dns status: %w", err)
		}
		n := 0
		for _, r := range st.Records {
			if r.Value == out.Seen.IP {
				n++
			}
		}
		out.Steps = append(out.Steps, lanAddressStep{ID: lanStepDNS, Fixed: true, Count: n})
	}
	if rt.lanDomain(ctx) != "" {
		out.Steps = append(out.Steps, lanAddressStep{ID: lanStepDomain})
	}
	if out.SubnetChanged {
		out.Steps = append(out.Steps, lanAddressStep{ID: lanStepOpenSources})
	}
	return out, nil
}

func (rt *Router) acceptLANAddress(ctx context.Context, a lanname.SeenAddress, actor string) error {
	raw, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return rt.fixit.store.SetFixitSetting(ctx, lanAddressSeenKey, string(raw), actor, time.Now())
}

// lanAddressItems is the status item for a move, empty while the address is unchanged.
func (rt *Router) lanAddressItems(ctx context.Context) []attention.Item {
	st, err := rt.lanAddressState(ctx)
	if err != nil {
		rt.logger.Warn("api: lan address check failed", slog.String("error", err.Error()))
		return nil
	}
	if !st.Moved {
		return nil
	}
	it := feedItem(attention.Warning, kindLANMoved, st.Current.IP, "This server moved from "+st.Seen.IP+" to "+st.Current.IP+".",
		map[string]string{"from": st.Seen.IP, "to": st.Current.IP, "steps": strconv.Itoa(len(st.Steps))})
	it.Title = "The home server's address changed"
	it.Action = "Open the homelab page, review what broke and apply the fix"
	it.Link = "/homelab"
	it.Class = attention.ClassIncident
	return []attention.Item{it}
}

func (rt *Router) handleGetLANAddress(w http.ResponseWriter, r *http.Request) {
	st, err := rt.lanAddressState(r.Context())
	if err != nil {
		rt.internalError(w, "api: lan address", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

type lanAddressApplyRequest struct {
	Confirm bool `json:"confirm"`
	// To is the address shown in the preview; a second move since then refuses the apply.
	To string `json:"to"`
}

type lanAddressApplyResult struct {
	lanAddressReport
	Applied bool `json:"applied"`
}

// handleApplyLANAddress previews without confirm, and with it rewrites records and accepts the new address.
func (rt *Router) handleApplyLANAddress(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[lanAddressApplyRequest](w, r, 1024, decodeAllowEmpty())
	if !ok {
		return
	}
	ctx := r.Context()
	st, err := rt.lanAddressState(ctx)
	if err != nil {
		rt.internalError(w, "api: lan address", err)
		return
	}
	if !st.Moved || !req.Confirm {
		writeJSON(w, http.StatusOK, lanAddressApplyResult{lanAddressReport: st})
		return
	}
	if req.To != st.Current.IP {
		writeError(w, http.StatusConflict, "the address changed since the preview, review it again")
		return
	}
	actor := rt.accessActor(r).name
	for _, step := range st.Steps {
		switch step.ID {
		case lanStepPinned:
			raw, merr := json.Marshal(st.Current.IP)
			if merr != nil {
				rt.internalError(w, "api: lan address: encode", merr)
				return
			}
			if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyIngressLANAddress, raw, actor); err != nil {
				rt.internalError(w, "api: lan address: save setting", err)
				return
			}
		case lanStepDNS:
			if err := rt.syncLANDNSNow(ctx, actor); err != nil {
				rt.logger.Warn("api: lan address: local dns sync failed", slog.String("error", err.Error()))
				writeError(w, http.StatusBadGateway, "the local DNS server could not be updated, nothing was accepted: "+err.Error())
				return
			}
		}
	}
	if err := rt.acceptLANAddress(ctx, st.Current, actor); err != nil {
		rt.internalError(w, "api: lan address: accept", err)
		return
	}
	writeJSON(w, http.StatusOK, lanAddressApplyResult{lanAddressReport: st, Applied: true})
}

// syncLANDNSNow plans and applies in one go; the caller already confirmed the address change.
func (rt *Router) syncLANDNSNow(ctx context.Context, actor string) error {
	m := rt.lanDNSManager()
	plan, err := m.Sync(ctx, landns.Confirm{Actor: actor})
	if err != nil {
		return err
	}
	_, err = m.Sync(ctx, landns.Confirm{Confirm: true, Hash: plan.Plan.Hash, Actor: actor})
	return err
}
