// Package databackup plans and drives a copy of the app and database data inside the VM.
package databackup

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
)

// Env names and defaults.
const (
	EnvSpaceMargin    = "APP_VM_BACKUP_SPACE_MARGIN_PERCENT"
	EnvRestartTimeout = "APP_VM_BACKUP_RESTART_TIMEOUT"

	defaultSpaceMargin    = 10
	defaultRestartTimeout = 5 * time.Minute

	// Database containers are named db-<database> by the database reconciler.
	databasePrefix = "db-"
)

// Runner runs argv as root in the guest and returns stdout.
type Runner func(ctx context.Context, argv ...string) ([]byte, error)

// Options are the limits of one backup.
type Options struct {
	SpaceMarginPercent int
	RestartTimeout     time.Duration
}

// OptionsFromEnv reads the limits.
func OptionsFromEnv(lookup func(string) (string, bool)) (Options, error) {
	// ref: 9b57aadaa7f7
	o := Options{SpaceMarginPercent: defaultSpaceMargin, RestartTimeout: defaultRestartTimeout}
	if v, ok := lookup(EnvSpaceMargin); ok && strings.TrimSpace(v) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n < 0 {
			return o, fmt.Errorf("%s: %q is not a percentage", EnvSpaceMargin, v)
		}
		o.SpaceMarginPercent = n
	}
	if v, ok := lookup(EnvRestartTimeout); ok && strings.TrimSpace(v) != "" {
		d, err := time.ParseDuration(strings.TrimSpace(v))
		if err != nil || d <= 0 {
			return o, fmt.Errorf("%s: %q is not a positive duration", EnvRestartTimeout, v)
		}
		o.RestartTimeout = d
	}
	return o, nil
}

// Volume is one local volume that will be copied.
type Volume struct {
	Name       string `json:"name"`
	Mountpoint string `json:"-"`
	Bytes      int64  `json:"bytes"`
}

// Container is one container that holds data open while it runs.
type Container struct {
	Name     string
	Running  bool
	Database bool
	// App is the app the container belongs to, and Volumes the folders of the volumes it mounts.
	App     string
	Volumes []string
}

// Inventory is what a backup holds and what it leaves out.
type Inventory struct {
	Volumes    []Volume    `json:"volumes"`
	LeftOut    []string    `json:"left_out"`
	Containers []Container `json:"-"`
}

// Total is the size of all volumes.
func (i Inventory) Total() int64 {
	var n int64
	for _, v := range i.Volumes {
		n += v.Bytes
	}
	return n
}

// CheckSpace refuses a backup that does not fit, with the margin on top.
func (i Inventory) CheckSpace(free int64, o Options) error {
	need := i.Total() + i.Total()/100*int64(o.SpaceMarginPercent)
	if need > free {
		return fmt.Errorf("the backup needs about %d bytes and only %d are free", need, free)
	}
	return nil
}

// appLabel is set by the control plane on every app container.
const appLabel = "levelrail.app"

// VolumeLabel names a volume for a person: an unnamed one by who mounts it, not by its long id.
func (i Inventory) VolumeLabel(name string) string {
	if !unnamedVolume.MatchString(name) {
		return "volume " + name
	}
	short := name[:12]
	at := slices.IndexFunc(i.Volumes, func(v Volume) bool { return v.Name == name })
	for _, c := range i.Containers {
		if at >= 0 && slices.Contains(c.Volumes, i.Volumes[at].Mountpoint) {
			return "volume of " + cmp.Or(c.App, c.Name) + " (" + short + ")"
		}
	}
	return "unnamed volume " + short
}

var unnamedVolume = lazyre.New(`^[0-9a-f]{64}$`)

// List reads the volumes with their sizes and the containers. It changes nothing.
func List(ctx context.Context, run Runner) (Inventory, error) {
	var inv Inventory
	var volumes []struct {
		Name, Driver, Mountpoint string
		Options                  map[string]string
	}
	if err := inspect(ctx, run, []string{"docker", "volume", "ls", "--quiet"}, []string{"docker", "volume", "inspect"}, &volumes); err != nil {
		return inv, fmt.Errorf("list volumes: %w", err)
	}
	for _, v := range volumes {
		// A volume with driver options points outside the VM disk, for example at NFS.
		if v.Driver != "local" || len(v.Options) > 0 {
			inv.LeftOut = append(inv.LeftOut, "volume "+v.Name+" (stored outside the VM disk)")
			continue
		}
		size, err := dirBytes(ctx, run, v.Mountpoint)
		if err != nil {
			return inv, fmt.Errorf("size of volume %s: %w", v.Name, err)
		}
		inv.Volumes = append(inv.Volumes, Volume{Name: v.Name, Mountpoint: v.Mountpoint, Bytes: size})
	}
	var containers []struct {
		Name   string
		State  struct{ Running bool }
		Mounts []struct{ Type, Source string }
		Config struct{ Labels map[string]string }
	}
	if err := inspect(ctx, run, []string{"docker", "ps", "--all", "--quiet"}, []string{"docker", "inspect"}, &containers); err != nil {
		return inv, fmt.Errorf("list containers: %w", err)
	}
	for _, c := range containers {
		name := strings.TrimPrefix(c.Name, "/")
		box := Container{Name: name, Running: c.State.Running, Database: strings.HasPrefix(name, databasePrefix), App: c.Config.Labels[appLabel]}
		for _, m := range c.Mounts {
			if m.Type == "volume" {
				box.Volumes = append(box.Volumes, m.Source)
			}
			if m.Type == "bind" {
				inv.LeftOut = append(inv.LeftOut, "folder "+m.Source+" mounted into "+name)
			}
		}
		inv.Containers = append(inv.Containers, box)
	}
	slices.Sort(inv.LeftOut)
	inv.LeftOut = append(inv.LeftOut, "container images")
	return inv, nil
}

func inspect(ctx context.Context, run Runner, list, show []string, into any) error {
	out, err := run(ctx, list...)
	if err != nil {
		return err
	}
	ids := strings.Fields(string(out))
	if len(ids) == 0 {
		return nil
	}
	if out, err = run(ctx, append(show, ids...)...); err != nil {
		return err
	}
	return json.Unmarshal(out, into)
}

func dirBytes(ctx context.Context, run Runner, dir string) (int64, error) {
	out, err := run(ctx, "du", "-sb", "--", dir)
	if err != nil {
		return 0, err
	}
	f := strings.Fields(string(out))
	if len(f) == 0 {
		return 0, fmt.Errorf("du printed nothing")
	}
	return strconv.ParseInt(f[0], 10, 64)
}
