package plugin

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/plugin/egress"
)

const maxConfigHostFields = 8

// ConfigHosts parses the operator-configured values named by the manifest's
// outbound_hosts_from_config into host or host:port entries. A missing or empty
// value is skipped; a malformed one is an error so a bad host is never allowed.
func ConfigHosts(man Manifest, configJSON string) ([]string, error) {
	if len(man.OutboundHostsFromConfig) == 0 || strings.TrimSpace(configJSON) == "" {
		return []string{}, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(configJSON), &obj); err != nil {
		return nil, invalid("config must be a JSON object")
	}
	out := []string{}
	for _, field := range man.OutboundHostsFromConfig {
		raw, ok := obj[field]
		if !ok || string(raw) == "null" {
			continue
		}
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, invalid("config field %q must be a string host or URL", field)
		}
		if strings.TrimSpace(v) == "" {
			continue
		}
		h, err := parseConfigHost(v)
		if err != nil {
			return nil, invalid("config field %q: %v", field, err)
		}
		out = append(out, h)
	}
	sort.Strings(out)
	return dedupe(out), nil
}

// EffectiveOutboundHosts is the full allowed host set: declared hosts plus the
// hosts parsed from operator config. The egress layer should call only this.
func EffectiveOutboundHosts(man Manifest, configJSON string) ([]string, error) {
	if man.Kind == KindCloudProvider {
		// Exactly the declared hosts: operator config never widens a cloud provider.
		all := append([]string{}, man.OutboundHosts...)
		for _, h := range all {
			if err := CheckCloudHost(h); err != nil {
				return nil, err
			}
		}
		sort.Strings(all)
		return dedupe(all), nil
	}
	extra, err := ConfigHosts(man, configJSON)
	if err != nil {
		return nil, err
	}
	all := append(append([]string{}, man.OutboundHosts...), extra...)
	sort.Strings(all)
	return dedupe(all), nil
}

func parseConfigHost(v string) (string, error) {
	v = strings.TrimSpace(v)
	if !strings.Contains(v, "://") {
		v = "//" + v
	}
	u, err := url.Parse(v)
	if err != nil {
		return "", invalid("not a valid host or URL")
	}
	if u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https" {
		return "", invalid("only http and https URLs are accepted")
	}
	host := strings.ToLower(u.Hostname())
	if net.ParseIP(host) == nil && !hostPattern().MatchString(host) {
		return "", invalid("not a valid hostname")
	}
	port := u.Port()
	if port == "" {
		return host, nil
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", invalid("port is out of range")
	}
	return net.JoinHostPort(host, port), nil
}

// deniedCloudSuffixes are name zones that resolve inside a network or are
// public wildcard-to-IP services, so a cloud provider may never declare them.
var deniedCloudSuffixes = []string{
	"localhost", "local", "internal", "localdomain", "lan", "arpa", "intranet",
	"nip.io", "sslip.io", "xip.io", "localtest.me", "lvh.me",
}

// CheckCloudHost refuses a declared host a cloud provider must never reach:
// wildcards, IP literals in any notation, single labels, local and private
// zones and cloud metadata names.
func CheckCloudHost(h string) error {
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(h), "."))
	if strings.Contains(host, "*") {
		return invalid("outbound host %q: wildcards are refused for %s", h, KindCloudProvider)
	}
	if hh, _, err := net.SplitHostPort(host); err == nil {
		host = hh
	}
	host = strings.Trim(host, "[]")
	if host == "" || net.ParseIP(host) != nil {
		return invalid("outbound host %q: IP literals are refused for %s", h, KindCloudProvider)
	}
	labels := strings.Split(host, ".")
	last := labels[len(labels)-1]
	if len(labels) < 2 || isNumericLabel(last) {
		return invalid("outbound host %q: use a full public hostname for %s", h, KindCloudProvider)
	}
	for _, l := range labels {
		if l == "metadata" || l == "instance-data" || l == "metadata-server" {
			return invalid("outbound host %q: metadata hosts are refused for %s", h, KindCloudProvider)
		}
	}
	for _, s := range deniedCloudSuffixes {
		if host == s || strings.HasSuffix(host, "."+s) {
			return invalid("outbound host %q: local and private names are refused for %s", h, KindCloudProvider)
		}
	}
	return nil
}

// isNumericLabel catches decimal, octal and hex spellings of an IPv4 address.
func isNumericLabel(l string) bool {
	if strings.HasPrefix(l, "0x") {
		return true
	}
	for _, r := range l {
		if r < '0' || r > '9' {
			return false
		}
	}
	return l != ""
}

// checkCloudStart re-checks at start what install checked, so a later change
// of egress mode or a tampered record fails closed instead of running open.
func (m *Manager) checkCloudStart(rec Record) error {
	if rec.Kind != KindCloudProvider {
		return nil
	}
	if !experimental.Enabled(experimental.Plugins) {
		return ErrCloudFlagOff
	}
	if !m.proxyMode() {
		return ErrCloudEgressRefused
	}
	if v, err := strconv.ParseBool(m.cfg.EgressEnv[egress.EnvAllowPrivate]); err == nil && v {
		return fmt.Errorf("%w: private egress targets are allowed on the proxy", ErrCloudEgressRefused)
	}
	man, err := ParseManifest([]byte(rec.Manifest))
	if err != nil {
		return fmt.Errorf("plugin: stored manifest of %q is invalid: %w", rec.Name, err)
	}
	if man.Kind != rec.Kind {
		return invalid("stored manifest of %q is kind %s but the record is %s", rec.Name, man.Kind, rec.Kind)
	}
	want, err := EffectiveOutboundHosts(man, "")
	if err != nil {
		return err
	}
	got := append([]string{}, rec.OutboundHosts...)
	sort.Strings(got)
	if len(want) == 0 || !slices.Equal(want, got) {
		return invalid("recorded hosts of %q differ from the manifest, reinstall it", rec.Name)
	}
	return nil
}
