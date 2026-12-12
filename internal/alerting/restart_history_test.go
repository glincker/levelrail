package alerting

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type fakeRestartHistory struct{ got []store.RestartEvent }

func (f *fakeRestartHistory) RecordRestartEvent(_ context.Context, e store.RestartEvent) error {
	f.got = append(f.got, e)
	return nil
}

func TestRestartHistoryCarriesExit(t *testing.T) {
	h := &fakeRestartHistory{}
	tr := NewRestartTracker().WithHistory(h, nil)
	now := time.Now()
	tr.Observe("service:web", "web-a", now)
	tr.noteOOM("web-a", now)
	tr.noteExit("web-a", now, 137, true)
	tr.Observe("service:web", "web-a", now.Add(time.Second))
	if len(h.got) != 1 || !h.got[0].OOMKilled || h.got[0].ExitCode == nil || *h.got[0].ExitCode != 137 {
		t.Fatalf("history = %+v", h.got)
	}

	// An intentional stop is forgotten, so waking is not a restart.
	tr.noteExit("web-a", now, 143, true)
	tr.Forget("web-a")
	tr.Observe("service:web", "web-a", now.Add(2*time.Second))
	if len(h.got) != 1 {
		t.Fatalf("history after forget = %+v", h.got)
	}

	// A fresh tracker still records a crash it saw end and start.
	fresh := NewRestartTracker().WithHistory(h, nil)
	fresh.noteExit("web-a", now, 1, true)
	fresh.Observe("service:web", "web-a", now.Add(3*time.Second))
	if len(h.got) != 2 || h.got[1].OOMKilled || *h.got[1].ExitCode != 1 {
		t.Fatalf("history after control plane restart = %+v", h.got)
	}
}
