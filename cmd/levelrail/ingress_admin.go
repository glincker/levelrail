package main

import (
	"log/slog"
	"sync"

	ingressdriver "github.com/glincker/levelrail/internal/ingress"
)

var managedAdmin struct {
	sync.Mutex
	dataDir, listen string
}

// ingressAdminListen is the admin endpoint the edge binds: APP_INGRESS_ADMIN_ADDR when set, else an
// owner-only socket in the data directory. It is off when that socket cannot be used, never TCP.
func ingressAdminListen() string {
	// ref: a877e9ffe528
	if raw := ingressAdminAddr(); raw != "" {
		return raw
	}
	managedAdmin.Lock()
	defer managedAdmin.Unlock()
	dir := dataDirFromEnv()
	if managedAdmin.listen != "" && managedAdmin.dataDir == dir {
		return managedAdmin.listen
	}
	listen, err := ingressdriver.PrepareAdminSocket(dir)
	if err != nil {
		slog.Default().Warn("proxy admin endpoint is off, load balancer counters are unavailable", slog.String("error", err.Error()))
		listen = ingressdriver.AdminOff
	}
	managedAdmin.dataDir, managedAdmin.listen = dir, listen
	return listen
}

// linkAdminConflict says why linking may not run with the configured admin endpoint, or "". The link
// process shares the host network, so only the managed socket or no endpoint at all is safe.
func linkAdminConflict() string {
	raw := ingressAdminAddr()
	if raw == "" {
		return ""
	}
	if _, disabled := ingressdriver.ResolveAdminListen(raw); disabled {
		return ""
	}
	return "APP_INGRESS_ADMIN_ADDR opens the proxy admin endpoint, unset it or set it to off to use linking"
}
