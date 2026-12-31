package main

import (
	"context"
	"errors"
	"strings"

	"github.com/glincker/levelrail/internal/vmruntime/guest"
)

const (
	vmProbeBootMark   = "@@lr-boot\n"
	vmProbeDiskMark   = "@@lr-df\n"
	vmProbeStatusMark = "@@lr-status\n"
	vmProbeMemMark    = "@@lr-mem\n"

	// vmProbeStatusMaxBytes bounds what the guest can make the host read; the script reads one byte more.
	vmProbeStatusMaxBytes = 64 << 10
)

// The status file is printed last, so its content can never pose as an earlier part.
const (
	vmProbeHead = `echo @@lr-boot
cat /proc/sys/kernel/random/boot_id
echo @@lr-df
`
	vmProbeDisk = `d=$(df -h --output=used,size,pcent /) && echo "$d"
`
	vmProbeMem = `echo @@lr-mem
cat /proc/meminfo /proc/vmstat
`
	vmProbeTail = `[ -f ` + guest.StatusPath + ` ] || exit 0
echo @@lr-status
exec head -c 65537 ` + guest.StatusPath + `
`
	vmStatusScript    = vmProbeHead + vmProbeDisk + vmProbeMem + vmProbeTail
	vmIsolationScript = vmProbeHead + vmProbeTail
)

type vmGuestProbe struct {
	boot      string
	disk      string
	mem       string
	status    []byte // nil when the file is over the cap
	hasStatus bool
}

// probeGuest reads everything in one guest session. On any error nothing is known.
func (e *vmEnv) probeGuest(ctx context.Context, script string) (vmGuestProbe, error) {
	// ref: a1962198ae27
	out, err := e.runner.Run(ctx, "shell", vmInstance, "--", "sudo", "sh", "-c", script)
	if err != nil {
		return vmGuestProbe{}, err
	}
	return parseVMProbe(string(out))
}

func parseVMProbe(out string) (vmGuestProbe, error) {
	rest, okBoot := strings.CutPrefix(out, vmProbeBootMark)
	boot, rest, okDisk := strings.Cut(rest, vmProbeDiskMark)
	if !okBoot || !okDisk {
		return vmGuestProbe{}, errors.New("guest probe printed no result")
	}
	disk, file, found := strings.Cut(rest, vmProbeStatusMark)
	disk, mem, _ := strings.Cut(disk, vmProbeMemMark)
	p := vmGuestProbe{boot: strings.TrimSpace(boot), disk: strings.TrimSpace(disk), mem: mem, hasStatus: found}
	if found && len(file) <= vmProbeStatusMaxBytes {
		p.status = []byte(file)
	}
	return p, nil
}
