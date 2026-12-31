package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	envLANHintTimeout = "APP_LAN_HINT_TIMEOUT"
	defLANHintTimeout = 3 * time.Second
	// lanPermissionSince is the first macOS that asks for Local Network permission.
	lanPermissionSince = 15
)

func onLocalNetwork(host string) bool {
	// ref: 77530e950e71
	if strings.HasSuffix(strings.ToLower(host), ".local") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

// lanHint is one more line for "no route to host", or "" when it does not apply.
func lanHint(err error, host, goos string, macMajor int, terminal string) string {
	if err == nil || goos != "darwin" || macMajor < lanPermissionSince || !onLocalNetwork(host) {
		return ""
	}
	if !errors.Is(err, syscall.EHOSTUNREACH) && !strings.Contains(err.Error(), "no route to host") {
		return ""
	}
	if terminal == "" || terminal == "Apple_Terminal" {
		terminal = "your terminal app"
	}
	return "macOS may be blocking " + terminal + ": allow it in System Settings, Privacy and Security, Local Network, or try once in Apple's Terminal to compare."
}

// printLANHint tries the server once, only where the permission can be the reason.
func printLANHint(ctx context.Context, w io.Writer, rawURL string, lookupEnv func(string) (string, bool)) {
	u, err := url.Parse(rawURL)
	if err != nil || runtime.GOOS != "darwin" || !onLocalNetwork(u.Hostname()) {
		return
	}
	port := u.Port()
	if port == "" {
		port = "443"
		if u.Scheme == "http" {
			port = "80"
		}
	}
	d := net.Dialer{Timeout: durationEnv(lookupEnv, envLANHintTimeout, defLANHintTimeout)}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err == nil {
		_ = conn.Close()
		return
	}
	out, verr := exec.CommandContext(ctx, "sw_vers", "-productVersion").Output()
	if verr != nil {
		return
	}
	major, _, _ := strings.Cut(strings.TrimSpace(string(out)), ".")
	n, _ := strconv.Atoi(major)
	terminal, _ := lookupEnv("TERM_PROGRAM")
	if hint := lanHint(err, u.Hostname(), runtime.GOOS, n, terminal); hint != "" {
		_, _ = fmt.Fprintln(w, hint)
	}
}
