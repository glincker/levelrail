package main

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/databackup"
	"github.com/glincker/levelrail/kit/diskspace"
)

const (
	vmExportInventory = "volumes.json"
	vmExportVolumes   = "volumes/"
)

type dataBackup struct {
	yes    bool
	lookup vmruntime.Lookup
}

// putFile adds everything written to f so far as one archive entry.
func putFile(tw *tar.Writer, name string, f *os.File) error {
	// ref: b47f9cb2c817
	size, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return putTar(tw, name, size, f)
}

func (e *vmEnv) guestRunner(ctx context.Context, argv ...string) ([]byte, error) {
	return e.runner.Run(ctx, append([]string{"shell", vmInstance, "--", "sudo"}, argv...)...)
}

// checkDataSpace needs room for the archive at its destination and, since each volume is first
// written to a temporary file in the private folder, for the largest volume there.
func checkDataSpace(inv databackup.Inventory, opts databackup.Options, tmpDir, outDir string) error {
	var largest int64
	for _, v := range inv.Volumes {
		largest = max(largest, v.Bytes)
	}
	free, err := diskspace.Free(outDir)
	if err != nil {
		return fmt.Errorf("read free space: %w", err)
	}
	// Taken off the destination too, because both are usually the same disk.
	if err := inv.CheckSpace(free-largest, opts); err != nil {
		return err
	}
	tmpFree, err := diskspace.Free(tmpDir)
	if err != nil {
		return fmt.Errorf("read free space: %w", err)
	}
	if tmpFree < largest {
		return fmt.Errorf("the largest volume needs %d bytes of temporary space in %s and only %d are free", largest, tmpDir, tmpFree)
	}
	return nil
}

// planData lists what would be copied, checks it fits and asks before anything stops.
func (e *vmEnv) planData(ctx context.Context, out string, stdout io.Writer) (*databackup.Plan, databackup.Inventory, error) {
	opts, err := databackup.OptionsFromEnv(e.dataBackup.lookup)
	if err != nil {
		return nil, databackup.Inventory{}, err
	}
	inv, err := databackup.List(ctx, e.guestRunner)
	if err != nil {
		return nil, inv, err
	}
	if err := checkDataSpace(inv, opts, e.dataDir, filepath.Dir(out)); err != nil {
		return nil, inv, err
	}
	_, _ = fmt.Fprintf(stdout, "Copying %d volumes (%d MiB). Apps and databases stop while this runs and start again afterwards.\n", len(inv.Volumes), mib(inv.Total()))
	if !e.dataBackup.yes {
		var in io.Reader
		if e.input != nil {
			in = e.input(stdout)
		}
		if in == nil {
			return nil, inv, errors.New("nothing was stopped; add --yes to confirm")
		}
		_, _ = fmt.Fprint(stdout, "Type yes to continue: ")
		if line, _ := readTyped(in); strings.TrimSpace(line) != "yes" {
			return nil, inv, errors.New("nothing was stopped")
		}
	}
	return &databackup.Plan{Run: e.guestRunner, Options: opts}, inv, nil
}

// copyData stops the server, apps and databases, writes the server state and every volume, and
// starts them again, also after a failure.
// The list the person saw is stale by now, so it is read again once the server is stopped and
// inv is replaced with what is really copied.
func (e *vmEnv) copyData(ctx context.Context, plan databackup.Plan, inv *databackup.Inventory, tw *tar.Writer, tmpDir string,
	writeState func(context.Context) error, notice io.Writer) error {
	active := e.guestSh(ctx, "sudo", "systemctl", "is-active", "--quiet", vmGuestUnit) == nil
	resume := func(ctx context.Context) error {
		if !active {
			return nil
		}
		return e.restartControlPlane(ctx, notice)
	}
	// Stopped first: a running server can still add a database after the list is read.
	if active {
		if err := e.guestSh(ctx, "sudo", "systemctl", "stop", vmGuestUnit); err != nil {
			return errors.Join(fmt.Errorf("stop the server: %w", err), resume(ctx))
		}
	}
	fresh, err := databackup.List(ctx, e.guestRunner)
	if err == nil {
		err = checkDataSpace(fresh, plan.Options, tmpDir, filepath.Dir(e.exportPath))
	}
	if err != nil {
		return errors.Join(err, resume(ctx))
	}
	*inv = fresh
	plan.Pause = func(ctx context.Context) error {
		if err := writeState(ctx); err != nil {
			return err
		}
		list, err := json.Marshal(fresh)
		if err != nil {
			return err
		}
		return putTar(tw, vmExportInventory, int64(len(list)), bytes.NewReader(list))
	}
	plan.Resume = resume
	plan.Store = func(ctx context.Context, v databackup.Volume) error {
		tmp, err := os.CreateTemp(tmpDir, ".vm-volume-*.tmp")
		if err != nil {
			return err
		}
		defer func() { _ = tmp.Close(); _ = os.Remove(tmp.Name()) }() //nolint:gosec // temp file we created
		args := slices.Concat([]string{"shell", vmInstance, "--", "sudo"}, databackup.TarCommand(v))
		if err := e.stream(ctx, tmp, args...); err != nil {
			return err
		}
		return putFile(tw, vmExportVolumes+v.Name+".tar", tmp)
	}
	return plan.Copy(ctx, fresh)
}
