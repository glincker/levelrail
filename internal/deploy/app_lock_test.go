package deploy

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type appLockFake struct {
	held string
	lock *store.AppProtection
	err  error
}

func (appLockFake) ListDeployFreezeWindows(context.Context, ...string) ([]store.DeployFreezeWindow, error) {
	return nil, nil
}

func (f appLockFake) GetAppProtection(context.Context, string) (*store.AppProtection, error) {
	return f.lock, f.err
}

func (appLockFake) SaveDeployAttempt(context.Context, store.DeployAttempt) error { return nil }

func (f appLockFake) ListHeldDeployAttempts(context.Context) ([]store.DeployAttempt, error) {
	return []store.DeployAttempt{{ID: "dep_1", ServiceName: "web", HeldRequest: f.held}}, nil
}

func (appLockFake) TransitionDeployAttempt(context.Context, string, string, string, string) (bool, error) {
	return true, nil
}

func TestReleaseDueKeepsDeployOfProtectedApp(t *testing.T) {
	for name, tc := range map[string]struct {
		fake appLockFake
		want int
	}{
		"open":       {appLockFake{}, 1},
		"protected":  {appLockFake{lock: &store.AppProtection{Reason: "demo week"}}, 0},
		"unreadable": {appLockFake{err: errors.New("disk gone")}, 0},
		"lost image": {appLockFake{held: `{"kind":"git","lost_image":true}`, lock: &store.AppProtection{Reason: "demo week"}}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			ran := 0
			if tc.fake.held == "" {
				tc.fake.held = `{"kind":"git"}`
			}
			handler := func(context.Context, store.DeployAttempt, HeldRequest) error { ran++; return nil }
			r := Releaser{Store: tc.fake, Freeze: tc.fake, Handlers: map[string]ReleaseHandler{HeldKindGit: handler}}
			if _, err := r.ReleaseDue(context.Background()); err != nil || ran != tc.want {
				t.Fatalf("replayed %d, %v, want %d", ran, err, tc.want)
			}
		})
	}
}
