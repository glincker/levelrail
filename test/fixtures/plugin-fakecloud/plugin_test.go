package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

func TestFixtureManifestIsValid(t *testing.T) {
	raw, err := os.ReadFile("plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m, err := plugin.ParseManifest(raw)
	if err != nil {
		t.Fatalf("plugin.yaml: %v", err)
	}
	if m.Kind != plugin.KindCloudProvider || m.Summary == "" || m.Links.DocsHome == "" || len(m.Scopes) == 0 {
		t.Fatalf("manifest is missing its provider display fields: %+v", m)
	}
}

func TestFixtureServesBothServicesOverASocket(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "fc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "p.sock")
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", sock)
	if err != nil {
		t.Skipf("unix sockets unavailable: %v", err)
	}
	s := newServer(configFromEnv())
	go func() { _ = s.Serve(lis) }()
	t.Cleanup(s.Stop)
	conn, err := grpc.NewClient("unix://"+sock, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	d, err := pluginpb.NewPluginServiceClient(conn).Describe(ctx, &pluginpb.DescribeRequest{HostContractVersions: plugin.ContractVersions})
	if err != nil || d.GetKind() != plugin.KindCloudProvider || d.GetName() != "fakecloud" {
		t.Fatalf("Describe = %v, %v", d, err)
	}
	r, err := pluginpb.NewCloudProviderServiceClient(conn).ListRegions(ctx, &pluginpb.ListCloudRegionsRequest{Credential: []byte("tok")})
	if err != nil || len(r.GetRegions()) != 2 {
		t.Fatalf("ListRegions = %v, %v", r, err)
	}
}
