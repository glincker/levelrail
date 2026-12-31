package main

import (
	"context"
	"fmt"
	"net/netip"
	"os/exec"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime"
)

const (
	envLocalNameTimeout = "APP_DOCTOR_LOCALNAME_TIMEOUT"
	defLocalNameTimeout = 3 * time.Second
)

// systemLookup asks macOS itself, the way Safari and curl do.
type systemLookup func(ctx context.Context, name string) (string, error)

func dscacheLookup(ctx context.Context, name string) (string, error) {
	// ref: aec003b5ff97
	out, err := exec.CommandContext(ctx, "dscacheutil", "-q", "host", "-a", "name", name).Output() //nolint:gosec // fixed tool, our own host name
	return string(out), err
}

func loopbackAnswer(out string) bool {
	found := false
	for _, line := range strings.Split(out, "\n") {
		key, val, ok := strings.Cut(line, ": ")
		if !ok || (key != "ip_address" && key != "ipv6_address") {
			continue
		}
		addr, err := netip.ParseAddr(strings.TrimSpace(val))
		if err != nil || !addr.IsLoopback() {
			return false
		}
		found = true
	}
	return found
}

// localNamesCheck reports only a failure, so a working Mac sees nothing new.
func localNamesCheck(ctx context.Context, lookup systemLookup, version string, timeout time.Duration) (doctorCheckResource, bool) {
	var failed []string
	for _, name := range []string{vmruntime.DashboardHost, "app." + vmruntime.DashboardHost} {
		lctx, cancel := context.WithTimeout(ctx, timeout)
		out, err := lookup(lctx, name)
		cancel()
		if err != nil || !loopbackAnswer(out) {
			failed = append(failed, name)
		}
	}
	if len(failed) == 0 {
		return doctorCheckResource{}, false
	}
	return doctorCheckResource{Code: "macos_local_names", Name: "Local addresses", Group: localDoctorGroupHost, Status: "warn",
		Message: fmt.Sprintf("macOS %s does not point %s at this Mac", version, strings.Join(failed, " and ")),
		Fix: fmt.Sprintf("use another browser or the app, or add these lines to /etc/hosts (one per app name): 127.0.0.1 %[1]s and ::1 %[1]s",
			strings.Join(failed, " "))}, true
}

func hostLocalNamesCheck(ctx context.Context, lookupEnv func(string) (string, bool)) (doctorCheckResource, bool) {
	out, _ := exec.CommandContext(ctx, "sw_vers", "-productVersion").Output()
	return localNamesCheck(ctx, dscacheLookup, strings.TrimSpace(string(out)), durationEnv(lookupEnv, envLocalNameTimeout, defLocalNameTimeout))
}
