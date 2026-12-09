package ingress

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestRemoteDials_SharedAcrossControllersAndPruned(t *testing.T) {
	age := time.Hour
	shared := NewRemoteDials(func() time.Duration { return age })
	svc := store.DesiredService{Name: "web", NodeID: "n1"}
	New(nil, nil, nil, WithRemoteDials(shared)).rememberRemoteDial(svc, "10.0.0.2:8000")
	next := New(nil, nil, nil, WithRemoteDials(shared))

	if got, _, ok := next.lastRemoteDial(svc); !ok || got != "10.0.0.2:8000" {
		t.Fatalf("next pass got %q ok=%v, want the saved backend", got, ok)
	}
	if _, _, ok := next.lastRemoteDial(store.DesiredService{Name: "web", NodeID: "n2"}); ok {
		t.Fatal("a moved app reused its old address")
	}
	for name, changed := range map[string]store.DesiredService{
		"redeployed": {Name: "web", NodeID: "n1", Image: "app:2"},
		"port":       {Name: "web", NodeID: "n1", Port: 9000},
		"restarted":  {Name: "web", NodeID: "n1", RestartNonce: "2"},
	} {
		if _, _, ok := next.lastRemoteDial(changed); ok {
			t.Errorf("%s app reused its old address", name)
		}
	}
	age = -time.Second
	if _, _, ok := next.lastRemoteDial(svc); ok {
		t.Fatal("an address past its age limit was reused")
	}
	age = time.Hour
	for name, services := range map[string][]store.DesiredService{
		"deleted":   nil,
		"suspended": {{Name: "web", NodeID: "n1", Suspended: true}},
		"local":     {{Name: "web"}},
	} {
		next.rememberRemoteDial(svc, "10.0.0.2:8000")
		shared.keep(services)
		if _, _, ok := next.lastRemoteDial(svc); ok {
			t.Errorf("%s app kept its address", name)
		}
	}
}
