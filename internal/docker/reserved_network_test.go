package docker

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	dockernetwork "github.com/moby/moby/api/types/network"
	dockerclient "github.com/moby/moby/client"
)

func TestReservedNetworkRefusesOthers(t *testing.T) {
	name := ReservedNetworkName("levelrail-cloudflared")
	if name != "levelrail-cloudflared-edge" {
		t.Fatalf("name = %q", name)
	}
	c := fakeDockerClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/networks/") || r.Method != http.MethodGet {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		jsonOK(w, dockernetwork.Inspect{Name: name})
	})
	ctx := context.Background()
	for _, ref := range []string{name, "0123456789ab"} {
		if err := c.NetworkConnect(ctx, ref, "app"); !errors.Is(err, ErrReservedNetwork) {
			t.Errorf("connect %q: %v", ref, err)
		}
	}
	for _, spec := range []ContainerSpec{
		{Name: "a", NetworkMode: name},
		{Name: "b", Network: &NetworkAttachment{Name: name}},
	} {
		if _, err := c.Create(ctx, spec); !errors.Is(err, ErrReservedNetwork) {
			t.Errorf("create %q: %v", spec.Name, err)
		}
	}
}

func TestEnsureReservedNetworkDisablesICC(t *testing.T) {
	var created dockerclient.NetworkCreateOptions
	exists := false
	c := fakeDockerClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/networks/create"):
			_ = json.NewDecoder(r.Body).Decode(&created)
			exists = true
			jsonOK(w, dockernetwork.CreateResponse{ID: "n1"})
		case strings.HasSuffix(r.URL.Path, "/networks"):
			jsonOK(w, []dockernetwork.Summary{})
		case strings.Contains(r.URL.Path, "/networks/") && exists:
			jsonOK(w, dockernetwork.Inspect{Network: dockernetwork.Network{ID: "n1", Options: created.Options,
				IPAM: dockernetwork.IPAM{Config: []dockernetwork.IPAMConfig{{Subnet: netip.MustParsePrefix("10.88.4.0/24")}}}}})
		case strings.Contains(r.URL.Path, "/networks/"):
			jsonError(w, http.StatusNotFound, "no such network")
		default:
			jsonOK(w, map[string]string{})
		}
	})
	subnet, err := c.EnsureReservedNetwork(context.Background(), "levelrail-cloudflared-edge")
	if err != nil || subnet.String() != "10.88.4.0/24" {
		t.Fatalf("subnet = %v, %v", subnet, err)
	}
	if created.Options[iccOption] != "false" || created.Internal {
		t.Errorf("create options = %+v internal=%v", created.Options, created.Internal)
	}
}
