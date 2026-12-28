package hwhealth

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"
)

type smartRunner func(ctx context.Context, device string) ([]byte, error)

// CollectSMART asks smartctl about each fixed disk. It only reads: a sleeping
// disk is left asleep.
func CollectSMART(ctx context.Context) SMART {
	// ref: 2a84a02dc417
	if runtime.GOOS != "linux" {
		return SMART{Unavailable: reasonNotLinux}
	}
	bin, err := exec.LookPath("smartctl")
	if err != nil {
		return SMART{Unavailable: reasonNoTool}
	}
	return collectSMART(ctx, "/", func(ctx context.Context, device string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, bin, "--json=c", "-i", "-H", "-A", "-n", "standby", device) // #nosec G204 -- fixed flags, device matches physicalDisk, no shell
		cmd.WaitDelay = time.Second
		return cmd.Output()
	})
}

func collectSMART(ctx context.Context, root string, run smartRunner) SMART {
	names := physicalDisks(root)
	if len(names) == 0 {
		return SMART{Unavailable: reasonNoDisks}
	}
	var s SMART
	for _, name := range names {
		// A non-zero exit with a document is normal, so the output decides.
		raw, _ := run(ctx, "/dev/"+name)
		if ctx.Err() != nil {
			s.Disks = append(s.Disks, Disk{Name: name, Unavailable: reasonDidNotAnswer})
			continue
		}
		s.Disks = append(s.Disks, parseSMART(name, raw))
	}
	return s
}

// Self-test kinds smartctl accepts.
const (
	SelfTestShort = "short"
	SelfTestLong  = "long"
)

var (
	// ErrUnknownDisk is a name that is not a fixed disk of this host.
	ErrUnknownDisk = errors.New("hwhealth: not a fixed disk of this server")
	// ErrSelfTestKind is a test other than short or long.
	ErrSelfTestKind = errors.New("hwhealth: self-test kind is short or long")
)

// StartSelfTest asks a disk to test itself. The test runs inside the drive,
// reads only and leaves data alone.
func StartSelfTest(ctx context.Context, disk, kind string) error {
	if kind != SelfTestShort && kind != SelfTestLong {
		return ErrSelfTestKind
	}
	if !slices.Contains(physicalDisks("/"), disk) {
		return ErrUnknownDisk
	}
	bin, err := exec.LookPath("smartctl")
	if err != nil {
		return errors.New(reasonNoTool)
	}
	cmd := exec.CommandContext(ctx, bin, "--test="+kind, "/dev/"+disk) // #nosec G204 -- kind is one of two constants, disk is listed in /sys/block
	cmd.WaitDelay = time.Second
	if out, err := cmd.CombinedOutput(); err != nil {
		last := strings.TrimSpace(string(out))
		if i := strings.LastIndexByte(last, '\n'); i >= 0 {
			last = last[i+1:]
		}
		return fmt.Errorf("hwhealth: start %s self-test on %s: %s: %w", kind, disk, last, err)
	}
	return nil
}

// SelfTestResult is the newest entry of a disk's self-test log, empty when it has none.
func SelfTestResult(ctx context.Context, disk string) string {
	bin, err := exec.LookPath("smartctl")
	if err != nil || !slices.Contains(physicalDisks("/"), disk) {
		return ""
	}
	cmd := exec.CommandContext(ctx, bin, "--json=c", "-l", "selftest", "-n", "standby", "/dev/"+disk) // #nosec G204 -- fixed flags, disk is listed in /sys/block
	cmd.WaitDelay = time.Second
	raw, _ := cmd.Output() // a non-zero exit with a document is normal
	return parseSelfTestLog(raw)
}
