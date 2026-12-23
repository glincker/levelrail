// Command plugin-fakecloud is the reference cloud_provider plugin: an in memory
// cloud with credential driven fault modes. It never logs or echoes the credential.
package main

import (
	"context"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"

	"github.com/glincker/levelrail/internal/plugin/fakecloud"
	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

// configFromEnv reads the two timing knobs as Go durations, unset or invalid means none.
func configFromEnv() fakecloud.Config {
	d := func(key string) time.Duration {
		v, err := time.ParseDuration(os.Getenv(key))
		if err != nil || v < 0 {
			return 0
		}
		return v
	}
	return fakecloud.Config{CreateDelay: d("FAKECLOUD_CREATE_DELAY"), ReadyAfter: d("FAKECLOUD_READY_AFTER")}
}

func newServer(cfg fakecloud.Config) *grpc.Server {
	s := grpc.NewServer()
	pluginpb.RegisterPluginServiceServer(s, fakecloud.Plugin{})
	pluginpb.RegisterCloudProviderServiceServer(s, fakecloud.New(cfg))
	return s
}

func main() {
	path := os.Getenv("PLUGIN_SOCKET")
	if path == "" {
		log.Fatal("PLUGIN_SOCKET is not set")
	}
	_ = os.Remove(path) //nolint:gosec // path is the operator-set socket location
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", path)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	s := newServer(configFromEnv())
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
