package portmap

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	ssdpAddr     = "239.255.255.250:1900"
	ssdpTarget   = "urn:schemas-upnp-org:device:InternetGatewayDevice:1"
	upnpMaxBody  = 1 << 20
	routerPMPort = "5351"
	description  = "levelrail"
)

// Options says where to look for the router. The address fields exist for tests.
type Options struct {
	Gateway  net.IP
	Internal net.IP
	Timeout  time.Duration
	PMPAddr  string
	SSDPAddr string
}

// Discover returns the first protocol the router answers.
func Discover(ctx context.Context, o Options) (Router, error) {
	// ref: 427448f43303
	if o.Gateway == nil || o.Internal == nil {
		return nil, ErrNoRouter
	}
	if o.PMPAddr == "" {
		o.PMPAddr = net.JoinHostPort(o.Gateway.String(), routerPMPort)
	}
	if o.SSDPAddr == "" {
		o.SSDPAddr = ssdpAddr
	}
	pmp := natPMP{addr: o.PMPAddr, timeout: o.Timeout}
	if pmp.probe(ctx) == nil {
		// PCP routers answer on the same port; an ANNOUNCE tells them apart.
		announce := make([]byte, 24)
		announce[0] = 2
		copy(announce[8:], o.Internal.To16())
		if resp, err := exchange(ctx, o.PMPAddr, announce, o.Timeout); err == nil && len(resp) >= 24 && resp[0] == 2 && resp[3] == 0 {
			return pcp{addr: o.PMPAddr, client: o.Internal, timeout: o.Timeout}, nil
		}
		return pmp, nil
	}
	if u, err := discoverUPnP(ctx, o); err == nil {
		return u, nil
	}
	return nil, ErrNoRouter
}

// DefaultGateway reads the lowest-metric IPv4 default route, nil when unknown.
func DefaultGateway() net.IP {
	b, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return nil
	}
	return parseGateway(string(b))
}

func parseGateway(table string) net.IP {
	var best net.IP
	metric := -1
	for _, line := range strings.Split(table, "\n") {
		f := strings.Fields(line)
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		gw, err := strconv.ParseUint(f[2], 16, 32)
		m, merr := strconv.Atoi(f[6])
		if err != nil || merr != nil || gw == 0 || (metric >= 0 && m >= metric) {
			continue
		}
		ip := make(net.IP, 4)
		binary.LittleEndian.PutUint32(ip, uint32(gw))
		best, metric = ip, m
	}
	return best
}

type upnp struct {
	control  string
	service  string
	internal net.IP
	hc       *http.Client
}

func (upnp) Method() string { return MethodUPnP }

func discoverUPnP(ctx context.Context, o Options) (upnp, error) {
	var lc net.ListenConfig
	conn, err := lc.ListenPacket(ctx, "udp4", ":0")
	if err != nil {
		return upnp{}, err
	}
	defer func() { _ = conn.Close() }()
	dst, err := net.ResolveUDPAddr("udp4", o.SSDPAddr)
	if err != nil {
		return upnp{}, err
	}
	msg := "M-SEARCH * HTTP/1.1\r\nHOST: " + ssdpAddr + "\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: " + ssdpTarget + "\r\n\r\n"
	if _, err := conn.WriteTo([]byte(msg), dst); err != nil {
		return upnp{}, err
	}
	if err := conn.SetReadDeadline(time.Now().Add(o.Timeout * natPMPAttempts)); err != nil {
		return upnp{}, err
	}
	buf := make([]byte, 2048)
	for {
		n, from, err := conn.ReadFrom(buf)
		if err != nil {
			return upnp{}, err
		}
		// Only the default gateway is believed, so another LAN device cannot pose as the router.
		if a, ok := from.(*net.UDPAddr); !ok || !a.IP.Equal(o.Gateway) {
			continue
		}
		loc := ssdpLocation(buf[:n])
		if loc == "" {
			continue
		}
		return loadUPnP(ctx, loc, o)
	}
}

