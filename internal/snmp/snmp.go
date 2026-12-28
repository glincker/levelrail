// Package snmp reads uptime, interfaces, printer supplies and temperatures from network gear.
package snmp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gosnmp/gosnmp"
)

// Versions of the protocol that are supported.
const (
	V2c = "2c"
	V3  = "3"
)

// DefaultPort is the standard SNMP agent port.
const DefaultPort = 161

const (
	oidUptime     = "1.3.6.1.2.1.1.3.0"
	oidName       = "1.3.6.1.2.1.1.5.0"
	oidIfName     = "1.3.6.1.2.1.2.2.1.2"
	oidIfStatus   = "1.3.6.1.2.1.2.2.1.8"
	oidIfIn       = "1.3.6.1.2.1.2.2.1.10"
	oidIfOut      = "1.3.6.1.2.1.2.2.1.16"
	oidSupplyName = "1.3.6.1.2.1.43.11.1.1.6"
	oidSupplyMax  = "1.3.6.1.2.1.43.11.1.1.8"
	oidSupplyNow  = "1.3.6.1.2.1.43.11.1.1.9"
	oidSensorType = "1.3.6.1.2.1.99.1.1.1.1"
	oidSensorVal  = "1.3.6.1.2.1.99.1.1.1.4"
	sensorCelsius = 8
	maxRows       = 64
)

var (
	authProtocols = map[string]gosnmp.SnmpV3AuthProtocol{"SHA": gosnmp.SHA, "SHA256": gosnmp.SHA256, "SHA512": gosnmp.SHA512}
	privProtocols = map[string]gosnmp.SnmpV3PrivProtocol{"AES": gosnmp.AES, "AES256": gosnmp.AES256}
)

// Config is one device's connection settings. Secret is the v2c community or the v3 auth password.
type Config struct {
	Host, Version, Secret, PrivSecret, Username, AuthProtocol, PrivProtocol string
	Port                                                                    int
	Timeout                                                                 time.Duration
}

// Validate reports the first missing or unsupported setting.
func (c Config) Validate() error {
	// ref: 8d3db6958ce7
	switch {
	case c.Host == "":
		return errors.New("host is required")
	case c.Port < 0 || c.Port > 65535:
		return errors.New("port must be 0 to 65535")
	case c.Version != V2c && c.Version != V3:
		return errors.New("version must be 2c or 3")
	case c.Secret == "":
		return errors.New("community or auth password is required")
	case c.Version == V3 && (c.Username == "" || c.PrivSecret == ""):
		return errors.New("version 3 needs a username and a privacy password")
	case c.Version == V3 && authProtocols[c.AuthProtocol] == 0:
		return errors.New("auth protocol must be SHA, SHA256 or SHA512")
	case c.Version == V3 && privProtocols[c.PrivProtocol] == 0:
		return errors.New("privacy protocol must be AES or AES256")
	}
	return nil
}

// Session is the read surface, faked in tests. Keys are OIDs without a leading dot.
type Session interface {
	Get(oids []string) (map[string]any, error)
	Walk(root string) (map[string]any, error)
	Close() error
}

// Interface is one network port.
type Interface struct {
	Name     string
	Up       bool
	InBytes  int64
	OutBytes int64
}

// Supply is a printer consumable; Percent is -1 when the printer does not say.
type Supply struct {
	Name    string
	Percent int
}

// Report is one reading of a device.
type Report struct {
	Name          string
	UptimeSeconds int64
	Interfaces    []Interface
	Supplies      []Supply
	TempsCelsius  []int
}

type session struct{ g *gosnmp.GoSNMP }

