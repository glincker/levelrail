package application

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type fakeLostImages struct {
	verdict LostImageVerdict
	calls   int
}

func (f *fakeLostImages) BuiltImageLost(context.Context, store.DesiredService) LostImageVerdict {
	f.calls++
	return f.verdict
}

func lostImageController(desired *store.DesiredService, ids map[string]string, h *fakeLostImages) (*Controller, *digestRuntime, *fakeRollouts) {
	rt := newDigestRuntime(ids)
	rec := &fakeRollouts{}
	c := New("demo", &fakeStore{svc: desired}, rt, WithRolloutRecorder(rec),
		WithLostImageHandler(func() LostImageHandler { return h }))
	return c, rt, rec
}

func TestBuiltImageMissingIsNotAPullFailure(t *testing.T) {
	desired := &store.DesiredService{Name: "demo", Image: "demo:4f1c2b9", ImageID: "sha256:built", ImageIDRef: "demo:4f1c2b9", Port: 80}
	h := &fakeLostImages{verdict: LostImageVerdict{BuiltHere: true, Next: "A rebuild of commit 4f1c2b9 was queued as deploy da_2"}}
	c, rt, rec := lostImageController(desired, map[string]string{}, h)

	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want the lost image")
	}
	cond := conditionOf(t, result)
	if cond.Reason != ReasonBuiltImageMissing {
		t.Fatalf("reason = %q, want %q", cond.Reason, ReasonBuiltImageMissing)
	}
	for _, want := range []string{"no longer on this server, something removed it", "rebuild of commit 4f1c2b9 was queued"} {
		if !strings.Contains(cond.Message, want) {
			t.Errorf("message %q lacks %q", cond.Message, want)
		}
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0: a local build must not be pulled", rt.createCalls)
	}
	if len(rec.failed) != 1 || !strings.Contains(rec.failed[0], "no longer on this server") {
		t.Errorf("attempt failure = %v, want the plain lost image message", rec.failed)
	}
}

func TestBuiltImageCheckKeepsPullPathOtherwise(t *testing.T) {
	for _, tc := range []struct {
		name      string
		desired   store.DesiredService
		ids       map[string]string
		verdict   LostImageVerdict
		wantCalls int
	}{
		{"registry image with no local build id", store.DesiredService{Name: "demo", Image: "ghcr.io/acme/demo:bad", Port: 80}, map[string]string{}, LostImageVerdict{BuiltHere: true}, 0},
		{"built image still present", store.DesiredService{Name: "demo", Image: "demo:abc", ImageID: "sha256:x", ImageIDRef: "demo:abc", Port: 80}, map[string]string{"demo:abc": "sha256:x"}, LostImageVerdict{BuiltHere: true}, 0},
		{"no stored build proves it", store.DesiredService{Name: "demo", Image: "demo:abc", ImageID: "sha256:x", ImageIDRef: "demo:abc", Port: 80}, map[string]string{}, LostImageVerdict{}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			desired := tc.desired
			h := &fakeLostImages{verdict: tc.verdict}
			c, rt, _ := lostImageController(&desired, tc.ids, h)
			result, _ := c.Reconcile(context.Background())
			if r := conditionOf(t, result).Reason; r == ReasonBuiltImageMissing {
				t.Fatalf("reason = %q, want the ordinary path", r)
			}
			if h.calls != tc.wantCalls {
				t.Errorf("handler calls = %d, want %d", h.calls, tc.wantCalls)
			}
			if rt.createCalls != 1 {
				t.Errorf("createCalls = %d, want 1: the ordinary create and pull path", rt.createCalls)
			}
		})
	}
}
