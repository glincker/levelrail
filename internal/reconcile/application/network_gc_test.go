package application

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestClassifyNetworks(t *testing.T) {
	now := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)
	old := now.Add(-time.Hour)
	own := map[string]string{appspec.InstanceLabelKey: "me"}
	other := map[string]string{appspec.InstanceLabelKey: "them"}
	apps := []store.App{{ID: "live"}}
	kept := map[string]bool{"p-net-1": true}
	composeNet := func(instance, app string) map[string]string {
		l := map[string]string{docker.OwnerKindLabelKey(appspec.InstanceLabelKey): "app", docker.OwnerNameLabelKey(appspec.InstanceLabelKey): app}
		if instance != "" {
			l[appspec.InstanceLabelKey] = instance
		}
		return l
	}
	tests := []struct {
		name     string
		d        docker.NetworkDetail
		apps     []store.App
		want     string
		removed  bool
		orphaned bool
	}{
		{"owner exists", docker.NetworkDetail{Name: "p-app-live", Labels: own, Created: old}, apps, NetworkKeepOwned, false, false},
		{"orphan removable", docker.NetworkDetail{Name: "p-app-gone", Labels: own, Created: old}, apps, NetworkRemovable, true, true},
		{"orphan in use", docker.NetworkDetail{Name: "p-app-gone", Labels: own, Created: old, Attached: 1}, apps, NetworkKeepInUse, false, true},
		{"orphan within grace", docker.NetworkDetail{Name: "p-app-gone", Labels: own, Created: now.Add(-time.Minute)}, apps, NetworkKeepGrace, false, true},
		{"foreign instance", docker.NetworkDetail{Name: "p-app-gone", Labels: other, Created: old}, apps, NetworkKeepForeign, false, false},
		{"unlabeled never removable", docker.NetworkDetail{Name: "p-app-gone", Created: old}, apps, NetworkKeepUnlabeled, false, true},
		{"unlabeled, empty store", docker.NetworkDetail{Name: "p-app-gone", Created: old}, nil, NetworkKeepUnlabeled, false, true},
		{"compose network, owner exists", docker.NetworkDetail{Name: "p-net-1", Labels: composeNet("me", "live"), Created: old}, apps, NetworkKeepOwned, false, false},
		{"compose network, undeclared", docker.NetworkDetail{Name: "p-net-2", Labels: composeNet("me", "live"), Created: old}, apps, NetworkRemovable, true, true},
		{"compose network, undeclared in use", docker.NetworkDetail{Name: "p-net-2", Labels: composeNet("me", "live"), Created: old, Attached: 1}, apps, NetworkKeepInUse, false, true},
		{"compose network, undeclared within grace", docker.NetworkDetail{Name: "p-net-2", Labels: composeNet("me", "live"), Created: now}, apps, NetworkKeepGrace, false, true},
		{"compose network, undeclared foreign", docker.NetworkDetail{Name: "p-net-2", Labels: composeNet("them", "live"), Created: old}, apps, NetworkKeepForeign, false, false},
		{"compose network, orphan", docker.NetworkDetail{Name: "p-net-1", Labels: composeNet("me", "gone"), Created: old}, apps, NetworkRemovable, true, true},
		{"compose network, orphan in use", docker.NetworkDetail{Name: "p-net-1", Labels: composeNet("me", "gone"), Created: old, Attached: 1}, apps, NetworkKeepInUse, false, true},
		{"compose network, foreign", docker.NetworkDetail{Name: "p-net-1", Labels: composeNet("them", "gone"), Created: old}, apps, NetworkKeepForeign, false, false},
		{"compose network, no instance", docker.NetworkDetail{Name: "p-net-1", Labels: composeNet("", "gone"), Created: old}, apps, NetworkKeepUnlabeled, false, true},
		{"compose network, unknown owner", docker.NetworkDetail{Name: "p-net-1", Labels: own, Created: old}, apps, NetworkKeepUnlabeled, false, true},
		{"not our pattern", docker.NetworkDetail{Name: "other-app-gone", Created: old}, apps, "", false, false},
	}
	for _, tc := range tests {
		got := ClassifyNetworks("p", "me", []docker.NetworkDetail{tc.d}, tc.apps, kept, now, 10*time.Minute)
		if tc.want == "" {
			if len(got) != 0 {
				t.Errorf("%s: want skipped", tc.name)
			}
			continue
		}
		if len(got) != 1 || got[0].Reason != tc.want || got[0].Removable != tc.removed || got[0].Orphaned != tc.orphaned {
			t.Errorf("%s: got %+v", tc.name, got)
		}
	}
}

type adminRuntime struct {
	*fakeRuntime
	details []docker.NetworkDetail
	removed []string
	failOn  string
}

func (r *adminRuntime) DescribeNetworks(context.Context, string) ([]docker.NetworkDetail, error) {
	return r.details, nil
}

func (r *adminRuntime) RemoveNetworkIfEmpty(_ context.Context, name string) (bool, error) {
	if name == r.failOn {
		return false, errors.New("boom")
	}
	r.removed = append(r.removed, name)
	return true, nil
}

func (r *adminRuntime) NetworkPoolUsage(context.Context) (docker.PoolUsage, error) {
	return docker.PoolUsage{}, nil
}

