package api

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestNetworkDeviceAttention(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	at := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	for _, d := range []store.NetworkDevice{
		{ID: "dev_ended", Address: "10.0.0.1", Status: store.NetworkDeviceOnline, CertExpiresAt: at(-time.Hour)},
		{ID: "dev_soon", Address: "10.0.0.2", Status: store.NetworkDeviceOnline, CertExpiresAt: at(48 * time.Hour)},
		{ID: "dev_fine", Address: "10.0.0.3", Status: store.NetworkDeviceOnline, CertExpiresAt: at(365 * 24 * time.Hour)},
		{ID: "dev_down", Address: "10.0.0.4", Status: store.NetworkDeviceOffline, LastOnlineAt: at(-time.Hour)},
		{ID: "dev_blip", Address: "10.0.0.5", Status: store.NetworkDeviceOffline, LastOnlineAt: at(-time.Minute)},
	} {
		d.Name, d.Kind, d.CreatedAt, d.UpdatedAt = d.ID, "router", at(0), at(0)
		if err := f.db.CreateNetworkDevice(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	req := authedRequest(t, loginTestSession(t, f.rt, f.db), http.MethodGet, "/api/v1/attention/feed", "")
	var got []string
	for _, it := range f.rt.networkDeviceAttentionItems(req, []string{AbilityRead}, now) {
		got = append(got, it.Kind+" "+it.Params["device"])
	}
	slices.Sort(got)
	want := []string{kindDeviceCert + " dev_ended", kindDeviceCert + " dev_soon", kindDeviceOffline + " dev_down"}
	if !slices.Equal(got, want) {
		t.Fatalf("items = %v, want %v", got, want)
	}
	if items := f.rt.networkDeviceAttentionItems(req, nil, now); len(items) != 0 {
		t.Fatalf("items without read = %v", items)
	}
}

func TestNetworkDeviceAttention_HiddenFromTeamCallers(t *testing.T) {
	f := newTeamFixture(t)
	at := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	d := store.NetworkDevice{ID: "dev_down", Name: "dev_down", Kind: "router", Address: "10.0.0.4",
		Status: store.NetworkDeviceOffline, LastOnlineAt: at, CreatedAt: at, UpdatedAt: at}
	if err := f.db.CreateNetworkDevice(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	items := fetchFeed(t, f.rt, authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodGet, "/api/v1/attention/feed", ""))
	if got := rowsOfKind(items, kindDeviceOffline); len(got) != 0 {
		t.Fatalf("team caller sees instance devices: %+v", got)
	}
}
