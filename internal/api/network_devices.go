package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// NetworkDeviceStore holds the network gear the operator added.
type NetworkDeviceStore interface {
	CreateNetworkDevice(ctx context.Context, d store.NetworkDevice) error
	UpdateNetworkDevice(ctx context.Context, d store.NetworkDevice) error
	SetNetworkDeviceStatus(ctx context.Context, d store.NetworkDevice) error
	GetNetworkDevice(ctx context.Context, id string) (store.NetworkDevice, error)
	ListNetworkDevices(ctx context.Context) ([]store.NetworkDevice, error)
	DeleteNetworkDevice(ctx context.Context, id string) error
}

var networkDeviceKinds = map[string]bool{"router": true, "switch": true, "access_point": true, "iot": true, "other": true}

const (
	maxNetworkDeviceName     = 80
	maxNetworkDeviceAdminURL = 512
)

// Gear lives on private ranges; loopback, link-local and metadata addresses never do.
var networkDevicePolicy = platformimport.NetworkPolicy{AllowPrivate: true}

type networkDeviceRequest struct {
	Name     string `json:"name"`
	Address  string `json:"address"`
	Kind     string `json:"kind"`
	AdminURL string `json:"admin_url,omitempty"`
}

type networkDevice struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Address       string `json:"address"`
	Kind          string `json:"kind"`
	AdminURL      string `json:"admin_url,omitempty"`
	Status        string `json:"status"`
	LastCheckedAt string `json:"last_checked_at,omitempty"`
	LastOnlineAt  string `json:"last_online_at,omitempty"`
	// Reported by the device and unverified: display only, never trust.
	CertExpiresAt   string `json:"cert_expires_at,omitempty"`
	CertSubject     string `json:"cert_subject,omitempty"`
	CertIssuer      string `json:"cert_issuer,omitempty"`
	CertFingerprint string `json:"cert_fingerprint,omitempty"`
	// expired or expiring_soon, omitted otherwise.
	CertStatus string `json:"cert_status,omitempty"`
}

type networkDeviceListResponse struct {
	Devices              []networkDevice `json:"devices"`
	CheckIntervalSeconds int             `json:"check_interval_seconds"`
}

func toNetworkDevice(d store.NetworkDevice) networkDevice {
	return networkDevice{
		ID: d.ID, Name: d.Name, Address: d.Address, Kind: d.Kind, AdminURL: d.AdminURL,
		Status: d.Status, LastCheckedAt: d.LastCheckedAt, LastOnlineAt: d.LastOnlineAt,
		CertExpiresAt: d.CertExpiresAt, CertSubject: d.CertSubject, CertIssuer: d.CertIssuer, CertFingerprint: d.CertFingerprint,
	}
}

func checkNetworkDeviceHost(host string) error {
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() != "" || networkDevicePolicy.Check(ip) != nil {
			return errors.New("that address is not allowed: loopback, link-local, metadata, multicast and reserved addresses cannot be added")
		}
		return nil
	}
	name := strings.TrimSuffix(host, ".")
	if !nasHostRe.MatchString(name) || name == "localhost" || strings.HasSuffix(name, ".localhost") || strings.HasPrefix(name, "metadata.") {
		return errors.New("address must be an IP address or a host name, with an optional port")
	}
	return nil
}

// normalizeNetworkAddress accepts host or host:port.
func normalizeNetworkAddress(raw string) (string, error) {
	addr := strings.ToLower(strings.TrimSpace(raw))
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		host, port = strings.Trim(addr, "[]"), ""
	}
	if port != "" && portNumber(port) == 0 {
		return "", errors.New("port must be between 1 and 65535")
	}
	if err := checkNetworkDeviceHost(host); err != nil {
		return "", err
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		host = ip.Unmap().String()
	}
	if port == "" {
		return host, nil
	}
	return net.JoinHostPort(host, port), nil
}

func portNumber(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 {
		return 0
	}
	return n
}

func normalizeNetworkDevice(req networkDeviceRequest) (networkDeviceRequest, error) {
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > maxNetworkDeviceName {
		return req, errors.New("name is required and at most 80 characters")
	}
	if !networkDeviceKinds[req.Kind] {
		return req, errors.New("kind must be router, switch, access_point, iot or other")
	}
	address, err := normalizeNetworkAddress(req.Address)
	if err != nil {
		return req, err
	}
	req.Address = address
	req.AdminURL = strings.TrimSpace(req.AdminURL)
	if req.AdminURL == "" {
		return req, nil
	}
	u, err := url.Parse(req.AdminURL)
	if err != nil || len(req.AdminURL) > maxNetworkDeviceAdminURL || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return req, errors.New("admin_url must be an http or https URL without a user name or password")
	}
	if err := checkNetworkDeviceHost(strings.ToLower(u.Hostname())); err != nil {
		return req, errors.New("admin_url: " + err.Error())
	}
	return req, nil
}

