package docker

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	dockerclient "github.com/moby/moby/client"
)

// VolumeOwnership is who owns a volume's root and how many entries it holds.
type VolumeOwnership struct {
	UID       int
	GID       int
	Files     int64
	Truncated bool
	// Mixed is true when entries do not all have the owner of the root, so one owner cannot restore them.
	Mixed bool
}

// VolumeChowner is implemented by runtimes that can repair a volume's ownership.
type VolumeChowner interface {
	VolumeOwnership(ctx context.Context, volume string) (VolumeOwnership, error)
	ImageRunUser(ctx context.Context, image string) (uid, gid int, err error)
	ChownVolumeTree(ctx context.Context, volume string, uid, gid int) error
}

const volumeCountCap = 200000

// VolumeOwnership reads the volume root owner and counts entries and owners, without following links.
func (c *Client) VolumeOwnership(ctx context.Context, volume string) (VolumeOwnership, error) {
	// ref: fbf00e0f09c6
	script := "stat -c '%u %g' /v && find /v -xdev | head -n " + strconv.Itoa(volumeCountCap+1) + " | wc -l &&" +
		// Not capped: a chown changes every entry. The app may delete files meanwhile, which find skips.
		" find /v -xdev -exec stat -c '%u %g' {} + 2>/dev/null | awk '!seen[$0]++' | wc -l"
	out, err := c.runVolumeHelper(ctx, volume, true, []string{"sh", "-c", script}, []string{"DAC_READ_SEARCH"})
	if err != nil {
		return VolumeOwnership{}, err
	}
	f := strings.Fields(out)
	return parseVolumeOwnership(volume, f)
}

func parseVolumeOwnership(volume string, f []string) (VolumeOwnership, error) {
	if len(f) != 4 {
		return VolumeOwnership{}, fmt.Errorf("docker: unexpected ownership output for volume %q", volume)
	}
	uid, uerr := strconv.Atoi(f[0])
	gid, gerr := strconv.Atoi(f[1])
	n, nerr := strconv.ParseInt(f[2], 10, 64)
	owners, oerr := strconv.Atoi(f[3])
	if uerr != nil || gerr != nil || nerr != nil || oerr != nil || owners < 1 {
		return VolumeOwnership{}, fmt.Errorf("docker: unreadable ownership output for volume %q", volume)
	}
	return VolumeOwnership{UID: uid, GID: gid, Files: min(n, volumeCountCap), Truncated: n > volumeCountCap, Mixed: owners > 1}, nil
}

// ImageRunUser resolves the numeric ids an image runs as; root is 0, 0.
func (c *Client) ImageRunUser(ctx context.Context, image string) (int, int, error) {
	inspect, err := c.inspectImage(ctx, image)
	if err != nil {
		return 0, 0, fmt.Errorf("docker: inspect image %q: %w", image, err)
	}
	if inspect.Config == nil || isRootUser(inspect.Config.User) {
		return 0, 0, nil
	}
	resp, err := c.cli.ContainerCreate(ctx, dockerclient.ContainerCreateOptions{
		Config: &container.Config{Image: c.runRef(ctx, image), Labels: c.withInstanceLabel(nil)},
	})
	if err != nil {
		return 0, 0, fmt.Errorf("docker: create user probe: %w", err)
	}
	defer c.removeQuietly(resp.ID)
	return c.resolveImageUser(ctx, resp.ID, inspect.Config.User)
}

// ChownVolumeTree gives every entry of the volume to uid:gid; symlinks are changed, never followed.
func (c *Client) ChownVolumeTree(ctx context.Context, volume string, uid, gid int) error {
	if uid < 0 || gid < 0 {
		return fmt.Errorf("docker: uid and gid must not be negative")
	}
	_, err := c.runVolumeHelper(ctx, volume, false,
		[]string{"chown", "-R", "-h", fmt.Sprintf("%d:%d", uid, gid), "/v"},
		[]string{"CHOWN", "DAC_READ_SEARCH", "FOWNER"})
	return err
}

// runVolumeHelper runs one command against an existing volume with no network.
func (c *Client) runVolumeHelper(ctx context.Context, volume string, readOnly bool, cmd, caps []string) (string, error) {
	if ok, err := c.VolumeExists(ctx, volume); err != nil {
		return "", err
	} else if !ok {
		return "", fmt.Errorf("docker: volume %q does not exist", volume)
	}
	if err := c.ensureImage(ctx, chownHelperImage, nil, false, nil); err != nil {
		return "", err
	}
	resp, err := c.cli.ContainerCreate(ctx, dockerclient.ContainerCreateOptions{
		Config: &container.Config{Image: c.runRef(ctx, chownHelperImage), Cmd: cmd, Labels: c.withInstanceLabel(nil)},
		HostConfig: &container.HostConfig{
			NetworkMode: "none", CapDrop: []string{"ALL"}, CapAdd: caps,
			SecurityOpt: []string{securityOptNoNewPrivileges},
			Mounts:      []mount.Mount{{Type: mount.TypeVolume, Source: volume, Target: "/v", ReadOnly: readOnly}},
		},
	})
	if err != nil {
		return "", fmt.Errorf("docker: create helper for volume %q: %w", volume, err)
	}
	defer c.removeQuietly(resp.ID)
	wait := c.cli.ContainerWait(ctx, resp.ID, dockerclient.ContainerWaitOptions{Condition: container.WaitConditionNextExit})
	if _, err := c.cli.ContainerStart(ctx, resp.ID, dockerclient.ContainerStartOptions{}); err != nil {
		return "", fmt.Errorf("docker: start helper for volume %q: %w", volume, err)
	}
	select {
	case res := <-wait.Result:
		if res.StatusCode != 0 {
			return "", fmt.Errorf("docker: helper for volume %q exited %d", volume, res.StatusCode)
		}
	case err := <-wait.Error:
		return "", fmt.Errorf("docker: wait for helper on volume %q: %w", volume, err)
	case <-ctx.Done():
		return "", fmt.Errorf("docker: helper on volume %q: %w", volume, ctx.Err())
	}
	logs, err := c.openLogs(ctx, resp.ID, dockerclient.ContainerLogsOptions{ShowStdout: true})
	if err != nil {
		return "", fmt.Errorf("docker: read helper logs for volume %q: %w", volume, err)
	}
	defer func() { _ = logs.Close() }()
	var out bytes.Buffer
	if _, err := stdcopy.StdCopy(&out, &bytes.Buffer{}, logs); err != nil {
		return "", fmt.Errorf("docker: demultiplex helper logs: %w", err)
	}
	return out.String(), nil
}
