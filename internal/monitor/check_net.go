package monitor

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"

	"github.com/coder/websocket"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"

	"github.com/glincker/levelrail/kit/netguard"
)

// checkWebSocket passes when the endpoint accepts the upgrade, then drops the connection. The
// handshake goes through the guarded client and does not follow redirects.
func (c *Checker) checkWebSocket(ctx context.Context, m Monitor, headers map[string]string, res *Result) {
	h := http.Header{}
	h.Set("User-Agent", c.cfg.UserAgent)
	for k, v := range headers {
		h.Set(k, v)
	}
	conn, resp, err := websocket.Dial(ctx, m.Spec.URL, &websocket.DialOptions{HTTPClient: c.noFollow, HTTPHeader: h})
	if resp != nil {
		res.Code = resp.StatusCode
		if resp.Body != nil {
			defer func() { _ = resp.Body.Close() }()
		}
	}
	if err != nil {
		if resp != nil {
			res.Reason = ReasonWebSocket
		} else {
			res.Reason = classify(err)
		}
		return
	}
	_ = conn.CloseNow()
	res.OK = true
}

// checkDNS passes when the name resolves to at least one address. Latency is the lookup time.
func (c *Checker) checkDNS(ctx context.Context, m Monitor, res *Result) {
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", m.Spec.Host)
	if err != nil {
		res.Reason = classify(err)
		if res.Reason == ReasonConnect {
			res.Reason = ReasonNoAnswer
		}
		return
	}
	if len(addrs) == 0 {
		res.Reason = ReasonNoAnswer
		return
	}
	// A name that only points inside is refused, so the check cannot map an internal zone.
	private := netguard.AllowPrivate()
	for _, a := range addrs {
		if !c.refusedAddr(a, private) {
			res.OK = true
			return
		}
	}
	res.Reason = ReasonBlocked
}

// refusedAddr is the address rule the DNS and ping checks share.
func (c *Checker) refusedAddr(a netip.Addr, private bool) bool {
	return netguard.Refused(a, private) || c.strictPing && !netguard.IsPrivateNetworkAllowed(a)
}

// checkPing sends one ICMP echo over IPv4. It tries the unprivileged datagram socket first so the
// control plane needs no raw socket right, then a raw socket.
func (c *Checker) checkPing(ctx context.Context, m Monitor, res *Result) {
	dst, reason := c.pingTarget(ctx, m.Spec.Host)
	if reason != "" {
		res.Reason = reason
		return
	}
	network, addr := "udp4", net.Addr(&net.UDPAddr{IP: dst.AsSlice()})
	conn, err := icmp.ListenPacket(network, "0.0.0.0")
	if err != nil {
		network, addr = "ip4:icmp", &net.IPAddr{IP: dst.AsSlice()}
		if conn, err = icmp.ListenPacket(network, "0.0.0.0"); err != nil {
			res.Reason = ReasonConnect
			return
		}
	}
	defer func() { _ = conn.Close() }()
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = c.now().Add(DefaultMaxTimeout)
	}
	_ = conn.SetDeadline(deadline)
	// Raw sockets see every reply on the host, so a random payload marks this probe's own.
	payload := make([]byte, 16)
	_, _ = rand.Read(payload)
	id := os.Getpid() & 0xffff
	req, err := (&icmp.Message{Type: ipv4.ICMPTypeEcho, Body: &icmp.Echo{ID: id, Seq: 1, Data: payload}}).Marshal(nil)
	if err != nil {
		res.Reason = ReasonBadRequest
		return
	}
	if _, err := conn.WriteTo(req, addr); err != nil {
		res.Reason = classify(err)
		return
	}
	buf := make([]byte, 1500)
	for {
		n, from, err := conn.ReadFrom(buf)
		if err != nil {
			res.Reason = ReasonNoReply
			if ctx.Err() != nil || isTimeout(err) {
				res.Reason = ReasonTimeout
			}
			return
		}
		reply, err := icmp.ParseMessage(1, buf[:n])
		if err == nil && isOwnEchoReply(reply, from, dst, payload) {
			res.OK = true
			return
		}
	}
}

// isOwnEchoReply matches the sender and payload, not the ID, which the kernel rewrites on datagram sockets.
func isOwnEchoReply(reply *icmp.Message, from net.Addr, dst netip.Addr, payload []byte) bool {
	echo, ok := reply.Body.(*icmp.Echo)
	if !ok || reply.Type != ipv4.ICMPTypeEchoReply || !bytes.Equal(echo.Data, payload) {
		return false
	}
	var ip net.IP
	switch a := from.(type) {
	case *net.UDPAddr:
		ip = a.IP
	case *net.IPAddr:
		ip = a.IP
	}
	return ip.Equal(net.IP(dst.AsSlice()))
}

// pingTarget resolves host to one IPv4 address the guard allows, or returns a failure reason.
func (c *Checker) pingTarget(ctx context.Context, host string) (netip.Addr, string) {
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	if err != nil || len(addrs) == 0 {
		return netip.Addr{}, ReasonNoAnswer
	}
	private := netguard.AllowPrivate()
	for _, a := range addrs {
		// Port 0 is never an ingress port, so this server's own address is refused as guardControl does.
		if c.refusedAddr(a, private) || !private && netguard.OwnAddressRefused(netip.AddrPortFrom(a, 0).String()) {
			continue
		}
		return a, ""
	}
	return netip.Addr{}, ReasonBlocked
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
