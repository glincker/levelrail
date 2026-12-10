package hwhealth

import (
	"context"
	"os/exec"
	"runtime"
	"time"
)

type smartRunner func(ctx context.Context, device string) ([]byte, error)

// CollectSMART asks smartctl about each fixed disk. It only reads: no self-test
// is ever started and a sleeping disk is left asleep.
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
