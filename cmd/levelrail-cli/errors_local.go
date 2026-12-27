package main

import (
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/vmruntime"
)

// textErrorOutput is set while the failure being rendered is for a person, not JSON.
var textErrorOutput bool

// vmSettingsPath is a test seam.
var vmSettingsPath = vmruntime.DefaultPath

// localServerAdvice names the local server that owns a refused loopback address. It only reads files.
func localServerAdvice(prog, server string, lookupEnv func(string) (string, bool)) (why, next string, ok bool) {
	// ref: 6b4ce82e74c7
	u, err := url.Parse(server)
	if err != nil || !isLoopbackName(u.Hostname()) {
		return "", "", false
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port == 0 {
		return "", "", false
	}
	if path, perr := vmSettingsPath(); perr == nil {
		if s, lerr := vmruntime.Load(path); lerr == nil && s.DashboardPort == port {
			next = vmCommand(prog, "start", lookupEnv)
			return "connection refused, the local server VM on this port is not running", next, true
		}
	}
	dir, err := defaultDevDataDir(prog, lookupEnv)
	if err != nil {
		return "", "", false
	}
	if p, found, perr := localmode.LoadPorts(dir); perr == nil && found && p.Dashboard == port {
		return "connection refused, developer mode on this port is not running", prog + " dev", true
	}
	return "", "", false
}

func isLoopbackName(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