func ssdpLocation(resp []byte) string {
	r := textproto.NewReader(bufio.NewReader(bytes.NewReader(resp)))
	if _, err := r.ReadLine(); err != nil {
		return ""
	}
	h, err := r.ReadMIMEHeader()
	if err != nil && len(h) == 0 {
		return ""
	}
	return h.Get("Location")
}

type upnpDevice struct {
	Services []struct {
		Type    string `xml:"serviceType"`
		Control string `xml:"controlURL"`
	} `xml:"serviceList>service"`
	Devices []upnpDevice `xml:"deviceList>device"`
}

func (d upnpDevice) wanService() (string, string) {
	for _, s := range d.Services {
		if strings.Contains(s.Type, ":WANIPConnection:") || strings.Contains(s.Type, ":WANPPPConnection:") {
			return s.Type, s.Control
		}
	}
	for _, c := range d.Devices {
		if t, u := c.wanService(); t != "" {
			return t, u
		}
	}
	return "", ""
}

func onGateway(u *url.URL, gw net.IP) bool {
	return u.Scheme == "http" && gw.Equal(net.ParseIP(u.Hostname()))
}

func loadUPnP(ctx context.Context, location string, o Options) (upnp, error) {
	base, err := url.Parse(location)
	if err != nil || !onGateway(base, o.Gateway) {
		return upnp{}, errors.New("portmap: upnp: description is not on the gateway")
	}
	hc := &http.Client{Timeout: o.Timeout * natPMPAttempts, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return upnp{}, err
	}
	resp, err := hc.Do(req) //nolint:gosec // host is the default gateway
	if err != nil {
		return upnp{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	var root struct {
		Device upnpDevice `xml:"device"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, upnpMaxBody)).Decode(&root); err != nil {
		return upnp{}, err
	}
	service, control := root.Device.wanService()
	ref, err := url.Parse(control)
	if service == "" || err != nil {
		return upnp{}, errors.New("portmap: upnp: no WAN connection service")
	}
	full := base.ResolveReference(ref)
	if !onGateway(full, o.Gateway) {
		return upnp{}, errors.New("portmap: upnp: control URL is not on the gateway")
	}
	return upnp{control: full.String(), service: service, internal: o.Internal, hc: hc}, nil
}

type soapArg struct{ name, value string }

func (u upnp) call(ctx context.Context, action string, args []soapArg) error {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:`)
	b.WriteString(action + ` xmlns:u="`)
	_ = xml.EscapeText(&b, []byte(u.service))
	b.WriteString(`">`)
	for _, a := range args {
		b.WriteString("<" + a.name + ">")
		_ = xml.EscapeText(&b, []byte(a.value))
		b.WriteString("</" + a.name + ">")
	}
	b.WriteString("</u:" + action + "></s:Body></s:Envelope>")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.control, strings.NewReader(b.String()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", `"`+u.service+"#"+action+`"`)
	resp, err := u.hc.Do(req)
	if err != nil {
		return fmt.Errorf("portmap: upnp: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, upnpMaxBody))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("portmap: upnp: router refused %s (%d)", action, resp.StatusCode)
	}
	return nil
}

func (u upnp) Map(ctx context.Context, m Mapping) (int, error) {
	err := u.call(ctx, "AddPortMapping", []soapArg{
		{"NewRemoteHost", ""}, {"NewExternalPort", strconv.Itoa(m.External)}, {"NewProtocol", "TCP"},
		{"NewInternalPort", strconv.Itoa(m.Internal)}, {"NewInternalClient", u.internal.String()}, {"NewEnabled", "1"},
		{"NewPortMappingDescription", description}, {"NewLeaseDuration", strconv.Itoa(int(m.Lifetime.Seconds()))},
	})
	return m.External, err
}

func (u upnp) Unmap(ctx context.Context, m Mapping) error {
	return u.call(ctx, "DeletePortMapping", []soapArg{
		{"NewRemoteHost", ""}, {"NewExternalPort", strconv.Itoa(m.External)}, {"NewProtocol", "TCP"},
	})
}
