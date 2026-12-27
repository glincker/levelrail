package docker

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	dockerclient "github.com/moby/moby/client"
)

// ShareVolume is a network-share-backed volume to prepare on one node.
type ShareVolume struct {
	Name string
	// DriverOpts is NetworkShareDriverOpts output; it can hold a password.
	DriverOpts map[string]string
	// Address is the NAS host:port dialed before mounting.
	Address string
}

// ShareVolumeEnsurer is a Runtime that can mount network shares on its node.
type ShareVolumeEnsurer interface {
	EnsureShareVolume(ctx context.Context, share ShareVolume) error
}

// A password may hold spaces and commas, so mask up to the next
// option Levelrail writes, or to the end of the line when there is none.
var mountPasswordRe = regexp.MustCompile(`(?m)(password=)(?:.*?[^,](,(?:addr|vers)=)|.*$)`)

// RedactMountSecrets masks any password in a mount option string or error text.
func RedactMountSecrets(text string) string {
	// ref: 545f4c1a979c
	return mountPasswordRe.ReplaceAllString(text, "${1}***${2}")
}

const (
	shareProbeTimeoutEnv     = "LEVELRAIL_SHARE_PROBE_TIMEOUT_SECONDS"
	defaultShareProbeTimeout = 60 * time.Second
	shareDialShare           = 4 // the TCP dial gets this fraction of the probe timeout
)

func shareProbeTimeout() time.Duration {
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(shareProbeTimeoutEnv))); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return defaultShareProbeTimeout
}

// EnsureShareVolume implements ShareVolumeEnsurer: it dials the NAS, creates
// the volume and starts a throwaway container so a bad export or password
// fails here with a clear message instead of at app start.
func (c *Client) EnsureShareVolume(ctx context.Context, share ShareVolume) error {
	timeout := shareProbeTimeout()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := (&net.Dialer{Timeout: timeout / shareDialShare}).DialContext(ctx, "tcp", share.Address)
	if err != nil {
		return fmt.Errorf("docker: NAS %s is not reachable from this node: %w", share.Address, err)
	}
	_ = conn.Close()
	if _, err := c.cli.VolumeCreate(ctx, dockerclient.VolumeCreateOptions{
		Name:       share.Name,
		Driver:     "local",
		DriverOpts: share.DriverOpts,
		Labels:     c.withInstanceLabel(nil),
	}); err != nil {
		return shareError("create share volume", share.Name, err)
	}
	if err := c.probeShareMount(ctx, share.Name); err != nil {
		rmCtx, rmCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer rmCancel()
		// Best effort; refused while a running container still uses it.
		_, _ = c.cli.VolumeRemove(rmCtx, share.Name, dockerclient.VolumeRemoveOptions{})
		return shareError("mount share volume", share.Name, err)
	}
	return nil
}

func (c *Client) probeShareMount(ctx context.Context, name string) error {
	if err := c.ensureImage(ctx, chownHelperImage, nil, false, nil); err != nil {
		return err
	}
	resp, err := c.cli.ContainerCreate(ctx, dockerclient.ContainerCreateOptions{
		Config: &container.Config{Image: c.runRef(ctx, chownHelperImage), Cmd: []string{"true"}, Labels: c.withInstanceLabel(nil)},
		HostConfig: &container.HostConfig{
			CapDrop: []string{"ALL"},
			Mounts:  []mount.Mount{{Type: mount.TypeVolume, Source: name, Target: "/share", VolumeOptions: &mount.VolumeOptions{NoCopy: true}}},
		},
	})
	if err != nil {
		return err
	}
	defer c.removeQuietly(resp.ID)
	// Docker performs the mount at start, so a start error is a mount error.
	_, err = c.cli.ContainerStart(ctx, resp.ID, dockerclient.ContainerStartOptions{})
	return err
}

// shareError flattens err so no password survives in the message or the chain.
func shareError(op, name string, err error) error {
	return errors.New("docker: " + op + " " + strconv.Quote(name) + ": " + RedactMountSecrets(err.Error()))
}
