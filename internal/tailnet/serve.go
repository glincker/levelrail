package tailnet

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"strconv"
)

// DefaultHTTPSPort is the port a URL does not have to name.
const DefaultHTTPSPort = 443

// funnelPorts are the only ports Tailscale accepts public traffic on.
var funnelPorts = []int{DefaultHTTPSPort, 8443, 10000}

// FunnelPorts returns the ports Funnel can listen on.
func FunnelPorts() []int { return slices.Clone(funnelPorts) }

// Serve is one HTTPS port of the node and the service behind it.
type Serve struct {
	Port     int
	Upstream string
	Funnel   bool
}

type tcpHandler struct {
	HTTPS bool `json:",omitempty"`
}

type httpHandler struct {
	Proxy string `json:",omitempty"`
}

type webServer struct {
	Handlers map[string]httpHandler
}

// ServeConfig is the part of Tailscale's serve configuration used here; field names are its own.
type ServeConfig struct {
	TCP         map[int]tcpHandler   `json:",omitempty"`
	Web         map[string]webServer `json:",omitempty"`
	AllowFunnel map[string]bool      `json:",omitempty"`
}

// BuildServeConfig publishes each serve over HTTPS on dnsName. Only a serve
// with Funnel set is reachable from outside the tailnet.
func BuildServeConfig(dnsName string, serves []Serve) ServeConfig {
	// ref: fe6e02fe73c5
	var c ServeConfig
	for _, s := range serves {
		if c.TCP == nil {
			c.TCP, c.Web = map[int]tcpHandler{}, map[string]webServer{}
		}
		key := net.JoinHostPort(dnsName, strconv.Itoa(s.Port))
		c.TCP[s.Port] = tcpHandler{HTTPS: true}
		c.Web[key] = webServer{Handlers: map[string]httpHandler{"/": {Proxy: s.Upstream}}}
		if s.Funnel {
			if c.AllowFunnel == nil {
				c.AllowFunnel = map[string]bool{}
			}
			c.AllowFunnel[key] = true
		}
	}
	return c
}

// Same reports whether two configurations publish the same things.
func (c ServeConfig) Same(other ServeConfig) bool {
	a, errA := json.Marshal(c)
	b, errB := json.Marshal(other)
	return errA == nil && errB == nil && bytes.Equal(a, b)
}

// URL is the address of a port on the node, empty without a name.
func URL(dnsName string, port int) string {
	switch {
	case dnsName == "":
		return ""
	case port == DefaultHTTPSPort:
		return "https://" + dnsName
	}
	return fmt.Sprintf("https://%s:%d", dnsName, port)
}

// DashboardOrigin is where a container on this host reaches the dashboard,
// empty when it listens on loopback only.
func DashboardOrigin(listenAddr string) string {
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil || port == "" || host == "localhost" {
		return ""
	}
	if ip := net.ParseIP(host); ip != nil && !ip.IsUnspecified() {
		if ip.IsLoopback() {
			return ""
		}
		return "http://" + net.JoinHostPort(host, port)
	}
	return "http://" + net.JoinHostPort(HostGateway, port)
}

// HostGateway is the name a container uses for its own host.
const HostGateway = "host.docker.internal"