// networkDeviceDialer checks every resolved address, so a name cannot lead to a blocked one.
func (rt *Router) networkDeviceDialer(timeout time.Duration) func(context.Context, string, string) (net.Conn, error) {
	if rt.networkDeviceDial != nil {
		return rt.networkDeviceDial
	}
	d := &net.Dialer{Timeout: timeout, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		return networkDevicePolicy.Check(ap.Addr().WithZone(""))
	}}
	return d.DialContext
}

// probeNetworkDevice asks over HTTP when there is an admin URL, else over TCP. No ICMP, no scanning.
func (rt *Router) probeNetworkDevice(ctx context.Context, d store.NetworkDevice, cfg runtimesettings.NetworkDeviceChecks) bool {
	ctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()
	dial := rt.networkDeviceDialer(cfg.Timeout)
	host, port, err := net.SplitHostPort(d.Address)
	if err != nil {
		host, port = d.Address, ""
	}
	if port == "" && d.AdminURL != "" {
		return probeNetworkDeviceHTTP(ctx, dial, d.AdminURL)
	}
	ports := []string{port}
	if port == "" {
		ports = cfg.Ports
	}
	results := make(chan bool, len(ports))
	for _, p := range ports {
		go func() {
			conn, err := dial(ctx, "tcp", net.JoinHostPort(host, p))
			if err == nil {
				_ = conn.Close()
			}
			// A refusal still proves the host is up, unless the operator named the port.
			results <- err == nil || (port == "" && errors.Is(err, syscall.ECONNREFUSED))
		}()
	}
	for range ports {
		if <-results {
			return true
		}
	}
	return false
}

// Any HTTP answer counts. Redirects are not followed and no proxy is used.
func probeNetworkDeviceHTTP(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), target string) bool {
	tr := &http.Transport{DialContext: dial, DisableKeepAlives: true, TLSClientConfig: selfSignedDeviceTLS()}
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, target, nil)
	if err != nil {
		return false
	}
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	_ = res.Body.Close()
	return true
}

func (rt *Router) checkNetworkDevice(ctx context.Context, d store.NetworkDevice, cfg runtimesettings.NetworkDeviceChecks) store.NetworkDevice {
	online := rt.probeNetworkDevice(ctx, d, cfg)
	if ctx.Err() != nil {
		return d
	}
	d.LastCheckedAt = time.Now().UTC().Format(time.RFC3339)
	d.Status = store.NetworkDeviceOffline
	if online {
		d.Status, d.LastOnlineAt = store.NetworkDeviceOnline, d.LastCheckedAt
		d = rt.recordNetworkDeviceCert(ctx, d, cfg.Timeout)
	}
	if err := rt.networkDevices.SetNetworkDeviceStatus(ctx, d); err != nil {
		rt.logger.Warn("api: record network device check failed", slog.String("device", d.ID), slog.String("error", err.Error()))
	}
	return d
}

func (rt *Router) checkNetworkDevices(ctx context.Context) {
	cfg := rt.runtimeSettings.NetworkDeviceChecks(ctx)
	devices, err := rt.networkDevices.ListNetworkDevices(ctx)
	if err != nil {
		rt.logger.Warn("api: list network devices failed", slog.String("error", err.Error()))
		return
	}
	slots := make(chan struct{}, max(cfg.Workers, 1))
	var wg sync.WaitGroup
	for _, d := range devices {
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			rt.checkNetworkDevice(ctx, d, cfg)
		}()
	}
	wg.Wait()
}

// StartNetworkDeviceChecks checks every device on the configured interval until ctx ends.
func (rt *Router) StartNetworkDeviceChecks(ctx context.Context) {
	go func() {
		for {
			rt.checkNetworkDevices(ctx)
			select {
			case <-ctx.Done():
				return
			case <-time.After(rt.runtimeSettings.NetworkDeviceChecks(ctx).Interval):
			}
		}
	}()
}

