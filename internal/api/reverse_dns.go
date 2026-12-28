package api

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/cloudconn"
	"github.com/glincker/levelrail/internal/hetznerhub"
)

const (
	reverseDNSBodyLimit = 1 << 12
	auditHetznerPTR     = "hetzner.server.ptr_set"
)

type hetznerPTRWriter interface {
	SetServerPTR(ctx context.Context, id, ip, name string) error
}

type reverseDNSResponse struct {
	Name      string                 `json:"name"`
	Addresses []cloudconn.ReverseDNS `json:"addresses"`
}

func (rt *Router) registerReverseDNSRoutes(mux *http.ServeMux) {
	// ref: 889be043c658
	// Compares the reverse record of each public address with a mail host name. Read only.
	mux.HandleFunc("GET /api/v1/reverse-dns", rt.requireAbility(AbilityRoot, rt.handleReverseDNS))
	// Sets one reverse record at the cloud provider; confirm must equal the address.
	mux.HandleFunc("POST /api/v1/reverse-dns", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleSetReverseDNS)))
}

func validHostName(name string) bool {
	if len(name) > 253 || !strings.Contains(name, ".") || net.ParseIP(name) != nil {
		return false
	}
	for _, l := range strings.Split(name, ".") {
		if l == "" || len(l) > 63 || strings.Trim(l, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
			return false
		}
	}
	return true
}

func cleanHostName(raw string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
}

func (rt *Router) reverseDNSRows(ctx context.Context, name string) []cloudconn.ReverseDNS {
	var hz cloudconn.PTRHetzner
	if connected, _ := rt.portFixHubs(ctx); connected != nil {
		hz = rt.hetznerHub
	}
	lctx, cancel := context.WithTimeout(ctx, domainCheckLookupTimeout)
	defer cancel()
	return cloudconn.PlanReverseDNS(lctx, name, rt.serverPublicIPs(ctx), hz, net.DefaultResolver.LookupAddr, rt.lookupHost)
}

func (rt *Router) handleReverseDNS(w http.ResponseWriter, r *http.Request) {
	name := cleanHostName(r.URL.Query().Get("name"))
	writeJSON(w, http.StatusOK, reverseDNSResponse{Name: name, Addresses: rt.reverseDNSRows(r.Context(), name)})
}

func (rt *Router) handleSetReverseDNS(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[struct {
		IP      string `json:"ip"`
		Name    string `json:"name"`
		Confirm string `json:"confirm"`
	}](w, r, reverseDNSBodyLimit)
	if !ok {
		return
	}
	name := cleanHostName(req.Name)
	switch {
	case !validHostName(name):
		writeError(w, http.StatusBadRequest, "name must be a fully qualified host name")
		return
	case req.Confirm != req.IP:
		writeError(w, http.StatusBadRequest, "confirm must equal the address")
		return
	}
	var row cloudconn.ReverseDNS
	for _, a := range rt.reverseDNSRows(r.Context(), name) {
		if a.IP == req.IP {
			row = a
		}
	}
	writer, canWrite := rt.hetznerHub.(hetznerPTRWriter)
	switch {
	case row.IP == "":
		writeError(w, http.StatusBadRequest, "ip is not an address of this server")
		return
	case row.Provider != hetznerhub.Provider || !canWrite:
		writeError(w, http.StatusConflict, "no connected cloud account can change this record, set it at the provider that owns the address")
		return
	case !row.ForwardOK:
		writeError(w, http.StatusConflict, "point "+name+" at "+row.IP+" first, receivers reject a reverse name that does not resolve back")
		return
	}
	err := writer.SetServerPTR(r.Context(), row.ServerID, row.IP, name)
	rt.auditHetznerWrite(r, auditHetznerPTR, hetznerResource{Kind: hetznerhub.KindServers, ID: row.ServerID, Name: row.ServerName}, err)
	if err != nil {
		rt.logger.Warn("api: set reverse dns failed", slog.String("error", err.Error()))
		rt.hetznerWriteError(w, "api: set reverse dns", err)
		return
	}
	row.Current, row.Matches = name, true
	writeJSON(w, http.StatusOK, reverseDNSResponse{Name: name, Addresses: []cloudconn.ReverseDNS{row}})
}
