// Command alibaba creates, reads and deletes Alibaba Cloud ECS instances for Levelrail node provisioning.
package main

import (
	"context"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
	"github.com/glincker/levelrail/plugins/internal/pluginkit"
)

const (
	pluginName      = "alibaba"
	pluginVersion   = "0.1.0"
	contractVersion = 1
	// testBaseEnv points the client at a fake API in tests. The egress allowlist still names only the ecs hosts in plugin.yaml.
	testBaseEnv = "LEVELRAIL_PLUGIN_TEST_BASE_URL"
)

type pluginService struct {
	pluginpb.UnimplementedPluginServiceServer
}

func (pluginService) Describe(_ context.Context, req *pluginpb.DescribeRequest) (*pluginpb.DescribeResponse, error) {
	for _, v := range req.GetHostContractVersions() {
		if v == contractVersion {
			return &pluginpb.DescribeResponse{
				ContractVersion: contractVersion, Name: pluginName, Version: pluginVersion, Kind: "cloud_provider",
				RequestedAbilities: []string{"read"}, ConfigSchema: `{"type":"object","additionalProperties":false}`,
			}, nil
		}
	}
	return nil, status.Error(codes.FailedPrecondition, "no common contract version")
}

func (pluginService) Health(context.Context, *pluginpb.HealthRequest) (*pluginpb.HealthResponse, error) {
	return &pluginpb.HealthResponse{Ok: true}, nil
}

func newServer(cl *client) *grpc.Server {
	s := grpc.NewServer()
	pluginpb.RegisterPluginServiceServer(s, pluginService{})
	pluginpb.RegisterCloudProviderServiceServer(s, &service{cl: cl})
	return s
}

func main() {
	pluginkit.BridgeIfRequested()
	// The SDK prints full requests when DEBUG names it, so the switch is cleared before any call.
	_ = os.Unsetenv("DEBUG")
	path := os.Getenv("PLUGIN_SOCKET")
	if path == "" {
		log.Fatal("PLUGIN_SOCKET is not set")
	}
	base := defaultBase
	if v := os.Getenv(testBaseEnv); v != "" {
		base = v
	}
	_ = os.Remove(path) //nolint:gosec // path is the operator-set socket location
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", path)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	s := newServer(newClient(base))
	go func() {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
		<-stop
		s.GracefulStop()
	}()
	if err := s.Serve(lis); err != nil {
		log.Fatalf("serve: %v", err)
	}
}
