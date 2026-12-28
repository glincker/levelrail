package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/portmap"
)

const portMappingStateKey = "network.port_mapping"

// discoverPortRouter and portGateway are replaced in tests.
var (
	discoverPortRouter = portmap.Discover
	portGateway        = portmap.DefaultGateway
)

// portMappingMu keeps a renewal from writing back a forward that was removed meanwhile.
var portMappingMu sync.Mutex

type portMappingState struct {
	Method    string    `json:"method,omitempty"`
	Ports     []int     `json:"ports,omitempty"`
	RenewedAt time.Time `json:"renewed_at,omitzero"`
	LastError string    `json:"last_error,omitempty"`
	// Removing means Ports were given up but the router has not confirmed it yet.
	Removing bool `json:"removing,omitempty"`
}

type portMappingResponse struct {
	Enabled bool `json:"enabled"`
	portMappingState
	InternalIP string `json:"internal_ip"`
	Gateway    string `json:"gateway"`
	Wanted     []int  `json:"wanted"`
	// Found is the protocol the router answered; empty means forward the ports by hand.
	Found   string `json:"found,omitempty"`
	Applied bool   `json:"applied"`
}

func (rt *Router) portMappingState(ctx context.Context) (portMappingState, error) {
	// ref: 91333bc081b2
	var st portMappingState
	if rt.fixit.store == nil {
		return st, errors.New("router port mapping is not configured on this control plane")
	}
	raw, found, err := rt.fixit.store.GetFixitSetting(ctx, portMappingStateKey)
	if err != nil {
		return st, fmt.Errorf("read port mapping state: %w", err)
	}
	if found {
		if err := json.Unmarshal([]byte(raw), &st); err != nil {
			return st, fmt.Errorf("decode port mapping state: %w", err)
		}
	}
	return st, nil
}

func (rt *Router) savePortMappingState(ctx context.Context, st portMappingState, actor string) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return rt.fixit.store.SetFixitSetting(ctx, portMappingStateKey, string(raw), actor, time.Now())
}

func (rt *Router) portRouter(ctx context.Context) (portmap.Router, net.IP, net.IP, error) {
	ip, _ := privateLANNetwork()
	gw, internal := portGateway(), net.ParseIP(ip)
	r, err := discoverPortRouter(ctx, portmap.Options{Gateway: gw, Internal: internal, Timeout: rt.runtimeSettings.PortMapping(ctx).Timeout})
	return r, gw, internal, err
}

func (rt *Router) portMappingResponse(ctx context.Context, st portMappingState) portMappingResponse {
	ip, _ := privateLANNetwork()
	out := portMappingResponse{Enabled: len(st.Ports) > 0, portMappingState: st, InternalIP: ip, Wanted: rt.runtimeSettings.PortMapping(ctx).Ports}
	if gw := portGateway(); gw != nil {
		out.Gateway = gw.String()
	}
	return out
}

// mapPorts asks for every port on the same external number; a router that picks another number is undone.
func (rt *Router) mapPorts(ctx context.Context, r portmap.Router, ports []int) ([]int, error) {
	lease := rt.runtimeSettings.PortMapping(ctx).Lease
	var done []int
	for _, p := range ports {
		m := portmap.Mapping{Internal: p, External: p, Lifetime: lease}
		got, err := r.Map(ctx, m)
		if err != nil {
			return done, fmt.Errorf("port %d: %w", p, err)
		}
		if got != p {
			_ = r.Unmap(ctx, portmap.Mapping{Internal: p, External: got})
			return done, fmt.Errorf("port %d: the router offered %d instead, it is probably already forwarded elsewhere", p, got)
		}
		done = append(done, p)
	}
	return done, nil
}

// renewPortMappings keeps enabled forwards alive; it runs from the hourly cleanup loop.
func (rt *Router) renewPortMappings(ctx context.Context) {
	portMappingMu.Lock()
	defer portMappingMu.Unlock()
	st, err := rt.portMappingState(ctx)
	if err != nil || len(st.Ports) == 0 {
		return
	}
	if st.Removing {
		if err := rt.savePortMappingState(ctx, rt.removePorts(ctx, st), "system"); err != nil {
			rt.logger.WarnContext(ctx, "api: save port mapping state failed", slog.String("error", err.Error()))
		}
		return
	}
	r, _, _, err := rt.portRouter(ctx)
	if err == nil {
		_, err = rt.mapPorts(ctx, r, st.Ports)
	}
	st.LastError = ""
	if err != nil {
		st.LastError = err.Error()
		rt.logger.WarnContext(ctx, "api: router port renewal failed", slog.String("error", err.Error()))
	} else {
		st.RenewedAt = time.Now()
	}
	if err := rt.savePortMappingState(ctx, st, "system"); err != nil {
		rt.logger.WarnContext(ctx, "api: save port mapping state failed", slog.String("error", err.Error()))
	}
}

