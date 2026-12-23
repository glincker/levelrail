package nodemove

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type logicalFake struct {
	*fakeExec
	restoreErr error
	trace      []string
}

func (f *logicalFake) log(s string) { f.trace = append(f.trace, s) }

func (f *logicalFake) Method(context.Context, store.NodeMove) (string, error) {
	return MethodLogical, nil
}

func (f *logicalFake) Clients(context.Context, store.NodeMove) ([]string, error) {
	return []string{"web"}, nil
}

func (f *logicalFake) PauseClients(_ context.Context, a []string) error {
	f.log("pause " + strings.Join(a, ","))
	return nil
}

func (f *logicalFake) ResumeClients(_ context.Context, a []string) error {
	f.log("resume " + strings.Join(a, ","))
	return nil
}

func (f *logicalFake) DumpSource(context.Context, store.NodeMove) error { f.log("dump"); return nil }

func (f *logicalFake) SetAside(context.Context, store.NodeMove) (string, error) { return "", nil }

func (f *logicalFake) WipeTarget(context.Context, store.NodeMove) error { return nil }

func (f *logicalFake) RestoreTarget(context.Context, store.NodeMove) error {
	f.log("restore")
	return f.restoreErr
}

func (f *logicalFake) DiscardDump(store.NodeMove) { f.log("discard") }

func TestLogicalMovePhases(t *testing.T) {
	tests := []struct {
		name       string
		restoreErr error
		status     string
	}{
		{"verified restore succeeds", nil, store.NodeMoveStatusSucceeded},
		{"failed restore rolls back", Permanent(errors.New("counts differ")), store.NodeMoveStatusRolledBack},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &logicalFake{fakeExec: newFakeExec(), restoreErr: tt.restoreErr}
			r := &Runner{exec: f, cfg: Config{MaxAttempts: 1, VerifyTimeout: 1}, now: time.Now}
			m := store.NodeMove{Kind: store.NodeMoveKindDatabase, Resource: "pg", FromNodeID: "a", ToNodeID: "b", Stateful: true, Volumes: []string{"v"}, Phase: PhasePreflight, Status: store.NodeMoveStatusRunning}
			for i := 0; i < 20 && m.Status == store.NodeMoveStatusRunning; i++ {
				r.step(context.Background(), &m)
			}
			if m.Status != tt.status {
				t.Fatalf("status = %s, error %q", m.Status, m.Error)
			}
			want := "pause web|dump|restore|resume web|discard"
			if got := strings.Join(f.trace, "|"); got != want {
				t.Fatalf("trace = %s, want %s", got, want)
			}
			for _, c := range f.calls {
				if strings.HasPrefix(c, "copy") {
					t.Fatalf("volume copied on a logical move: %v", f.calls)
				}
			}
		})
	}
}

func TestStoredRawCopyIsStoppedWhenItIsNoLongerSafe(t *testing.T) {
	f := &logicalFake{fakeExec: newFakeExec()}
	r := &Runner{exec: f, cfg: Config{MaxAttempts: 3, VerifyTimeout: 1}, now: time.Now}
	m := store.NodeMove{Kind: store.NodeMoveKindDatabase, Resource: "pg", FromNodeID: "a", ToNodeID: "b", Stateful: true, Volumes: []string{"v"}, Phase: PhaseCopyVolumes, Status: store.NodeMoveStatusRunning}
	r.step(context.Background(), &m)
	if m.Phase != PhaseRollback || strings.Contains(strings.Join(f.calls, "|"), "copy") {
		t.Fatalf("phase = %s, calls %v, want a rollback and no copy", m.Phase, f.calls)
	}
}
