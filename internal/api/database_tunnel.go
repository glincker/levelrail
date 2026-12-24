package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"runtime"
	"strconv"
	"time"

	"github.com/coder/websocket"

	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

const databaseTunnelDialTimeout = 5 * time.Second

// handleDatabaseTunnel handles GET /api/v1/databases/{name}/tunnel: a websocket relayed to the database's own port.
// Only databases on the control plane's node are reachable, so no node needs an inbound port.
func (rt *Router) handleDatabaseTunnel(w http.ResponseWriter, r *http.Request) {
	d, err := rt.databases.GetDesiredDatabase(r.Context(), r.PathValue("name"))
	if errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: database tunnel: load database failed", err, slog.String("name", r.PathValue("name")))
		return
	}
	if d.NodeID != "" && !rt.isLocalNode(d.NodeID) {
		writeError(w, http.StatusConflict, "this database runs on another node, tunnels reach only databases on the control plane node")
		return
	}
	addrs, err := rt.databaseTunnelAddrs(r.Context(), d)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	upstream, err := dialFirst(r.Context(), addrs)
	if err != nil {
		rt.logger.Warn("api: database tunnel: dial failed", slog.String("name", d.Name), slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "could not reach the database")
		return
	}
	defer func() { _ = upstream.Close() }()

	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		rt.logger.Warn("api: database tunnel: websocket upgrade failed", slog.String("name", d.Name), slog.String("error", err.Error()))
		return
	}
	ws.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	client := websocket.NetConn(ctx, ws, websocket.MessageBinary)
	defer func() { _ = client.Close() }()
	resource := databaseResourceFromPath(r)
	defer rt.watchGate(r, func() {
		rt.logger.Warn("api: database tunnel: caller lost access, closing", slog.String("name", d.Name))
		cancel()
	}, func(ctx context.Context, probe *http.Request) bool {
		return rt.stillAuthorizedForDatabase(ctx, probe, dbauthz.ActionTunnel, resource)
	})()

	rt.auditDatabaseAccess(r, "database.tunnel.open", d.Name, "", http.StatusSwitchingProtocols)
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(upstream, client); done <- struct{}{} }()
	go func() { _, _ = io.Copy(client, upstream); done <- struct{}{} }()
	<-done
}

func (rt *Router) databaseTunnelAddrs(ctx context.Context, d *store.DesiredDatabase) ([]string, error) {
	state := rt.databaseContainerState(ctx, d)
	if state == nil || !state.Running {
		return nil, errors.New("the database is not running")
	}
	port, ok := database.ContainerPort(d.Engine)
	if !ok {
		return nil, fmt.Errorf("engine %q has no known port", d.Engine)
	}
	if tlsPort, ok := database.TLSContainerPort(d.Engine); ok && rt.databaseTLSEnabled(ctx, *d) {
		port = tlsPort
	}
	addrs := databaseTunnelCandidates(state, port, runtime.GOOS)
	if len(addrs) == 0 {
		return nil, errors.New("the database container has no reachable address")
	}
	return addrs, nil
}

// databaseTunnelCandidates orders the container address and the published loopback port; Docker Desktop routes only the latter.
func databaseTunnelCandidates(state *docker.ContainerState, port int, hostOS string) []string {
	var direct, loopback []string
	for _, n := range state.Networks {
		if n.IPAddress != "" {
			direct = []string{net.JoinHostPort(n.IPAddress, strconv.Itoa(port))}
			break
		}
	}
	for _, p := range state.Ports {
		if p.ContainerPort != port || p.HostPort <= 0 {
			continue
		}
		switch p.HostIP {
		case "", "0.0.0.0", "::", "127.0.0.1":
			loopback = []string{net.JoinHostPort("127.0.0.1", strconv.Itoa(p.HostPort))}
		}
	}
	if hostOS == "linux" {
		return append(direct, loopback...)
	}
	return append(loopback, direct...)
}

func dialFirst(ctx context.Context, addrs []string) (net.Conn, error) {
	var errs []error
	for _, a := range addrs {
		conn, err := (&net.Dialer{Timeout: databaseTunnelDialTimeout}).DialContext(ctx, "tcp", a)
		if err == nil {
			return conn, nil
		}
		errs = append(errs, err)
	}
	return nil, errors.Join(errs...)
}
