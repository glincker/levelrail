package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

// vmDiskImage is the sparse disk of a vz instance.
const vmDiskImage = "diffdisk"

// reclaim trims the guest filesystem so freed blocks leave the sparse disk image on the Mac.
func (e *vmEnv) reclaim(ctx context.Context, jsonOut, verbose bool, stdout io.Writer) error {
	// ref: 8f7c40916feb
	inst, err := e.instance(ctx)
	if err != nil {
		return err
	}
	if inst == nil || inst.Status != "Running" {
		return errors.New("the VM is not running; run `" + vmProg() + " vm start`")
	}
	disk := filepath.Join(e.instanceDir(), vmDiskImage)
	before := diskBytes(disk)
	trimmed, err := e.runner.Run(ctx, "shell", vmInstance, "--", "sudo", "fstrim", "-av")
	if err != nil {
		return fmt.Errorf("trim the guest disk: %w", err)
	}
	usage, err := e.runner.Run(ctx, "shell", vmInstance, "--", "df", "-h", "/")
	if err != nil {
		return fmt.Errorf("read the guest disk usage: %w", err)
	}
	after := diskBytes(disk)
	res := struct {
		Trimmed string `json:"trimmed"`
		Usage   string `json:"guest_usage"`
		Before  int64  `json:"disk_before_bytes"`
		After   int64  `json:"disk_after_bytes"`
	}{strings.TrimSpace(string(trimmed)), strings.TrimSpace(string(usage)), before, after}
	if jsonOut {
		return writeJSONValue(stdout, res)
	}
	if verbose || before == 0 || after == 0 {
		_, err = fmt.Fprintf(stdout, "%s\n\n%s\n", res.Trimmed, res.Usage)
	}
	if err == nil && before > 0 && after > 0 {
		_, err = fmt.Fprintf(stdout, "The VM disk took %s, now %s.\n", humanBytes(before), humanBytes(after))
	}
	return err
}
