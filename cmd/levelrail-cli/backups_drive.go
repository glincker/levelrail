package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/offlinedrive"
)

const (
	offlineDrivePathKey = "offline_drive.path"
	offlineDriveIDsKey  = "offline_drive.drive_ids"
)

type backupDriveStatus struct {
	Path      string                  `json:"path"`
	Present   bool                    `json:"present"`
	Problem   string                  `json:"problem,omitempty"`
	Inventory *offlinedrive.Inventory `json:"inventory,omitempty"`
}

type backupDriveInit struct {
	Path     string `json:"path"`
	Previous string `json:"previous_path,omitempty"`
	DriveID  string `json:"drive_id"`
	Created  bool   `json:"marker_created"`
	// Source is what is mounted there, so a wrong disk is easy to spot.
	Source string `json:"mount_source,omitempty"`
}

func backupsDriveUsage(prog string) string {
	// ref: 5cdc4faacf3d
	return fmt.Sprintf(`Usage:
  %[1]s backups drive init PATH [--replace] [flags]   mark the mounted drive at PATH and copy new backups to it
  %[1]s backups drive status [PATH] [flags]           is the drive there, and what is on it
  %[1]s backups drive remote <status|approve|sync> [flags]   the same drive through the API
  --data-dir DIR   the server's data folder (default APP_DATA_DIR or /var/lib/levelrail-data)

Run these on the server itself: they read and write PATH on this machine.
Levelrail never formats or mounts the drive and deletes only its own unfinished
files. Mount it with nodev,nosuid,noexec.
`, prog)
}

func runBackupsDrive(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runBackupsDriveOn(prog, args, stdout, stderr, lookupEnv, nil)
}

// runBackupsDriveOn takes the disk lookup so tests can stand in for a mounted drive.
func runBackupsDriveOn(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), device offlinedrive.DeviceFunc) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, backupsDriveUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, backupsDriveUsage(prog))
		return exitOK
	case "remote":
		return runBackupsDriveRemote(prog, args[1:], stdout, stderr, lookupEnv)
	case "init":
		return runBackupsDriveInit(prog, args[1:], stdout, stderr, lookupEnv, device)
	case "status":
		return runBackupsDriveStatus(prog, args[1:], stdout, stderr, lookupEnv, device)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown backups drive subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, backupsDriveUsage(prog))
		return exitUsage
	}
}

func (c *protectionCmd) savedDrivePath() (string, error) {
	got, err := c.client.GetRuntimeSetting(context.Background(), offlineDrivePathKey)
	if err != nil {
		return "", fmt.Errorf("read the saved drive folder: %w", err)
	}
	v, _ := got.Value.(string)
	return v, nil
}

