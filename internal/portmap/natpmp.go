// Package portmap asks a home router to forward TCP ports, over PCP, NAT-PMP or UPnP.
package portmap

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"
)

// Methods a router can be driven with.
const (
	MethodPCP    = "pcp"
	MethodNATPMP = "nat-pmp"
	MethodUPnP   = "upnp"
)

const (
	protoTCP       = 6
	natPMPAttempts = 3
)

// ErrNoRouter means nothing on the network answered any mapping protocol.
var ErrNoRouter = errors.New("no router answered PCP, NAT-PMP or UPnP")

// Mapping forwards the router's External TCP port to Internal on this server.
type Mapping struct {
	Internal int
	External int
	Lifetime time.Duration
}

// Router creates and removes mappings.
type Router interface {
	Method() string
	// Map creates or renews a mapping and returns the external port the router assigned.
	Map(ctx context.Context, m Mapping) (int, error)
	Unmap(ctx context.Context, m Mapping) error
}

// exchange sends one datagram and waits for the reply, retrying because UDP loses packets.
func exchange(ctx context.Context, addr string, req []byte, timeout time.Duration) ([]byte, error) {
	// ref: c40e3b0957d6
	var d net.Dialer
	conn, err := d.DialContext(ctx, "udp4", addr)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	buf := make([]byte, 1100)
	for i := 0; i < natPMPAttempts; i++ {
		if err = conn.SetDeadline(time.Now().Add(timeout)); err != nil {
			return nil, err
		}
		if _, err = conn.Write(req); err != nil {
			return nil, err
		}
		var n int
		if n, err = conn.Read(buf); err == nil {
			return buf[:n], nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, err
}

type natPMP struct {
	addr    string
	timeout time.Duration
}

func (natPMP) Method() string { return MethodNATPMP }

func (n natPMP) probe(ctx context.Context) error {
	resp, err := exchange(ctx, n.addr, []byte{0, 0}, n.timeout)
	if err != nil {
		return err
	}
	if len(resp) < 12 || resp[0] != 0 || resp[1] != 128 || binary.BigEndian.Uint16(resp[2:]) != 0 {
		return errors.New("portmap: not a NAT-PMP answer")
	}
	return nil
}

func (n natPMP) request(ctx context.Context, m Mapping, external int, seconds uint32) (int, error) {
	req := make([]byte, 12)
	req[1] = 2                                              // map TCP
	binary.BigEndian.PutUint16(req[4:], uint16(m.Internal)) //nolint:gosec // ports are validated
	binary.BigEndian.PutUint16(req[6:], uint16(external))   //nolint:gosec // ports are validated
	binary.BigEndian.PutUint32(req[8:], seconds)
	resp, err := exchange(ctx, n.addr, req, n.timeout)
	if err != nil {
		return 0, fmt.Errorf("portmap: nat-pmp: %w", err)
	}
	if len(resp) < 16 || resp[1] != 130 {
		return 0, errors.New("portmap: nat-pmp: short answer")
	}
	if code := binary.BigEndian.Uint16(resp[2:]); code != 0 {
		return 0, fmt.Errorf("portmap: nat-pmp: router refused (code %d)", code)
	}
	return int(binary.BigEndian.Uint16(resp[10:])), nil
}

func (n natPMP) Map(ctx context.Context, m Mapping) (int, error) {
	return n.request(ctx, m, m.External, uint32(m.Lifetime.Seconds()))
}

func (n natPMP) Unmap(ctx context.Context, m Mapping) error {
	_, err := n.request(ctx, m, 0, 0)
	return err
}

type pcp struct {
	addr    string
	client  net.IP
	timeout time.Duration
}

func (pcp) Method() string { return MethodPCP }

// nonce is derived so that a renewal or removal after a restart matches the original mapping.
func (p pcp) nonce(internal int) []byte {
	sum := sha256.Sum256([]byte(p.client.String() + ":" + strconv.Itoa(internal)))
	return sum[:12]
}

func (p pcp) request(ctx context.Context, m Mapping, seconds uint32) (int, error) {
	req := make([]byte, 60)
	req[0], req[1] = 2, 1 // version 2, MAP
	binary.BigEndian.PutUint32(req[4:], seconds)
	copy(req[8:24], p.client.To16())
	copy(req[24:36], p.nonce(m.Internal))
	req[36] = protoTCP
	binary.BigEndian.PutUint16(req[40:], uint16(m.Internal)) //nolint:gosec // ports are validated
	binary.BigEndian.PutUint16(req[42:], uint16(m.External)) //nolint:gosec // ports are validated
	copy(req[44:60], net.IPv4zero.To16())
	resp, err := exchange(ctx, p.addr, req, p.timeout)
	if err != nil {
		return 0, fmt.Errorf("portmap: pcp: %w", err)
	}
	if len(resp) < 60 || resp[0] != 2 || resp[1] != 0x81 {
		return 0, errors.New("portmap: pcp: unsupported")
	}
	if resp[3] != 0 {
		return 0, fmt.Errorf("portmap: pcp: router refused (code %d)", resp[3])
	}
	return int(binary.BigEndian.Uint16(resp[42:])), nil
}

func (p pcp) Map(ctx context.Context, m Mapping) (int, error) {
	return p.request(ctx, m, uint32(m.Lifetime.Seconds()))
}

func (p pcp) Unmap(ctx context.Context, m Mapping) error {
	_, err := p.request(ctx, m, 0)
	return err
}