// Dial opens a session.
func Dial(ctx context.Context, c Config) (Session, error) {
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("snmp: %w", err)
	}
	port := c.Port
	if port == 0 {
		port = DefaultPort
	}
	g := &gosnmp.GoSNMP{Context: ctx, Target: c.Host, Port: uint16(port), Transport: "udp", Timeout: c.Timeout, Retries: 1, MaxOids: gosnmp.MaxOids, Version: gosnmp.Version2c, Community: c.Secret} //nolint:gosec // port range checked by Validate
	if c.Version == V3 {
		g.Version, g.Community, g.MsgFlags, g.SecurityModel = gosnmp.Version3, "", gosnmp.AuthPriv, gosnmp.UserSecurityModel
		g.SecurityParameters = &gosnmp.UsmSecurityParameters{UserName: c.Username,
			AuthenticationProtocol: authProtocols[c.AuthProtocol], AuthenticationPassphrase: c.Secret,
			PrivacyProtocol: privProtocols[c.PrivProtocol], PrivacyPassphrase: c.PrivSecret}
	}
	if err := g.Connect(); err != nil {
		return nil, fmt.Errorf("snmp: connect: %w", err)
	}
	return &session{g}, nil
}

func (s *session) Get(oids []string) (map[string]any, error) {
	pkt, err := s.g.Get(oids)
	if err != nil {
		return nil, fmt.Errorf("snmp: get: %w", err)
	}
	return pduMap(pkt.Variables), nil
}

func (s *session) Walk(root string) (map[string]any, error) {
	pdus, err := s.g.BulkWalkAll(root)
	if err != nil {
		return nil, fmt.Errorf("snmp: walk %s: %w", root, err)
	}
	return pduMap(pdus), nil
}

func (s *session) Close() error {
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
		case gosnmp.Integer, gosnmp.Counter32, gosnmp.Counter64, gosnmp.Gauge32, gosnmp.TimeTicks, gosnmp.Uinteger32:
			out[name] = gosnmp.ToBigInt(p.Value).Int64()
		}
	}
	return out
}

// column walks one table column and keys it by row index. A device without the table answers empty.
func column(s Session, root string) map[string]any {
	rows, err := s.Walk(root)
	if err != nil {
		return nil
	}
	out := make(map[string]any, len(rows))
	for oid, v := range rows {
		out[strings.TrimPrefix(oid, root+".")] = v
	}
	return out
}

func indexes(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		x, errA := strconv.Atoi(a)
		y, errB := strconv.Atoi(b)
		if errA != nil || errB != nil {
			return strings.Compare(a, b)
		}
		return x - y
	})
	return keys[:min(len(keys), maxRows)]
}

func num(v any) int64 { n, _ := v.(int64); return n }

func text(v any) string { s, _ := v.(string); return s }

// Read collects the report. Only the basic system group has to answer.
func Read(s Session) (Report, error) {
	sys, err := s.Get([]string{oidUptime, oidName})
	if err != nil {
		return Report{}, err
	}
	r := Report{Name: text(sys[oidName]), UptimeSeconds: num(sys[oidUptime]) / 100}
	names, status, in, out := column(s, oidIfName), column(s, oidIfStatus), column(s, oidIfIn), column(s, oidIfOut)
	for _, i := range indexes(names) {
		r.Interfaces = append(r.Interfaces, Interface{Name: text(names[i]), Up: num(status[i]) == 1, InBytes: num(in[i]), OutBytes: num(out[i])})
	}
	supplies, capacity, level := column(s, oidSupplyName), column(s, oidSupplyMax), column(s, oidSupplyNow)
	for _, i := range indexes(supplies) {
		pct := -1
		if c, l := num(capacity[i]), num(level[i]); c > 0 && l >= 0 {
			pct = int(l * 100 / c)
		}
		r.Supplies = append(r.Supplies, Supply{Name: text(supplies[i]), Percent: pct})
	}
	types, values := column(s, oidSensorType), column(s, oidSensorVal)
	for _, i := range indexes(types) {
		if num(types[i]) == sensorCelsius {
			r.TempsCelsius = append(r.TempsCelsius, int(num(values[i])))
		}
	}
	return r, nil
}
