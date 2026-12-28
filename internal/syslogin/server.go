// Package syslogin receives syslog from LAN devices and stores it next to app logs.
package syslogin

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

// ResourceID holds every received line; the sender address is kept as the entry's container id.
const ResourceID = "syslog:lan"

const (
	maxLine       = 8 << 10
	maxConns      = 32
	connIdle      = 5 * time.Minute
	flushEvery    = time.Second
	flushAt       = 200
	queueSize     = 4096
	maxSenders    = 256
	reconfigEvery = 5 * time.Second
)

// Config is read while the listener runs, so changes apply without a restart.
type Config struct {
	Enabled   bool
	Listen    string
	Allowed   []netip.Prefix
	PerSecond int
}

// Status describes the listener.
type Status struct {
	Listening                                    string
	Error                                        string
	Received, DroppedSource, DroppedRate, Failed uint64
	Senders                                      map[string]time.Time
}

// Server accepts UDP and TCP syslog from allowed sources only.
type Server struct {
	Config func(ctx context.Context) Config
	Write  func(ctx context.Context, entries []telemetry.LogEntry) error
	Logger *slog.Logger

	mu     sync.Mutex
	status Status
	window time.Time
	inSec  int
	queue  chan telemetry.LogEntry
}

// ParseAllowed reads comma separated addresses or CIDR blocks, skipping what is not one.
func ParseAllowed(v string) []netip.Prefix {
	// ref: 995ee7bda85e
	var out []netip.Prefix
	for _, s := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' }) {
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Masked())
		} else if a, err := netip.ParseAddr(s); err == nil {
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
		}
	}
	return out
}

// Snapshot copies the current status.
func (s *Server) Snapshot() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.status
	out.Senders = make(map[string]time.Time, len(s.status.Senders))
	for k, v := range s.status.Senders {
		out.Senders[k] = v
	}
	return out
}

var severityWords = [8]string{"error", "error", "error", "error", "warn", "info", "info", "debug"}

// ParseLine strips the <PRI> prefix and leads the message with its level.
func ParseLine(line string) (msg, stream string) {
	stream = "stdout"
	line = strings.TrimSpace(strings.ToValidUTF8(line, ""))
	if rest, ok := strings.CutPrefix(line, "<"); ok {
		if pri, tail, ok := strings.Cut(rest, ">"); ok && len(pri) <= 3 {
			if n, err := strconv.Atoi(pri); err == nil && n >= 0 {
				sev := n % 8
				if sev <= 3 {
					stream = "stderr"
				}
				return severityWords[sev] + ": " + tail, stream
			}
		}
	}
	return line, stream
}

// Accept applies the source list and rate limit, then queues the line.
func (s *Server) Accept(cfg Config, from netip.Addr, line string, now time.Time) {
	from = from.Unmap()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.ContainsFunc(cfg.Allowed, func(p netip.Prefix) bool { return p.Contains(from) }) {
		s.status.DroppedSource++
		return
	}
	if now.Sub(s.window) >= time.Second {
		s.window, s.inSec = now, 0
	}
	if cfg.PerSecond > 0 && s.inSec >= cfg.PerSecond {
		s.status.DroppedRate++
		return
	}
	s.inSec++
	msg, stream := ParseLine(line)
	if msg == "" {
		return
	}
	sender := from.String()
	select {
	case s.queue <- telemetry.LogEntry{ResourceID: ResourceID, ContainerID: sender, Stream: stream, Timestamp: now, Message: msg}:
	default:
		s.status.DroppedRate++
		return
	}
	s.status.Received++
	if s.status.Senders == nil {
		s.status.Senders = map[string]time.Time{}
	}
	if _, known := s.status.Senders[sender]; known || len(s.status.Senders) < maxSenders {
		s.status.Senders[sender] = now
	}
}

func (s *Server) allowed(cfg Config, a netip.Addr) bool {
	a = a.Unmap()
	return slices.ContainsFunc(cfg.Allowed, func(p netip.Prefix) bool { return p.Contains(a) })
}

