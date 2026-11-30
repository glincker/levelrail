package k8sconn

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestRelayClientSkipsGuardAndSendsNoBearer(t *testing.T) {
	var auth string
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"gitVersion":"v1.30.0"}`))
	}))
	ln := newPipeListener()
	srv.Listener = ln
	srv.Start()
	defer srv.Close()
	c, err := NewClient(context.Background(), Config{Timeout: 2 * time.Second, RelayDial: func(context.Context) (net.Conn, error) { return ln.dial(), nil }})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Do(context.Background(), http.MethodGet, "/version", nil); err != nil {
		t.Fatal(err)
	}
	if auth != "" {
		t.Fatalf("relay sent an Authorization header")
	}
}

type pipeListener struct {
	ch   chan net.Conn
	done chan struct{}
	once sync.Once
}

func newPipeListener() *pipeListener {
	return &pipeListener{ch: make(chan net.Conn), done: make(chan struct{})}
}

func (l *pipeListener) dial() net.Conn {
	a, b := net.Pipe()
	l.ch <- b
	return a
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}
func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{} }
