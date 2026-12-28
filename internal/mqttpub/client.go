// Package mqttpub publishes server, app and backup state to an MQTT broker with Home Assistant discovery.
package mqttpub

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// Config names the broker. Password is never logged.
type Config struct {
	Addr     string
	TLS      bool
	Username string
	Password string
	ClientID string
	Timeout  time.Duration
}

// Message is one retained publish.
type Message struct {
	Topic   string `json:"topic"`
	Payload string `json:"payload"`
}

const (
	packetConnect    = 0x10
	packetConnack    = 0x20
	packetPublish    = 0x30
	packetDisconnect = 0xE0
	flagRetain       = 0x01
	flagClean        = 0x02
	flagPassword     = 0x40
	flagUsername     = 0x80
	maxString        = 1<<16 - 1
)

var connackErrors = map[byte]string{
	1: "protocol version refused", 2: "client id refused", 3: "broker unavailable",
	4: "bad user name or password", 5: "not authorized",
}

// Publish connects, sends every message retained at QoS 0 and disconnects (MQTT 3.1.1).
func Publish(ctx context.Context, cfg Config, msgs []Message) error {
	// ref: 02f4bf531cb6
	ctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()
	var conn net.Conn
	var err error
	if cfg.TLS {
		d := &tls.Dialer{Config: &tls.Config{MinVersion: tls.VersionTLS12}}
		conn, err = d.DialContext(ctx, "tcp", cfg.Addr)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", cfg.Addr)
	}
	if err != nil {
		return fmt.Errorf("mqttpub: connect to broker: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if dl, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(dl); err != nil {
			return fmt.Errorf("mqttpub: set deadline: %w", err)
		}
	}
	hello, err := connectPacket(cfg)
	if err != nil {
		return err
	}
	if _, err := conn.Write(hello); err != nil {
		return fmt.Errorf("mqttpub: send connect: %w", err)
	}
	var ack [4]byte
	if _, err := io.ReadFull(conn, ack[:]); err != nil {
		return fmt.Errorf("mqttpub: read broker answer: %w", err)
	}
	if ack[0] != packetConnack || ack[1] != 2 {
		return errors.New("mqttpub: the server did not answer like an MQTT broker")
	}
	if ack[3] != 0 {
		return fmt.Errorf("mqttpub: broker refused the connection: %s", connackErrors[ack[3]])
	}
	w := bufio.NewWriter(conn)
	for _, m := range msgs {
		if len(m.Topic) > maxString {
			return errors.New("mqttpub: topic too long")
		}
		body := appendString(nil, m.Topic)
		body = append(body, m.Payload...)
		if _, err := w.Write(packet(packetPublish|flagRetain, body)); err != nil {
			return fmt.Errorf("mqttpub: publish: %w", err)
		}
	}
	if _, err := w.Write(packet(packetDisconnect, nil)); err != nil {
		return fmt.Errorf("mqttpub: disconnect: %w", err)
	}
	if err := w.Flush(); err != nil {
		return fmt.Errorf("mqttpub: publish: %w", err)
	}
	return nil
}

func connectPacket(cfg Config) ([]byte, error) {
	if len(cfg.Username) > maxString || len(cfg.Password) > maxString || len(cfg.ClientID) > maxString {
		return nil, errors.New("mqttpub: credential too long")
	}
	flags := byte(flagClean)
	if cfg.Username != "" {
		flags |= flagUsername
		if cfg.Password != "" {
			flags |= flagPassword
		}
	}
	body := appendString(nil, "MQTT")
	// Protocol level 4, then flags and a 60 second keep alive.
	body = append(body, 4, flags, 0, 60)
	body = appendString(body, cfg.ClientID)
	if flags&flagUsername != 0 {
		body = appendString(body, cfg.Username)
	}
	if flags&flagPassword != 0 {
		body = appendString(body, cfg.Password)
	}
	return packet(packetConnect, body), nil
}

func appendString(b []byte, s string) []byte {
	b = binary.BigEndian.AppendUint16(b, uint16(len(s))) //nolint:gosec // callers bound the length
	return append(b, s...)
}

// packet prefixes body with the fixed header and its variable length encoding.
func packet(header byte, body []byte) []byte {
	out := []byte{header}
	n := len(body)
	for {
		digit := byte(n % 128)
		n /= 128
		if n > 0 {
			digit |= 0x80
		}
		out = append(out, digit)
		if n == 0 {
			break
		}
	}
	return append(out, body...)
}
