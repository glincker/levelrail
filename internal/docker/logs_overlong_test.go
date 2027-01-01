package docker

import (
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/client"
)

func TestLogsCutsAnOverlongLineAndCarriesOn(t *testing.T) {
	frame := func(stream byte, s string) []byte {
		h := []byte{stream, 0, 0, 0, 0, 0, 0, 0}
		binary.BigEndian.PutUint32(h[4:], uint32(len(s))) //nolint:gosec // test frames are far below 4 GiB
		return append(h, s...)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/json") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Config":{}}`))
			return
		}
		for range 128 {
			_, _ = w.Write(frame(1, strings.Repeat("a", 16<<10)))
		}
		_, _ = w.Write(frame(1, "\nafter\n"))
		_, _ = w.Write(frame(2, "err\n"))
	}))
	t.Cleanup(srv.Close)
	cli, err := client.New(client.WithHost("tcp://"+strings.TrimPrefix(srv.URL, "http://")), client.WithAPIVersion("1.47"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	lines, errs := (&Client{cli: cli}).Logs(ctx, "c1", false, time.Time{})
	got := map[string]int{}
	for l := range lines {
		got[l.Message]++
	}
	for err := range errs {
		t.Fatal(err)
	}
	long := strings.Repeat("a", defaultLogMaxLine) + truncatedMark
	if len(got) != 3 || got[long] != 1 || got["after"] != 1 || got["err"] != 1 {
		t.Fatalf("got %d distinct lines, long=%d after=%d err=%d", len(got), got[long], got["after"], got["err"])
	}
}
