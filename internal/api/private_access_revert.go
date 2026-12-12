package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/glincker/levelrail/internal/bindaddr"
	"github.com/glincker/levelrail/internal/privateaccess"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	privateAccessBoundTitle    = "Bound to the private address"
	privateAccessRevertedTitle = "Restored the previous bind"
	privateAccessEventScan     = 20
)

// privateAccessRecord is what an apply stores in the app event so a revert can
// undo it: the old bind and which published ports were public before.
type privateAccessRecord struct {
	Address     string `json:"address"`
	Previous    string `json:"previous"`
	PublicPorts []int  `json:"public_ports,omitempty"`
}

// privateAccessRebound is an app bound to a private address by an apply.
// Stale means that address is on no detected interface now, so the app is unreachable.
type privateAccessRebound struct {
	App      string `json:"app"`
	Address  string `json:"address"`
	Previous string `json:"previous,omitempty"`
	Stale    bool   `json:"stale"`
	Hint     string `json:"hint,omitempty"`
}

type privateAccessRevertRequest struct {
	Apps []string `json:"apps"`
}

type privateAccessRevertResult struct {
	Reverted []string           `json:"reverted"`
	Skipped  []privateAccessApp `json:"skipped"`
}

func newPrivateAccessRecord(s store.DesiredService, addr string) privateAccessRecord {
	// ref: a11a2efffb7c
	rec := privateAccessRecord{Address: addr, Previous: s.BindAddress}
	for i, p := range s.PublishedPorts {
		if p.Bind == spec.PortBindPublic {
			rec.PublicPorts = append(rec.PublicPorts, i)
		}
	}
	return rec
}

// privateAccessLastRecord returns the newest apply record of an app unless a
// revert came after it.
func (rt *Router) privateAccessLastRecord(ctx context.Context, name string) (privateAccessRecord, bool) {
	events := rt.appEvents()
	if events == nil {
		return privateAccessRecord{}, false
	}
	list, err := events.ListAppEvents(ctx, name, nil, time.Time{}, []string{store.AppEventConfigChange}, privateAccessEventScan)
	if err != nil {
		return privateAccessRecord{}, false
	}
	for _, e := range list {
		switch e.Title {
		case privateAccessRevertedTitle:
			return privateAccessRecord{}, false
		case privateAccessBoundTitle:
			var rec privateAccessRecord
			if json.Unmarshal([]byte(e.Detail), &rec) == nil && rec.Address != "" {
				return rec, true
			}
		}
	}
	return privateAccessRecord{}, false
}

// privateAccessRebounds lists the apps an apply moved that still sit on that address.
func (rt *Router) privateAccessRebounds(ctx context.Context, apps []privateaccess.App, links []privateaccess.Link) []privateAccessRebound {
	out := []privateAccessRebound{}
	for _, a := range apps {
		if a.HostPort <= 0 || a.Remote || !isPrivateBindIP(a.BindAddress) {
			continue
		}
		rec, ok := rt.privateAccessLastRecord(ctx, a.Name)
		if !ok || rec.Address != a.BindAddress {
			continue
		}
		item := privateAccessRebound{App: a.Name, Address: rec.Address, Previous: rec.Previous}
		if !privateaccess.HasAddress(links, rec.Address) {
			item.Stale, item.Hint = true, "revert"
		}
		out = append(out, item)
	}
	return out
}

func isPrivateBindIP(bind string) bool {
	ip, err := bindaddr.Resolve(bind)
	if err != nil {
		return false
	}
	a, err := netip.ParseAddr(ip)
	return err == nil && !a.IsLoopback() && !a.IsUnspecified() && privateaccess.Classify(bind) == privateaccess.ScopePrivate
}

// handleRevertPrivateAccess handles POST /api/v1/system/private-access/revert:
// puts each named app back on the bind it had before an apply.
func (rt *Router) handleRevertPrivateAccess(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req privateAccessRevertRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Apps) == 0 {
		writeError(w, http.StatusBadRequest, "apps must list at least one app name")
		return
	}
	lanOpenMu.Lock()
	defer lanOpenMu.Unlock()
	res := privateAccessRevertResult{Reverted: []string{}, Skipped: []privateAccessApp{}}
	canRead, _, err := rt.callerAppAccess(r, AbilityRead)
	if err != nil {
		rt.internalError(w, "api: private access: scope lookup failed", err)
		return
	}
	for _, name := range req.Apps {
		svc, err := rt.apps.GetDesiredService(ctx, name)
		if err != nil || svc == nil || !canRead(name) {
			res.Skipped = append(res.Skipped, privateAccessApp{App: name, Reason: "not_found"})
			continue
		}
		rec, ok := rt.privateAccessLastRecord(ctx, name)
		switch {
		case svc.NodeID != "":
			res.Skipped = append(res.Skipped, privateAccessApp{App: name, Reason: "remote_node"})
			continue
		case !ok || rec.Address != svc.BindAddress:
			res.Skipped = append(res.Skipped, privateAccessApp{App: name, Reason: "not_rebound"})
			continue
		}
		if !rt.restoreApp(w, r, name, rec) {
			return
		}
		res.Reverted = append(res.Reverted, name)
	}
	if len(res.Reverted) > 0 {
		rt.nudgeReconciler()
	}
	writeJSON(w, http.StatusOK, res)
}

// restoreApp writes the recorded bind and port choices back, rebasing on the freshest row.
func (rt *Router) restoreApp(w http.ResponseWriter, r *http.Request, name string, rec privateAccessRecord) bool {
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: private access: load app failed", err, slog.String("name", name))
		return false
	}
	apply := func(s store.DesiredService) store.DesiredService {
		s.BindAddress = rec.Previous
		ports := append([]spec.PublishedPort(nil), s.PublishedPorts...)
		for _, i := range rec.PublicPorts {
			if i >= 0 && i < len(ports) && ports[i].Bind == "" {
				ports[i].Bind = spec.PortBindPublic
			}
		}
		s.PublishedPorts = ports
		return s
	}
	if _, err := rt.saveOwned(r.Context(), apply(*svc), apply); err != nil {
		rt.internalError(w, "api: private access: save app failed", err, slog.String("name", name))
		return false
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventConfigChange, Title: privateAccessRevertedTitle, Detail: "bind_address -> " + rec.Previous})
	return true
}
