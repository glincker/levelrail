package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/brand"
)

// reclaim trims the guest filesystem so freed blocks leave the sparse disk image on the Mac.
func (e *vmEnv) reclaim(ctx context.Context, jsonOut bool, stdout io.Writer) error {
	// ref: 8f7c40916feb
	inst, err := e.instance(ctx)
	if err != nil {
		return err
	}
	if inst == nil || inst.Status != "Running" {
		return errors.New("the VM is not running; run `" + brand.DefaultClientCommand() + " vm start`")
	}
	trimmed, err := e.runner.Run(ctx, "shell", vmInstance, "--", "sudo", "fstrim", "-av")
	if err != nil {
		return fmt.Errorf("trim the guest disk: %w", err)
	}
	usage, err := e.runner.Run(ctx, "shell", vmInstance, "--", "df", "-h", "/")
	if err != nil {
		return fmt.Errorf("read the guest disk usage: %w", err)
	}
	res := struct {
		Trimmed string `json:"trimmed"`
		Usage   string `json:"guest_usage"`
	}{strings.TrimSpace(string(trimmed)), strings.TrimSpace(string(usage))}
	if jsonOut {
		return writeJSONValue(stdout, res)
	}
	_, err = fmt.Fprintf(stdout, "%s\n\n%s\n", res.Trimmed, res.Usage)
	return err
}
