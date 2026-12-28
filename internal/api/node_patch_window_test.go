package api

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type fakeWindows struct {
	patchWindowStore
	rows []store.PatchWindow
}

func (f *fakeWindows) ListPatchWindows(context.Context) ([]store.PatchWindow, error) {
	return append([]store.PatchWindow{}, f.rows...), nil
}

func (f *fakeWindows) RecordPatchWindowRun(_ context.Context, w store.PatchWindow) error {
	for i := range f.rows {
		if f.rows[i].NodeID == w.NodeID {
			f.rows[i] = w
		}
	}
	return nil
}

func TestRunDuePatchWindowsOnceAndStopsOnFailure(t *testing.T) {
	now := time.Date(2026, 1, 4, 3, 10, 0, 0, time.UTC)
	window := func(id string) store.PatchWindow {
		return store.PatchWindow{NodeID: id, Weekdays: []time.Weekday{time.Sunday}, StartHour: 3, Hours: 1, Timezone: "UTC"}
	}
	s := &fakeWindows{rows: []store.PatchWindow{window("a"), window("b")}}
	rt := &Router{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	var ran []string
	run := func(_ context.Context, w store.PatchWindow) (string, string) {
		ran = append(ran, w.NodeID)
		return patchWindowFailed, "boom"
	}
	rt.runDuePatchWindows(context.Background(), s, now, run)
	rt.runDuePatchWindows(context.Background(), s, now.Add(time.Minute), run)
	if len(ran) != 1 || ran[0] != "a" || s.rows[1].LastStatus != patchWindowSkipped {
		t.Fatalf("ran %v, second %+v", ran, s.rows[1])
	}
}