// handleListNetworkDevices handles GET /api/v1/network-devices.
func (rt *Router) handleListNetworkDevices(w http.ResponseWriter, r *http.Request) {
	devices, err := rt.networkDevices.ListNetworkDevices(r.Context())
	if err != nil {
		rt.internalError(w, "api: list network devices failed", err)
		return
	}
	out := networkDeviceListResponse{
		Devices:              make([]networkDevice, 0, len(devices)),
		CheckIntervalSeconds: int(rt.runtimeSettings.NetworkDeviceChecks(r.Context()).Interval / time.Second),
	}
	for _, d := range devices {
		out.Devices = append(out.Devices, rt.networkDeviceView(d))
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) decodeNetworkDevice(w http.ResponseWriter, r *http.Request) (networkDeviceRequest, bool) {
	var req networkDeviceRequest
	if !decodeReq(w, r, &req) {
		return req, false
	}
	req, err := normalizeNetworkDevice(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return req, false
	}
	return req, true
}

func (rt *Router) writeNetworkDeviceError(w http.ResponseWriter, msg string, err error) {
	switch {
	case errors.Is(err, store.ErrNetworkDeviceNotFound):
		writeError(w, http.StatusNotFound, "network device not found")
	case errors.Is(err, store.ErrNetworkDeviceExists):
		writeError(w, http.StatusConflict, "a device with this address already exists")
	default:
		rt.internalError(w, msg, err)
	}
}

// handleCreateNetworkDevice handles POST /api/v1/network-devices and checks the device at once.
func (rt *Router) handleCreateNetworkDevice(w http.ResponseWriter, r *http.Request) {
	req, ok := rt.decodeNetworkDevice(w, r)
	if !ok {
		return
	}
	cfg := rt.runtimeSettings.NetworkDeviceChecks(r.Context())
	existing, err := rt.networkDevices.ListNetworkDevices(r.Context())
	if err != nil {
		rt.internalError(w, "api: create network device: list failed", err)
		return
	}
	if len(existing) >= cfg.MaxDevices {
		writeError(w, http.StatusConflict, "the network device limit is reached (setting network.devices.max)")
		return
	}
	id := make([]byte, 8)
	if _, err := rand.Read(id); err != nil {
		rt.internalError(w, "api: create network device: id failed", err)
		return
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	d := store.NetworkDevice{
		ID: "dev_" + hex.EncodeToString(id), Name: req.Name, Address: req.Address, Kind: req.Kind, AdminURL: req.AdminURL,
		Status: store.NetworkDeviceUnknown, CreatedAt: now, UpdatedAt: now,
	}
	if err := rt.networkDevices.CreateNetworkDevice(r.Context(), d); err != nil {
		rt.writeNetworkDeviceError(w, "api: create network device failed", err)
		return
	}
	writeJSON(w, http.StatusCreated, rt.networkDeviceView(rt.checkNetworkDevice(r.Context(), d, cfg)))
}

// handleUpdateNetworkDevice handles PUT /api/v1/network-devices/{id}.
func (rt *Router) handleUpdateNetworkDevice(w http.ResponseWriter, r *http.Request) {
	req, ok := rt.decodeNetworkDevice(w, r)
	if !ok {
		return
	}
	d, err := rt.networkDevices.GetNetworkDevice(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.writeNetworkDeviceError(w, "api: update network device: load failed", err)
		return
	}
	if d.Address != req.Address || d.AdminURL != req.AdminURL {
		d.Status, d.LastCheckedAt, d.LastOnlineAt = store.NetworkDeviceUnknown, "", ""
		d.CertExpiresAt, d.CertSubject, d.CertIssuer, d.CertFingerprint = "", "", "", ""
	}
	d.Name, d.Address, d.Kind, d.AdminURL = req.Name, req.Address, req.Kind, req.AdminURL
	d.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := rt.networkDevices.UpdateNetworkDevice(r.Context(), d); err != nil {
		rt.writeNetworkDeviceError(w, "api: update network device failed", err)
		return
	}
	writeJSON(w, http.StatusOK, rt.networkDeviceView(rt.checkNetworkDevice(r.Context(), d, rt.runtimeSettings.NetworkDeviceChecks(r.Context()))))
}

// handleDeleteNetworkDevice handles DELETE /api/v1/network-devices/{id}.
func (rt *Router) handleDeleteNetworkDevice(w http.ResponseWriter, r *http.Request) {
	if err := rt.networkDevices.DeleteNetworkDevice(r.Context(), r.PathValue("id")); err != nil {
		rt.writeNetworkDeviceError(w, "api: delete network device failed", err)
		return
	}
	if err := rt.removeDeviceSNMP(r.Context(), r.PathValue("id")); err != nil {
		rt.logger.Warn("api: snmp: cleanup after device delete failed", "error", err.Error())
	}
	w.WriteHeader(http.StatusNoContent)
}