func (rt *Router) handleGetPortMapping(w http.ResponseWriter, r *http.Request) {
	st, err := rt.portMappingState(r.Context())
	if err != nil {
		rt.internalError(w, "api: port mapping", err)
		return
	}
	writeJSON(w, http.StatusOK, rt.portMappingResponse(r.Context(), st))
}

type portMappingRequest struct {
	Confirm bool `json:"confirm"`
}

// handleSetPortMapping previews what would be forwarded, and with confirm asks the router.
func (rt *Router) handleSetPortMapping(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[portMappingRequest](w, r, 256, decodeAllowEmpty())
	if !ok {
		return
	}
	// A client that disconnects must not leave a forward nobody recorded.
	ctx := context.WithoutCancel(r.Context())
	portMappingMu.Lock()
	defer portMappingMu.Unlock()
	st, err := rt.portMappingState(ctx)
	if err != nil {
		rt.internalError(w, "api: port mapping", err)
		return
	}
	router, _, _, derr := rt.portRouter(ctx)
	out := rt.portMappingResponse(ctx, st)
	if derr != nil {
		if req.Confirm {
			writeCodedError(w, http.StatusConflict, "no_router", derr.Error()+": forward the ports in the router's own settings")
			return
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	out.Found = router.Method()
	if !req.Confirm {
		writeJSON(w, http.StatusOK, out)
		return
	}
	done, merr := rt.mapPorts(ctx, router, out.Wanted)
	// Ports that did map are recorded even on failure, so removal reaches them. A removal
	// that was still going on is only given up once every port is open again.
	st = portMappingState{Removing: st.Removing && merr != nil, Method: router.Method(), Ports: mergePorts(st.Ports, done), RenewedAt: time.Now()}
	if merr != nil {
		st.LastError = merr.Error()
	}
	if err := rt.savePortMappingState(ctx, st, rt.accessActor(r).name); err != nil {
		rt.internalError(w, "api: port mapping: save", err)
		return
	}
	if merr != nil {
		writeError(w, http.StatusBadGateway, merr.Error())
		return
	}
	out = rt.portMappingResponse(ctx, st)
	out.Found, out.Applied = router.Method(), true
	writeJSON(w, http.StatusOK, out)
}

func mergePorts(a, b []int) []int {
	out := slices.Concat(a, b)
	slices.Sort(out)
	return slices.Compact(out)
}

// removePorts asks the router to drop the forwards and returns what is left to remove. A forward
// that was not renewed for a whole lease is gone on its own.
func (rt *Router) removePorts(ctx context.Context, st portMappingState) portMappingState {
	if len(st.Ports) == 0 || (st.Removing && time.Since(st.RenewedAt) > rt.runtimeSettings.PortMapping(ctx).Lease) {
		return portMappingState{}
	}
	router, _, _, failed := rt.portRouter(ctx)
	left := st.Ports
	if failed == nil {
		left = nil
		for _, p := range st.Ports {
			if err := router.Unmap(ctx, portmap.Mapping{Internal: p, External: p}); err != nil {
				failed = err
				left = append(left, p)
			}
		}
	}
	if len(left) == 0 {
		return portMappingState{}
	}
	st.Ports, st.Removing = left, true
	st.LastError = "removal was not confirmed and is tried again every hour; the router drops the forwards when the lease ends: " + failed.Error()
	return st
}

// handleDeletePortMapping removes the forwards. Ports the router did not confirm stay listed and
// are removed again later.
func (rt *Router) handleDeletePortMapping(w http.ResponseWriter, r *http.Request) {
	ctx := context.WithoutCancel(r.Context())
	portMappingMu.Lock()
	defer portMappingMu.Unlock()
	st, err := rt.portMappingState(ctx)
	if err != nil {
		rt.internalError(w, "api: port mapping", err)
		return
	}
	next := rt.removePorts(ctx, st)
	if err := rt.savePortMappingState(ctx, next, rt.accessActor(r).name); err != nil {
		rt.internalError(w, "api: port mapping: save", err)
		return
	}
	writeJSON(w, http.StatusOK, rt.portMappingResponse(ctx, next))
}
