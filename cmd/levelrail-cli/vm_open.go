package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/vmruntime"
)

type vmOpenResult struct {
	URL    string `json:"url"`
	Opened bool   `json:"opened"`
}

// open shows the dashboard in the browser. It never carries the setup code, which belongs on a terminal only.
func (e *vmEnv) open(ctx context.Context, jsonOut bool, stdout io.Writer) error {
	// ref: 682235d03565
	s, err := e.load()
	if err != nil {
		return err
	}
	inst, err := e.instance(ctx)
	if err != nil {
		return err
	}
	if inst == nil || inst.Status != "Running" {
		return errors.New("the VM is not running; run `" + cliProg + " vm start`")
	}
	if why := e.loopbackBlock(ctx, s.DashboardPort, true); why != "" {
		return fmt.Errorf("the dashboard link is withheld: %s", why)
	}
	r := vmOpenResult{URL: vmruntime.DashboardURL(s.DashboardPort)}
	r.Opened = openBrowserFunc(ctx, r.URL) == nil
	if jsonOut {
		return writeJSONValue(stdout, r)
	}
	if r.Opened {
		_, _ = fmt.Fprintf(stdout, "Opened %s\n", r.URL)
		return nil
	}
	_, _ = fmt.Fprintf(stdout, "No browser could be opened. Open %s yourself.\n", r.URL)
	return nil
}

func printVMNextSteps(w io.Writer) {
	_, _ = fmt.Fprintf(w, "Next:\n  1. create your account:  %[1]s vm open\n  2. connect this CLI:     %[1]s vm login\n  3. deploy an app:        %[1]s deploy --profile this-mac\n", cliProg)
}
