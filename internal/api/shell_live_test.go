package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// The client wait and the server ceiling are one number; this stops them drifting.
func TestShellLiveClientWaitMatchesWeb(t *testing.T) {
	src, err := os.ReadFile("../../web/src/lib/shellLive.ts")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`DEFAULT_TIMEOUT_MS = (\d+)`).FindSubmatch(src)
	if m == nil {
		t.Fatal("DEFAULT_TIMEOUT_MS not found")
	}
	ms, _ := strconv.Atoi(string(m[1]))
	if time.Duration(ms)*time.Millisecond != runtimesettings.ShellLiveClientWait {
		t.Fatalf("web waits %dms, server assumes %s", ms, runtimesettings.ShellLiveClientWait)
	}
	if runtimesettings.ShellLiveSectionTimeoutMax >= runtimesettings.ShellLiveClientWait {
		t.Fatal("entry ceiling must stay under the client wait")
	}
}

func TestShellLiveSkipsTimedOutPath(t *testing.T) {
	var hits atomic.Int32
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() == "/api/v1/domains" {
			hits.Add(1)
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	})
	now := time.Unix(1000, 0)
	s := &shellLive{
		inner:    inner,
		timeout:  func(*http.Request) time.Duration { return 30 * time.Millisecond },
		slowSkip: func(*http.Request) time.Duration { return time.Minute },
		now:      func() time.Time { return now },
	}
	call := func() {
		s.handle(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/shell/live", nil))
	}
	call()
	call()
	if hits.Load() != 1 {
		t.Fatalf("slow path ran %d times, want 1 inside the skip window", hits.Load())
	}
	now = now.Add(2 * time.Minute)
	call()
	if hits.Load() != 2 {
		t.Fatalf("slow path ran %d times after the window, want 2", hits.Load())
	}
}
