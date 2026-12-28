package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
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

func sundayWindow(id string) store.PatchWindow {
	return store.PatchWindow{NodeID: id, Weekdays: []time.Weekday{time.Sunday}, StartHour: 3, Hours: 1, Timezone: "UTC"}
}

func TestRunDuePatchWindowsRetriesABusyServer(t *testing.T) {
	now := time.Date(2026, 1, 4, 3, 10, 0, 0, time.UTC)
	s := &fakeWindows{rows: []store.PatchWindow{sundayWindow("a"), sundayWindow("b")}}
	rt := &Router{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	offline, ran := true, []string{}
	run := func(_ context.Context, w store.PatchWindow) (string, string) {
		ran = append(ran, w.NodeID)
		if w.NodeID == "a" && offline {
			return patchWindowWaiting, "the server is not reachable"
		}
		return patchWindowOK, ""
	}
	clock := func() time.Time { return now }
	rt.runDuePatchWindows(context.Background(), s, clock, run)
	if s.rows[1].LastStatus != patchWindowOK || patchWindowMissed(s.rows[0], now) || !patchWindowMissed(s.rows[0], now.Add(time.Hour)) {
		t.Fatalf("rows = %+v", s.rows)
	}
	offline = false
	rt.runDuePatchWindows(context.Background(), s, clock, run)
	if !slices.Equal(ran, []string{"a", "b", "a"}) || s.rows[0].LastStatus != patchWindowOK {
		t.Fatalf("ran %v, first %+v", ran, s.rows[0])
	}
}

func TestRunDuePatchWindowsStopsWhenTheWindowCloses(t *testing.T) {
	now := time.Date(2026, 1, 4, 3, 10, 0, 0, time.UTC)
	s := &fakeWindows{rows: []store.PatchWindow{sundayWindow("a"), sundayWindow("b")}}
	rt := &Router{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	var ran []string
	rt.runDuePatchWindows(context.Background(), s, func() time.Time { return now }, func(_ context.Context, w store.PatchWindow) (string, string) {
		ran = append(ran, w.NodeID)
		now = now.Add(time.Hour)
		return patchWindowOK, ""
	})
	if len(ran) != 1 || s.rows[1].LastStatus != patchWindowSkipped || !patchWindowMissed(s.rows[1], now) {
		t.Fatalf("ran %v, second %+v", ran, s.rows[1])
	}
}

func TestPatchRebootNeedsAnOpenWindow(t *testing.T) {
	rt, _, fake := patchTestRouter(t)
	open := false
	ctx := withRebootAllowed(context.Background(), func() bool { return open })
	run := nodePatchRun{NodeID: "local", RebootIfRequired: true}
	rt.maybeRebootAfterPatch(ctx, rt.patcher(), &run)
	if run.RebootScheduled || fake.callContaining(patchBinShutdown) {
		t.Fatalf("rebooted after the window: %+v", run)
	}
	open = true
	rt.maybeRebootAfterPatch(ctx, rt.patcher(), &run)
	if !run.RebootScheduled {
		t.Fatalf("run = %+v", run)
	}
}

func TestPatchWindowRunWaitsForADeploy(t *testing.T) {
	rt, _, fake := patchTestRouter(t)
	rt.patcher().busy["other"] = true
	if status, detail := rt.patchWindowRun(context.Background(), sundayWindow("local")); status != patchWindowWaiting || len(fake.calls) != 0 {
		t.Fatalf("status = %q %q, calls = %v", status, detail, fake.calls)
	}
}

func TestPatchWindowAttentionNamesMissedServers(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for _, id := range []string{NodeGuardrailLocalID, "gone"} {
		w := sundayWindow(id)
		if err := db.SavePatchWindow(ctx, w); err != nil {
			t.Fatal(err)
		}
		w.LastStatus, w.LastDetail = patchWindowFailed, "apt failed"
		if err := db.RecordPatchWindowRun(ctx, w); err != nil {
			t.Fatal(err)
		}
	}
	req := asInstanceCaller(httptest.NewRequest(http.MethodGet, "/api/v1/attention", nil))
	if got := rt.patchWindowAttentionItems(req, []string{AbilityRead}, time.Now()); got != nil {
		t.Fatalf("read only caller got %+v", got)
	}
	got := rt.patchWindowAttentionItems(req, []string{AbilityRoot}, time.Now())
	if len(got) != 1 || got[0].Subject != NodeGuardrailLocalID || got[0].Params["reason"] != "apt failed" {
		t.Fatalf("items = %+v", got)
	}
}

func TestRunDuePatchWindowsOnceAndStopsOnFailure(t *testing.T) {
	now := time.Date(2026, 1, 4, 3, 10, 0, 0, time.UTC)
	s := &fakeWindows{rows: []store.PatchWindow{sundayWindow("a"), sundayWindow("b")}}
	rt := &Router{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	var ran []string
	run := func(_ context.Context, w store.PatchWindow) (string, string) {
		ran = append(ran, w.NodeID)
		return patchWindowFailed, "boom"
	}
	rt.runDuePatchWindows(context.Background(), s, func() time.Time { return now }, run)
	rt.runDuePatchWindows(context.Background(), s, func() time.Time { return now.Add(time.Minute) }, run)
	if len(ran) != 1 || ran[0] != "a" || s.rows[1].LastStatus != patchWindowSkipped {
		t.Fatalf("ran %v, second %+v", ran, s.rows[1])
	}
}
