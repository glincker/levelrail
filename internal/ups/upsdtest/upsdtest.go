// Package upsdtest is a fake NUT upsd server for tests.
package upsdtest

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
	"testing"
)

// Server answers LIST VAR with the variables set on it.
type Server struct {
	ln net.Listener

	mu       sync.Mutex
	vars     map[string]string
	err      string
	password string
}

// New starts a server for one UPS named "ups", closed when the test ends.
func New(t testing.TB) *Server {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("upsdtest: listen: %v", err)
	}
	s := &Server{ln: ln, vars: map[string]string{}}
	t.Cleanup(func() { _ = ln.Close() })
	go s.serve()
	return s
}

// Addr is host:port to dial.
func (s *Server) Addr() string { return s.ln.Addr().String() }

// Close stops the server, as if the NUT host went away.
func (s *Server) Close() { _ = s.ln.Close() }

// Set replaces the status and charge and clears any error.
func (s *Server) Set(status string, charge int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err = ""
	s.vars = map[string]string{"ups.status": status, "battery.charge": fmt.Sprint(charge), "battery.runtime": "1200"}
}

// Fail makes every LIST answer ERR code, for example DATA-STALE.
func (s *Server) Fail(code string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err = code
}

// RequirePassword refuses any other password.
func (s *Server) RequirePassword(p string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.password = p
}

func (s *Server) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *Server) handle(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	authed := false
	sc := bufio.NewScanner(conn)
	for sc.Scan() {
		verb, arg, _ := strings.Cut(sc.Text(), " ")
		s.mu.Lock()
		switch verb {
		case "USERNAME":
			_, _ = fmt.Fprintln(conn, "OK")
		case "PASSWORD":
			if s.password == "" || arg == `"`+s.password+`"` {
				authed = true
				_, _ = fmt.Fprintln(conn, "OK")
			} else {
				_, _ = fmt.Fprintln(conn, "ERR ACCESS-DENIED")
			}
		case "LIST":
			s.list(conn, strings.TrimPrefix(arg, "VAR "), authed)
		default:
			_, _ = fmt.Fprintln(conn, "OK Goodbye")
		}
		s.mu.Unlock()
	}
}

func (s *Server) list(conn net.Conn, name string, authed bool) {
	switch {
	case s.password != "" && !authed:
		_, _ = fmt.Fprintln(conn, "ERR ACCESS-DENIED")
	case s.err != "":
		_, _ = fmt.Fprintln(conn, "ERR "+s.err)
	case name != "ups":
		_, _ = fmt.Fprintln(conn, "ERR UNKNOWN-UPS")
	default:
		keys := make([]string, 0, len(s.vars))
		for k := range s.vars {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		_, _ = fmt.Fprintf(conn, "BEGIN LIST VAR %s\n", name)
		for _, k := range keys {
			_, _ = fmt.Fprintf(conn, "VAR %s %s %q\n", name, k, s.vars[k])
		}
		_, _ = fmt.Fprintf(conn, "END LIST VAR %s\n", name)
	}
}
