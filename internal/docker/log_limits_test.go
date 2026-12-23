package docker

import (
	"context"
	"encoding/binary"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/client"
)

// hungLogEngine answers a logs request with an optional first frame, then never ends it.
func hungLogEngine(t *testing.T, first string, headers bool) (*Client, <-chan struct{}) {
	t.Helper()
	gone := make(chan struct{}, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/json") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Config":{}}`))
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/logs") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if headers {
			w.WriteHeader(http.StatusOK)
			if first != "" {
				head := make([]byte, 8)
				head[0] = 1
				binary.BigEndian.PutUint32(head[4:], uint32(len(first))) //nolint:gosec // test frame
				_, _ = w.Write(append(head, first...))
			}
			w.(http.Flusher).Flush()
		}
		<-r.Context().Done()
		gone <- struct{}{}
	}))
	t.Cleanup(srv.Close)
	cli, err := client.NewClientWithOpts(client.WithHost("tcp://"+strings.TrimPrefix(srv.URL, "http://")), client.WithVersion("1.45"))
	if err != nil {
		t.Fatal(err)
	}
	return &Client{cli: cli}, gone
}

func shortLogLimits(t *testing.T) {
	t.Helper()
	SetLogReadLimits(func() LogReadLimits { return LogReadLimits{Idle: 200 * time.Millisecond, Max: 2 * time.Second} })
	t.Cleanup(func() { SetLogReadLimits(nil) })
}

func waitGone(t *testing.T, gone <-chan struct{}) {
	t.Helper()
	select {
	case <-gone:
	case <-time.After(3 * time.Second):
		t.Fatal("engine request was never closed")
	}
}

func drain(t *testing.T, lines <-chan LogLine) {
	t.Helper()
	limit := time.After(3 * time.Second)
	for {
		select {
		case _, ok := <-lines:
			if !ok {
				return
			}
		case <-limit:
			t.Fatal("log stream never ended")
		}
	}
}

func TestLogsHungOneShotTimesOut(t *testing.T) {
	shortLogLimits(t)
	for name, headers := range map[string]bool{"no response": false, "silent body": true} {
		t.Run(name, func(t *testing.T) {
			c, gone := hungLogEngine(t, "", headers)
			lines, errs := c.Logs(context.Background(), "x", false, time.Time{})
			drain(t, lines)
			if err := <-errs; !errors.Is(err, ErrLogReadTimeout) {
				t.Fatalf("err = %v", err)
			}
			waitGone(t, gone)
		})
	}
}

func TestTailLogsHungTimesOut(t *testing.T) {
	shortLogLimits(t)
	c, gone := hungLogEngine(t, "partial\n", true)
	out, err := c.TailLogs(context.Background(), "x", 5)
	if !errors.Is(err, ErrLogReadTimeout) || out != "partial\n" {
		t.Fatalf("out = %q, err = %v", out, err)
	}
	waitGone(t, gone)
}

func TestLogsFollowOutlivesIdleAndEndsWithConsumer(t *testing.T) {
	shortLogLimits(t)
	c, gone := hungLogEngine(t, "one\ntwo\nthree\n", true)
	ctx, cancel := context.WithCancel(context.Background())
	lines, errs := c.Logs(ctx, "x", true, time.Time{})
	<-lines
	select {
	case <-gone:
		t.Fatal("follow closed while the consumer was still there")
	case <-time.After(500 * time.Millisecond):
	}
	cancel() // two lines are still unread: the consumer walked away
	waitGone(t, gone)
	drain(t, lines)
	if err := <-errs; err != nil {
		t.Fatalf("err = %v", err)
	}
}

func ttyLogEngine(t *testing.T, body string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/json") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Config":{"Tty":true}}`))
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	cli, err := client.NewClientWithOpts(client.WithHost("tcp://"+strings.TrimPrefix(srv.URL, "http://")), client.WithVersion("1.45"))
	if err != nil {
		t.Fatal(err)
	}
	return &Client{cli: cli}
}

func TestLogsReadsRawTerminalOutput(t *testing.T) {
	lines, errs := ttyLogEngine(t, "2026-01-02T03:04:05.000000006Z [I] ready\r\n2026-01-02T03:04:06Z two\r\n").Logs(context.Background(), "x", false, time.Time{})
	var got []string
	for l := range lines {
		if l.Timestamp.IsZero() {
			t.Errorf("no timestamp on %+v", l)
		}
		got = append(got, l.Stream+":"+l.Message)
	}
	if err := <-errs; err != nil || strings.Join(got, "|") != "stdout:[I] ready|stdout:two" {
		t.Fatalf("got %q, err = %v", got, err)
	}
}

func TestTailLogsReadsRawTerminalOutput(t *testing.T) {
	line := "[I 2026] server ready\n"
	for name, body := range map[string]string{"short": line, "over the cap": strings.Repeat(line, maxTailBytes/len(line)+10)} {
		t.Run(name, func(t *testing.T) {
			out, err := ttyLogEngine(t, body).TailLogs(context.Background(), "x", 5)
			if want := body[:min(len(body), maxTailBytes)]; err != nil || out != want {
				t.Fatalf("got %d bytes, want %d, err = %v", len(out), len(want), err)
			}
		})
	}
}