// Run opens and closes the listeners as the configuration changes, until ctx ends.
func (s *Server) Run(ctx context.Context) {
	s.mu.Lock()
	s.queue = make(chan telemetry.LogEntry, queueSize)
	s.mu.Unlock()
	go s.writeLoop(ctx)
	var stop func()
	var current string
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	for {
		cfg := s.Config(ctx)
		want := ""
		if cfg.Enabled {
			want = cfg.Listen
		}
		if want != current {
			if stop != nil {
				stop()
				stop = nil
			}
			current = want
			var err error
			if want != "" {
				stop, err = s.listen(ctx, want)
			}
			s.mu.Lock()
			s.status.Listening, s.status.Error = want, ""
			if err != nil {
				s.status.Listening, s.status.Error = "", err.Error()
				// Retry on the next pass.
				current = ""
			}
			s.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(reconfigEvery):
		}
	}
}

func (s *Server) listen(ctx context.Context, addr string) (func(), error) {
	var lc net.ListenConfig
	udp, err := lc.ListenPacket(ctx, "udp", addr)
	if err != nil {
		return nil, err
	}
	tcp, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		_ = udp.Close()
		return nil, err
	}
	lctx, cancel := context.WithCancel(ctx)
	go s.serveUDP(lctx, udp)
	go s.serveTCP(lctx, tcp)
	return func() {
		cancel()
		_ = udp.Close()
		_ = tcp.Close()
	}, nil
}

func (s *Server) serveUDP(ctx context.Context, conn net.PacketConn) {
	buf := make([]byte, maxLine)
	var cfg Config
	var read time.Time
	for {
		n, from, err := conn.ReadFrom(buf)
		if err != nil {
			return
		}
		now := time.Now()
		if now.Sub(read) >= flushEvery {
			cfg, read = s.Config(ctx), now
		}
		if ap, perr := netip.ParseAddrPort(from.String()); perr == nil {
			s.Accept(cfg, ap.Addr(), string(buf[:n]), now)
		}
	}
}

func (s *Server) serveTCP(ctx context.Context, l net.Listener) {
	slots := make(chan struct{}, maxConns)
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		ap, perr := netip.ParseAddrPort(conn.RemoteAddr().String())
		if perr != nil || !s.allowed(s.Config(ctx), ap.Addr()) {
			s.mu.Lock()
			s.status.DroppedSource++
			s.mu.Unlock()
			_ = conn.Close()
			continue
		}
		select {
		case slots <- struct{}{}:
		default:
			_ = conn.Close()
			continue
		}
		go func() {
			defer func() { <-slots }()
			s.serveConn(ctx, conn, ap.Addr())
		}()
	}
}

// readFrame reads one message, newline terminated or octet counted (RFC 6587).
func readFrame(r *bufio.Reader) (string, error) {
	first, err := r.Peek(1)
	if err != nil {
		return "", err
	}
	if first[0] >= '1' && first[0] <= '9' {
		head, err := r.ReadSlice(' ')
		if err != nil {
			return "", err
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(head)))
		if err != nil || n > maxLine {
			return "", errors.New("syslogin: bad frame length")
		}
		b := make([]byte, n)
		_, err = io.ReadFull(r, b)
		return string(b), err
	}
	b, err := r.ReadSlice('\n')
	// A final line without a newline still counts.
	if errors.Is(err, io.EOF) && len(b) > 0 {
		err = nil
	}
	return string(b), err
}

func (s *Server) serveConn(ctx context.Context, conn net.Conn, from netip.Addr) {
	done := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer func() {
		done()
		_ = conn.Close()
	}()
	r := bufio.NewReaderSize(conn, maxLine)
	var cfg Config
	var read time.Time
	for {
		if err := conn.SetReadDeadline(time.Now().Add(connIdle)); err != nil {
			return
		}
		line, err := readFrame(r)
		if err != nil {
			return
		}
		now := time.Now()
		if now.Sub(read) >= flushEvery {
			cfg, read = s.Config(ctx), now
		}
		s.Accept(cfg, from, line, now)
	}
}

func (s *Server) writeLoop(ctx context.Context) {
	t := time.NewTicker(flushEvery)
	defer t.Stop()
	var batch []telemetry.LogEntry
	flush := func() {
		if len(batch) == 0 {
			return
		}
		if err := s.Write(ctx, batch); err != nil {
			s.mu.Lock()
			s.status.Failed += uint64(len(batch))
			s.mu.Unlock()
			s.Logger.Warn("syslog: store lines failed", slog.String("error", err.Error()))
		}
		batch = batch[:0]
	}
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-s.queue:
			if batch = append(batch, e); len(batch) >= flushAt {
				flush()
			}
		case <-t.C:
			flush()
		}
	}
}
