// Package wakeonlan builds and sends Wake on LAN magic packets.
package wakeonlan

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// DefaultBroadcast is used when a node has no broadcast address of its own.
const DefaultBroadcast = "255.255.255.255"

// ParseMAC accepts a 6 byte hardware address with colons, dashes or dots and returns it in lower case colon form.
func ParseMAC(s string) (string, error) {
	// ref: a2e1fee1640a
	hw, err := net.ParseMAC(strings.TrimSpace(s))
	if err != nil || len(hw) != 6 {
		return "", errors.New("mac must be a 6 byte hardware address such as aa:bb:cc:dd:ee:ff")
	}
	return hw.String(), nil
}

// Packet is 6 bytes of 0xff followed by the hardware address 16 times.
func Packet(mac string) ([]byte, error) {
	hw, err := net.ParseMAC(mac)
	if err != nil || len(hw) != 6 {
		return nil, errors.New("wakeonlan: invalid mac")
	}
	p := make([]byte, 0, 102)
	for range 6 {
		p = append(p, 0xff)
	}
	for range 16 {
		p = append(p, hw...)
	}
	return p, nil
}

// CheckBroadcast allows only a LAN address, so a wake can never be aimed at a public host.
func CheckBroadcast(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return DefaultBroadcast, nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil || !a.Is4() {
		return "", errors.New("broadcast must be an IPv4 address on your LAN")
	}
	if a.IsPrivate() || a.IsLinkLocalUnicast() || a == netip.MustParseAddr(DefaultBroadcast) {
		return a.String(), nil
	}
	return "", errors.New("broadcast must be a private LAN address or 255.255.255.255")
}

// Dialer opens the UDP socket; tests replace it.
type Dialer func(ctx context.Context, network, address string) (net.Conn, error)

// Send writes one magic packet to broadcast:port.
func Send(ctx context.Context, dial Dialer, mac, broadcast string, port int) error {
	pkt, err := Packet(mac)
	if err != nil {
		return err
	}
	b, err := CheckBroadcast(broadcast)
	if err != nil {
		return err
	}
	if dial == nil {
		var d net.Dialer
		dial = d.DialContext
	}
	conn, err := dial(ctx, "udp4", net.JoinHostPort(b, strconv.Itoa(port)))
	if err != nil {
		return fmt.Errorf("wakeonlan: open socket: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.Write(pkt); err != nil {
		return fmt.Errorf("wakeonlan: send packet: %w", err)
	}
	return nil
}
