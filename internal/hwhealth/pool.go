package hwhealth

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"time"
)

// Pool filesystems.
const (
	PoolZFS   = "zfs"
	PoolBtrfs = "btrfs"
)

// ErrUnknownPool is a name that is not a pool of this host.
var ErrUnknownPool = errors.New("hwhealth: no such storage pool")

// Pool is one ZFS pool or Btrfs filesystem. Name is the pool name or mount path.
type Pool struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	State     string `json:"state"`
	Errors    int64  `json:"errors"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
	UsedBytes int64  `json:"used_bytes,omitempty"`
	Scrub     string `json:"scrub,omitempty"`
}

// Healthy reports a pool with a normal state and no counted errors.
func (p Pool) Healthy() bool {
	// ref: 2a582d5b8463
	return (p.State == "ONLINE" || p.State == "ok") && p.Errors == 0
}

type poolRunner func(ctx context.Context, argv ...string) ([]byte, error)

func runPoolTool(ctx context.Context, argv ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) // #nosec G204 -- zpool or btrfs with fixed verbs, operand is a listed pool or mount, no shell
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

// CollectPools reads the ZFS pools and Btrfs filesystems of this host.
func CollectPools(ctx context.Context) []Pool {
	if runtime.GOOS != "linux" {
		return []Pool{}
	}
	return append(collectZFS(ctx, runPoolTool), collectBtrfs(ctx, "/", runPoolTool)...)
}

// StartScrub starts a scrub of a listed pool. A scrub verifies data and runs in
// the background.
func StartScrub(ctx context.Context, kind, name string) error {
	return startScrub(ctx, CollectPools(ctx), kind, name, runPoolTool)
}

func startScrub(ctx context.Context, pools []Pool, kind, name string, run poolRunner) error {
	for _, p := range pools {
		if p.Kind != kind || p.Name != name {
			continue
		}
		argv := []string{"zpool", "scrub", p.Name}
		if p.Kind == PoolBtrfs {
			argv = []string{"btrfs", "scrub", "start", p.Name}
		}
		if _, err := run(ctx, argv...); err != nil {
			return errors.Join(errors.New("hwhealth: the scrub did not start (one may already be running)"), err)
		}
		return nil
	}
	return ErrUnknownPool
}
