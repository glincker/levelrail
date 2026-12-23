package api

import (
	"bufio"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A subscriber that never reads must hold at most its buffer, however many events publish.
func TestChangeBusStalledSubscriberStaysBounded(t *testing.T) {
	var b changeBus
	const buffer, published = 64, 10000
	sub, ok := b.subscribe("stalled", buffer, 4)
	if !ok {
		t.Fatal("subscribe refused")
	}
	for i := 0; i < published; i++ {
		b.Publish(changeTopic(0), "app")
	}
	if got := len(sub.ch); got > buffer {
		t.Fatalf("buffered %d, want at most %d", got, buffer)
	}
	t.Logf("stalled subscriber buffered %d of %d published (unbounded would be %d)", len(sub.ch), published, published)
}

// Frames stay under the 4KB response buffer like real SSE frames, so the block happens in Flush.
// A peer that stops reading must be cut loose after the write timeout, not held forever.
func TestDeadlineFlusherCutsStalledPeer(t *testing.T) {
	const timeout = 300 * time.Millisecond
	ended := make(chan time.Duration, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		f := newDeadlineFlusher(w, w.(http.Flusher), timeout)
		chunk := strings.Repeat("x", 1<<10)
		for i := 0; i < 1<<20 && r.Context().Err() == nil; i++ {
			_, _ = w.Write([]byte(chunk))
			f.Flush()
		}
		ended <- time.Since(start)
	}))
	defer srv.Close()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_, _ = conn.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n"))
	_ = bufio.NewReader(conn) // never read from it
	select {
	case d := <-ended:
		t.Logf("stalled peer released after %s (before: held until process exit)", d.Round(time.Millisecond))
	case <-time.After(10 * time.Second):
		t.Fatal("stalled peer never released")
	}
}
