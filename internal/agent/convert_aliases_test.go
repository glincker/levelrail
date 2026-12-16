package agent

import (
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

func TestContainerSpecCarriesEveryNetworkAlias(t *testing.T) {
	spec := docker.ContainerSpec{Name: "web", Image: "img:v1", Network: &docker.NetworkAttachment{Name: "net", Alias: "web", Aliases: []string{"web.internal", "api"}}}
	pb := containerSpecToPB(spec)
	if !slices.Equal(pb.GetNetworkAliases(), []string{"web.internal", "api"}) || pb.GetNetworkAlias() != "web" {
		t.Fatalf("wire aliases = %q %v", pb.GetNetworkAlias(), pb.GetNetworkAliases())
	}
	back := containerSpecFromPB(pb)
	if back.Network == nil || !slices.Equal(back.Network.Aliases, spec.Network.Aliases) {
		t.Fatalf("round trip network = %+v", back.Network)
	}
}