func TestNetworkCleanupGCNeverTouchesForeignOrInUse(t *testing.T) {
	old := time.Now().Add(-time.Hour)
	own := map[string]string{appspec.InstanceLabelKey: "me"}
	rt := &adminRuntime{fakeRuntime: newFakeRuntime(0), details: []docker.NetworkDetail{
		{Name: "p-app-live", Labels: own, Created: old},
		{Name: "p-app-gone", Labels: own, Created: old},
		{Name: "p-app-busy", Labels: own, Created: old, Attached: 2},
		{Name: "p-app-theirs", Labels: map[string]string{appspec.InstanceLabelKey: "them"}, Created: old},
		{Name: "p-app-fresh", Labels: own, Created: time.Now()},
	}}
	c := NewNetworkCleanupController(&fakeAppLister{apps: []store.App{{ID: "live"}}}, rt, "p", "me")
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(rt.removed) != 1 || rt.removed[0] != "p-app-gone" {
		t.Fatalf("removed %v, want only p-app-gone", rt.removed)
	}
}

func TestCreateFailureReasonPoolExhausted(t *testing.T) {
	err := errors.Join(errors.New("ensure network"), &docker.PoolExhaustedError{Pool: "10.88.0.0/14", InUse: 1024, Capacity: 1024})
	if got := createFailureReason(err); got != "NetworkPoolExhausted" {
		t.Fatalf("reason %q", got)
	}
}

type selectiveAdminRuntime struct {
	*adminRuntime
	inspected []string
}

func (r *selectiveAdminRuntime) DescribeNetworksSelective(_ context.Context, prefix string, needAttached func(string, map[string]string) bool) ([]docker.NetworkDetail, error) {
	for _, d := range r.details {
		if strings.HasPrefix(d.Name, prefix) && needAttached(d.Name, d.Labels) {
			r.inspected = append(r.inspected, d.Name)
		}
	}
	return r.details, nil
}

func TestNetworkCleanupInspectsOnlyOrphansOfThisInstance(t *testing.T) {
	old := time.Now().Add(-time.Hour)
	own := map[string]string{appspec.InstanceLabelKey: "me"}
	rt := &selectiveAdminRuntime{adminRuntime: &adminRuntime{fakeRuntime: newFakeRuntime(0), details: []docker.NetworkDetail{
		{Name: "p-app-live", Labels: own, Created: old},
		{Name: "p-app-live2", Labels: own, Created: old},
		{Name: "p-app-gone", Labels: own, Created: old},
		{Name: "p-app-theirs", Labels: map[string]string{appspec.InstanceLabelKey: "them"}, Created: old},
	}}}
	c := NewNetworkCleanupController(&fakeAppLister{apps: []store.App{{ID: "live"}, {ID: "live2"}}}, rt, "p", "me")
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(rt.inspected) != 1 || rt.inspected[0] != "p-app-gone" {
		t.Errorf("inspected %v, want only the orphan p-app-gone", rt.inspected)
	}
	if len(rt.removed) != 1 || rt.removed[0] != "p-app-gone" {
		t.Errorf("removed %v, want only p-app-gone", rt.removed)
	}
}

// An edited subnet leaves the old network behind: it goes once nothing declares or needs it.
func TestNetworkCleanupCollectsUndeclaredComposeNetworks(t *testing.T) {
	ctx := context.Background()
	svc := networkedService("app:1", "")
	declared := userNetworkName("p", "shop", svc.Runtime.Networks[0])
	labels := (&Controller{instanceID: "me"}).userNetwork("shop", svc.Runtime.Networks[0]).Labels
	old := time.Now().Add(-time.Hour)
	rt := &selectiveAdminRuntime{adminRuntime: &adminRuntime{fakeRuntime: newFakeRuntime(0), details: []docker.NetworkDetail{
		{Name: declared, Labels: labels, Created: old},
		{Name: "p-net-old", Labels: labels, Created: old},
		{Name: "p-net-stopped", Labels: labels, Created: old},
	}}}
	rt.containers["web-1"] = &docker.ContainerState{ID: "c1", Name: "web-1", Networks: []docker.ContainerNetwork{{Name: "p-net-stopped"}}}
	apps := &fakeAppLister{apps: []store.App{{ID: "shop"}}, services: []store.DesiredService{*svc}, servicesErr: errors.New("db down")}
	c := NewNetworkCleanupController(apps, rt, "p", "me")
	if _, err := c.Reconcile(ctx); err == nil || len(rt.removed) != 0 {
		t.Fatalf("error = %v, removed %v, want a failed pass that removes nothing", err, rt.removed)
	}
	apps.servicesErr = nil
	if _, err := c.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rt.removed, []string{"p-net-old"}) {
		t.Errorf("removed %v, want only p-net-old", rt.removed)
	}
	if slices.Contains(rt.inspected, declared) || !slices.Contains(rt.inspected, "p-net-old") {
		t.Errorf("inspected %v, want the undeclared networks only", rt.inspected)
	}
}

func TestNetworkCleanupRemovesNothingWhileHeld(t *testing.T) {
	own := map[string]string{appspec.InstanceLabelKey: "me"}
	admin := &adminRuntime{fakeRuntime: newFakeRuntime(0), details: []docker.NetworkDetail{{Name: "p-app-gone", Labels: own, Created: time.Now().Add(-time.Hour)}}}
	plain := newFakeRuntime(0)
	plain.networks["p-app-gone"] = "net-1"
	why := "a restore waits"
	for i := range 2 {
		for _, c := range []*NetworkCleanupController{
			NewNetworkCleanupController(&fakeAppLister{apps: []store.App{{ID: "live"}}}, admin, "p", "me"),
			NewNetworkCleanupController(&fakeAppLister{apps: []store.App{{ID: "live"}}}, plain, "p", ""),
		} {
			if _, err := c.WithHold(func() string { return why }).Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		// The first round is held, the second one is not.
		if len(admin.removed) != i || len(plain.removedNetworks) != i {
			t.Fatalf("round %d: removed %v and %v", i, admin.removed, plain.removedNetworks)
		}
		why = ""
	}
}
