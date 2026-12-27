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
	if _, err := plugin.ParseManifest(raw); err != nil {
		t.Fatalf("plugin.yaml: %v", err)
	}
}

func TestFixtureSpeaksTheContract(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "pn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "p.sock")
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", sock)
	if err != nil {
		t.Skipf("unix sockets unavailable: %v", err)
	}
	s := newServer()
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
	if err != nil || d.GetName() != pluginName || d.GetKind() != plugin.KindNotificationChannel {
		t.Fatalf("Describe = %v, %v", d, err)
	}
	if _, err := pluginpb.NewPluginServiceClient(conn).Describe(ctx, &pluginpb.DescribeRequest{HostContractVersions: []uint32{99}}); err == nil {
		t.Fatal("a host with no common contract version was accepted")
	}
	r, err := pluginpb.NewNotificationChannelServiceClient(conn).Send(ctx, &pluginpb.SendRequest{Event: &pluginpb.Event{Id: "e", Title: "t"}, Secret: "s"})
	if err != nil || !r.GetDelivered() || r.GetDetail() != "logged" {
		t.Fatalf("Send = %v, %v", r, err)
	}
}
