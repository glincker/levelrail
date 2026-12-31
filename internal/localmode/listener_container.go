package localmode

import (
	"context"
	"fmt"
	"net/netip"
	"strconv"

	dockerclient "github.com/moby/moby/client"

	"github.com/glincker/levelrail/internal/lazyre"
)

var fullContainerID = lazyre.New(`^[0-9a-f]{64}$`)

// publishesLoopbackPort reports whether this instance's running publisher container is published on
// 127.0.0.1:port and the listener there belongs to this user, as the engine's port forwarder does.
func publishesLoopbackPort(ctx context.Context, st State, port int) (bool, error) {
	// ref: fbf416ffe2da
	if !fullContainerID.MatchString(st.PublisherID) {
		return false, fmt.Errorf("localmode: %q is not a container id", st.PublisherID)
	}
	published, err := containerPublishes(ctx, st.Engine, st.PublisherID, port)
	if err != nil || !published {
		return false, err
	}
	// The engine only says what it was asked to publish, not who answers on this computer.
	return userHoldsLoopbackPort(ctx, port)
}

func containerPublishes(ctx context.Context, engine, id string, port int) (bool, error) {
	cli, err := dockerclient.New(dockerclient.WithHost(engine))
	if err != nil {
		return false, fmt.Errorf("localmode: connect to the engine: %w", err)
	}
	defer func() { _ = cli.Close() }()
	res, err := cli.ContainerInspect(ctx, id, dockerclient.ContainerInspectOptions{})
	if err != nil {
		return false, fmt.Errorf("localmode: inspect container: %w", err)
	}
	got := res.Container
	if got.State == nil || !got.State.Running || got.NetworkSettings == nil {
		return false, nil
	}
	loopback := netip.AddrFrom4([4]byte{127, 0, 0, 1})
	for _, bindings := range got.NetworkSettings.Ports {
		for _, b := range bindings {
			if b.HostIP == loopback && b.HostPort == strconv.Itoa(port) {
				return true, nil
			}
		}
	}
	return false, nil
}