func (c *protectionCmd) approvedDrives() ([]string, error) {
	got, err := c.client.GetRuntimeSetting(context.Background(), offlineDriveIDsKey)
	if err != nil {
		return nil, fmt.Errorf("read the approved drives: %w", err)
	}
	list, _ := got.Value.([]any)
	var ids []string
	for _, v := range list {
		if id, ok := v.(string); ok {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func dataDirDefault(lookupEnv func(string) (string, bool)) string {
	if v, ok := lookupEnv(envDataDir); ok && v != "" {
		return v
	}
	return defaultBundleDataDir
}

func driveError(dir string, err error) error {
	if errors.Is(err, fs.ErrNotExist) && offlinedrive.InContainer() {
		return fmt.Errorf("%w. %s", err, offlinedrive.ContainerHint(dir))
	}
	return err
}

func runBackupsDriveInit(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), device offlinedrive.DeviceFunc) int {
	c := newProtectionCmd(prog, "backups drive init", backupsDriveUsage(prog), stdout, stderr, lookupEnv)
	var replace bool
	c.fs.BoolVar(&replace, "replace", false, "use PATH instead of the folder saved now")
	var dataDir string
	c.fs.StringVar(&dataDir, "data-dir", dataDirDefault(lookupEnv), "the server's data folder")
	rest, exit, ok := c.parse(args, 1)
	if !ok {
		return exit
	}
	dir, err := filepath.Abs(rest[0])
	if err != nil {
		return c.fail(err)
	}
	old, err := c.savedDrivePath()
	if err != nil {
		return c.fail(err)
	}
	if old != "" && old != dir && !replace {
		return c.fail(fmt.Errorf("the backup drive folder is %s now and would become %s. Nothing was changed; add --replace to switch", old, dir))
	}
	approved, err := c.approvedDrives()
	if err != nil {
		return c.fail(err)
	}
	if _, err := os.Stat(dataDir); err != nil {
		return c.fail(fmt.Errorf("the server's data folder is needed to tell the drive apart from it, pass --data-dir: %w", err))
	}
	m, created, err := offlinedrive.Init(dir, []string{dataDir}, device, time.Now())
	if err != nil {
		return c.fail(driveError(dir, err))
	}
	// ExpectValue refuses the save when someone else changed the folder since it was read.
	if _, err := c.client.PutRuntimeSetting(context.Background(), offlineDrivePathKey, runtimeSettingWrite{Value: dir, ExpectValue: old, ConfirmWeakening: true}); err != nil {
		return c.fail(fmt.Errorf("the drive is marked but the folder was not saved: %w", err))
	}
	if !slices.Contains(approved, m.ID) {
		write := runtimeSettingWrite{Value: append(slices.Clone(approved), m.ID), ExpectValue: append([]string{}, approved...), ConfirmWeakening: true}
		if _, err := c.client.PutRuntimeSetting(context.Background(), offlineDriveIDsKey, write); err != nil {
			return c.fail(fmt.Errorf("the drive is marked but not approved, run init again: %w", err))
		}
	}
	out := backupDriveInit{Path: dir, DriveID: m.ID, Created: created, Source: offlinedrive.MountSource(dir)}
	if old != dir {
		out.Previous = old
	}
	return c.render(out, func() {
		_, _ = fmt.Fprintf(stdout, "%s is the backup drive. New backups are copied to it while it is mounted.\n", dir)
		if out.Source != "" {
			_, _ = fmt.Fprintf(stdout, "Mounted from %s. Check that this is the removable drive.\n", out.Source)
		}
		if out.Previous != "" {
			_, _ = fmt.Fprintf(stdout, "Before it was %s. Files there are left as they are.\n", out.Previous)
		}
		_, _ = fmt.Fprintf(stdout, "Keep the backup encryption key somewhere other than this drive.\n%s\n", offlinedrive.ContainerHint(dir))
	})
}

func runBackupsDriveStatus(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), device offlinedrive.DeviceFunc) int {
	c := newProtectionCmd(prog, "backups drive status", backupsDriveUsage(prog), stdout, stderr, lookupEnv)
	var dataDir string
	c.fs.StringVar(&dataDir, "data-dir", dataDirDefault(lookupEnv), "the server's data folder")
	want := 0
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		want = 1
	}
	rest, exit, ok := c.parse(args, want)
	if !ok {
		return exit
	}
	var st backupDriveStatus
	if want == 1 {
		st.Path = rest[0]
	} else {
		saved, err := c.savedDrivePath()
		if err != nil {
			return c.fail(err)
		}
		st.Path = saved
	}
	if st.Path != "" {
		var avoid []string
		if _, err := os.Stat(dataDir); err == nil {
			avoid = []string{dataDir}
		}
		approved, err := c.approvedDrives()
		if err != nil {
			return c.fail(err)
		}
		drive, err := offlinedrive.Open(st.Path, avoid, device)
		if err != nil {
			st.Problem = driveError(st.Path, err).Error()
		} else {
			defer func() { _ = drive.Close() }()
			inv, err := drive.Inventory()
			if err != nil {
				return c.fail(err)
			}
			st.Present, st.Inventory = true, &inv
			if !slices.Contains(approved, drive.Marker.ID) {
				st.Problem = offlinedrive.ErrUnknownDrive.Error()
			}
		}
	}
	return c.render(st, func() {
		switch {
		case st.Path == "":
			_, _ = fmt.Fprintf(stdout, "No backup drive is set up. Mount one, then run: %s backups drive init PATH\n", prog)
		case !st.Present:
			_, _ = fmt.Fprintf(stdout, "%s: %s\n", st.Path, st.Problem)
		default:
			newest := st.Inventory.Newest
			if newest == "" {
				newest = "none yet"
			}
			_, _ = fmt.Fprintf(stdout, "%s: drive is there, %d backups, %d bytes, newest %s\n", st.Path, st.Inventory.Copies, st.Inventory.Bytes, newest)
			if st.Problem != "" {
				_, _ = fmt.Fprintln(stdout, st.Problem)
			}
		}
	})
}
