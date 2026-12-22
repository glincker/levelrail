// Package synology reads Synology NAS health over SNMPv3 (authentication and privacy only).
package synology

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gosnmp/gosnmp"
)

// Protocol names accepted in Config. MD5 and DES are deliberately absent.
const (
	AuthSHA    = "sha"
	AuthSHA256 = "sha256"
	AuthSHA512 = "sha512"
	PrivAES    = "aes"
	PrivAES256 = "aes256"

	// DefaultPort is the SNMP agent port.
	DefaultPort = 161

	minPassphrase = 8
)

var authProtocols = map[string]gosnmp.SnmpV3AuthProtocol{
	AuthSHA: gosnmp.SHA, AuthSHA256: gosnmp.SHA256, AuthSHA512: gosnmp.SHA512,
}

var privProtocols = map[string]gosnmp.SnmpV3PrivProtocol{
	PrivAES: gosnmp.AES, PrivAES256: gosnmp.AES256,
}

// Config is one NAS's SNMPv3 connection. It carries live passwords: never log or serialize it.
type Config struct {
	Host         string
	Port         uint16
	Username     string
	AuthProtocol string
	AuthPassword string
	PrivProtocol string
	PrivPassword string
	Timeout      time.Duration
	Retries      int
}

// Validate rejects anything that would connect without both authentication and privacy.
func (c Config) Validate() error {
	switch {
	case c.Host == "":
		return errors.New("host is required")
	case c.Username == "":
		return errors.New("username is required")
	case authProtocols[c.AuthProtocol] == 0:
		return errors.New("auth_protocol must be sha, sha256 or sha512")
	case privProtocols[c.PrivProtocol] == 0:
		return errors.New("priv_protocol must be aes or aes256")
	case len(c.AuthPassword) < minPassphrase:
		return fmt.Errorf("auth_password must be at least %d characters", minPassphrase)
	case len(c.PrivPassword) < minPassphrase:
		return fmt.Errorf("priv_password must be at least %d characters", minPassphrase)
	}
	return nil
}

// Session reads OIDs. Keys have no leading dot; values are string, int64 or uint64.
type Session interface {
	Get(oids []string) (map[string]any, error)
	Walk(root string) (map[string]any, error)
	Close() error
}

// Dialer opens a Session, swapped for a fake in tests.
type Dialer func(ctx context.Context, cfg Config) (Session, error)

type snmpSession struct{ g *gosnmp.GoSNMP }

func newClient(ctx context.Context, c Config) (*gosnmp.GoSNMP, error) {
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("synology: %w", err)
	}
	port := c.Port
	if port == 0 {
		port = DefaultPort
	}
	return &gosnmp.GoSNMP{
		Context:       ctx,
		Target:        c.Host,
		Port:          port,
		Transport:     "udp",
		Version:       gosnmp.Version3,
		Timeout:       c.Timeout,
		Retries:       c.Retries,
		MaxOids:       gosnmp.MaxOids,
		MsgFlags:      gosnmp.AuthPriv,
		SecurityModel: gosnmp.UserSecurityModel,
		SecurityParameters: &gosnmp.UsmSecurityParameters{
			UserName:                 c.Username,
			AuthenticationProtocol:   authProtocols[c.AuthProtocol],
			AuthenticationPassphrase: c.AuthPassword,
			PrivacyProtocol:          privProtocols[c.PrivProtocol],
			PrivacyPassphrase:        c.PrivPassword,
		},
	}, nil
}

// Dial opens a real SNMPv3 session.
func Dial(ctx context.Context, c Config) (Session, error) {
	g, err := newClient(ctx, c)
	if err != nil {
		return nil, err
	}
	if err := g.Connect(); err != nil {
		return nil, fmt.Errorf("synology: connect: %w", err)
	}
	return &snmpSession{g: g}, nil
}

func (s *snmpSession) Get(oids []string) (map[string]any, error) {
	pkt, err := s.g.Get(oids)
	if err != nil {
		return nil, fmt.Errorf("synology: get: %w", err)
	}
	return pduMap(pkt.Variables), nil
}

func (s *snmpSession) Walk(root string) (map[string]any, error) {
	pdus, err := s.g.BulkWalkAll(root)
	if err != nil {
		return nil, fmt.Errorf("synology: walk %s: %w", root, err)
	}
	return pduMap(pdus), nil
}

func (s *snmpSession) Close() error {
	if s.g.Conn == nil {
		return nil
	}
	return s.g.Conn.Close()
}

func pduMap(pdus []gosnmp.SnmpPDU) map[string]any {
	out := make(map[string]any, len(pdus))
	for _, p := range pdus {
		name := strings.TrimPrefix(p.Name, ".")
		switch p.Type {
		case gosnmp.NoSuchObject, gosnmp.NoSuchInstance, gosnmp.EndOfMibView, gosnmp.Null:
		case gosnmp.OctetString:
			if b, ok := p.Value.([]byte); ok {
				out[name] = strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
			}
		case gosnmp.Counter64:
			out[name] = gosnmp.ToBigInt(p.Value).Uint64()
		case gosnmp.Integer, gosnmp.Counter32, gosnmp.Gauge32, gosnmp.TimeTicks, gosnmp.Uinteger32:
			out[name] = gosnmp.ToBigInt(p.Value).Int64()
		}
	}
	return out
}
