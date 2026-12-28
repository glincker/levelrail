package hostactions

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/client"
)

// Docker daemon files and limits.
const (
	daemonFile      = "/etc/docker/daemon.json"
	daemonCandidate = daemonFile + ".levelrail-new"
	daemonBackup    = daemonFile + ".levelrail-bak"
	// daemonWritten holds the hash of the file Levelrail wrote, so a later edit is never thrown away.
	daemonWritten = daemonFile + ".levelrail-sum"

	MinNofile = 1024
	MaxNofile = 1 << 20
)

// A reload is only a signal, so the daemon is asked a few times whether it took the change.
const reloadChecks = 5

var reloadCheckEvery = time.Second

// dockerMu serializes writers of daemon.json and its backup.
var dockerMu sync.Mutex

// DockerChange is the only settings Levelrail will write; nil or 0 leaves a key alone.
type DockerChange struct {
	LiveRestore *bool `json:"live_restore,omitempty"`
	Nofile      int   `json:"nofile,omitempty"`
}

// DockerPlan is the file before and after, with values Levelrail does not manage hidden.
// PlanHash covers the full text. RestartNeeded means a reload is not enough.
type DockerPlan struct {
	Before        string   `json:"before"`
	After         string   `json:"after"`
	Changed       []string `json:"changed"`
	RestartNeeded bool     `json:"restart_needed"`
	PlanHash      string   `json:"plan_hash"`

	before, after string
}

// DockerStatus reports the file with other values hidden, and whether an earlier version can be put back.
type DockerStatus struct {
	Config    string `json:"config"`
	CanRevert bool   `json:"can_revert"`
}

// StatusDocker reads daemon.json without changing it.
func StatusDocker(h Host) (DockerStatus, error) {
	// ref: 5d20fe6321fd
	if available(h) != nil {
		return DockerStatus{}, nil
	}
	_, before, err := readDaemon(h)
	if err != nil {
		return DockerStatus{}, err
	}
	revertable, err := canRevert(h, before)
	return DockerStatus{Config: hideDaemonValues(before), CanRevert: revertable}, err
}

func sum(parts ...string) string {
	s := sha256.New()
	for _, p := range parts {
		_, _ = s.Write([]byte(strconv.Itoa(len(p)) + ":" + p))
	}
	return hex.EncodeToString(s.Sum(nil))
}

// canRevert reports whether a backup exists and current is still the file Levelrail wrote.
func canRevert(h Host, current string) (bool, error) {
	if ok, err := exists(h, daemonBackup); err != nil || !ok {
		return false, err
	}
	written, err := h.Read(daemonWritten)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil && string(written) == sum(current), err
}

// hideDaemonValues keeps the two managed settings readable; any other value may be a password or token.
func hideDaemonValues(raw string) string {
	cfg := map[string]any{}
	if strings.TrimSpace(raw) == "" || json.Unmarshal([]byte(raw), &cfg) != nil {
		return ""
	}
	for key := range cfg {
		if key != "live-restore" && key != "default-ulimits" {
			cfg[key] = "(hidden)"
		}
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return ""
	}
	return string(out) + "\n"
}

func readDaemon(h Host) (map[string]any, string, error) {
	raw, err := h.Read(daemonFile)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]any{}, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	cfg := map[string]any{}
	if strings.TrimSpace(string(raw)) != "" {
		if err := json.Unmarshal(raw, &cfg); err != nil || cfg == nil {
			return nil, "", refuse("%s is not a JSON object; fix it by hand", daemonFile)
		}
	}
	return cfg, string(raw), nil
}

// daemonFlags are the settings that stop dockerd from starting when daemon.json sets them too,
// plus the one that makes it read another file.
var daemonFlags = []string{"--live-restore", "--default-ulimit", "--config-file"}

// checkDaemonFlags refuses unless both the unit and the running daemon are free of daemonFlags.
// dockerd --validate cannot see this conflict.
func checkDaemonFlags(ctx context.Context, h Host) error {
	unit, err := h.Run(ctx, binSystemctl, "show", "docker", "--property=ExecStart", "--value")
	if err != nil || strings.TrimSpace(unit) == "" {
		return refuse("the Docker service could not be read, so a conflicting start option cannot be ruled out")
	}
	pid, err := h.Run(ctx, binSystemctl, "show", "docker", "--property=MainPID", "--value")
	if n, perr := strconv.Atoi(strings.TrimSpace(pid)); err != nil || perr != nil || n <= 0 {
		return refuse("the Docker service is not running, so its start options cannot be checked")
	}
	// The running command line also shows options that come from an environment file.
	cmdline, err := h.Read("/proc/" + strings.TrimSpace(pid) + "/cmdline")
	if err != nil {
		return refuse("the options Docker runs with could not be read: %v", err)
	}
	all := unit + " " + string(cmdline)
	for _, flag := range daemonFlags {
		if strings.Contains(all, flag) {
			return refuse("the Docker service is started with %s; change it there, because Docker would not start with the option in both places", flag)
		}
	}
	return nil
}

// DockerInfo implements Host through the Engine API on the local default socket.
func (System) DockerInfo(ctx context.Context) (string, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, cmdTimeout)
	defer cancel()
	cli, err := client.New()
	if err != nil {
		return "", false, err
	}
	defer func() { _ = cli.Close() }()
	res, err := cli.Info(ctx, client.InfoOptions{})
	if err != nil {
		return "", false, err
	}
	return string(res.Info.Swarm.LocalNodeState), res.Info.LiveRestoreEnabled, nil
}

// PlanDocker merges the change into daemon.json and keeps every other key.
func PlanDocker(ctx context.Context, h Host, c DockerChange) (DockerPlan, error) {
	if err := available(h); err != nil {
		return DockerPlan{}, err
	}
	if err := checkDaemonFlags(ctx, h); err != nil {
		return DockerPlan{}, err
	}
	cfg, before, err := readDaemon(h)
	if err != nil {
		return DockerPlan{}, err
	}
	p := DockerPlan{Before: hideDaemonValues(before), before: before, Changed: []string{}}
	if c.LiveRestore != nil && cfg["live-restore"] != *c.LiveRestore {
		if *c.LiveRestore {
			state, _, err := h.DockerInfo(ctx)
			if err != nil {
				return p, refuse("Docker could not be asked about swarm mode: %v", err)
			}
			if state != "inactive" {
				return p, refuse("live-restore does not work with Docker swarm mode (state %q)", state)
			}
		}
		cfg["live-restore"] = *c.LiveRestore
		p.Changed = append(p.Changed, "live-restore")
	}
	if c.Nofile != 0 {
		if c.Nofile < MinNofile || c.Nofile > MaxNofile {
			return p, refuse("nofile must be between %d and %d", MinNofile, MaxNofile)
		}
		ulimits := map[string]any{}
		if have, ok := cfg["default-ulimits"]; ok {
			if ulimits, ok = have.(map[string]any); !ok {
				return p, refuse("default-ulimits is not an object; fix it by hand")
			}
		}
		want := map[string]any{"Name": "nofile", "Soft": float64(c.Nofile), "Hard": float64(c.Nofile)}
		if !reflect.DeepEqual(ulimits["nofile"], want) {
			ulimits["nofile"] = want
			cfg["default-ulimits"] = ulimits
			p.Changed = append(p.Changed, "default-ulimits")
			p.RestartNeeded = true
		}
	}
	if len(p.Changed) == 0 {
		return p, refuse("Docker already has these settings")
	}
	after, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return p, err
	}
	p.after = string(after) + "\n"
	p.After, p.PlanHash = hideDaemonValues(p.after), sum(p.before, p.after)
	return p, nil
}

// ApplyDocker validates, backs up, writes and reloads, and restores the old file if the reload fails.
// planHash is the hash of the plan the operator saw.
func ApplyDocker(ctx context.Context, h Host, c DockerChange, planHash string) (DockerPlan, error) {
	dockerMu.Lock()
	defer dockerMu.Unlock()
	p, err := PlanDocker(ctx, h, c)
	if err != nil {
		return p, err
	}
	if err := checkPlanHash(planHash, p.PlanHash); err != nil {
		return p, err
	}
	if err := h.WriteLike(daemonCandidate, []byte(p.after), daemonFile); err != nil {
		return p, err
	}
	defer func() { _ = h.Remove(daemonCandidate) }()
	if _, err := h.Run(ctx, binDockerd, "--validate", "--config-file", daemonCandidate); err != nil {
		return p, refuse("dockerd rejects the new file, nothing was changed: %v", err)
	}
	// While the file is still ours the backup holds the original, so a second change keeps it.
	ours, err := canRevert(h, p.before)
	if err != nil {
		return p, err
	}
	if !ours {
		// Removed first, because an earlier version left a backup anyone could read.
		if err := h.Remove(daemonBackup); err != nil {
			return p, err
		}
		// An empty backup records that there was no file before.
		if err := h.Write(daemonBackup, []byte(p.before), 0o600); err != nil {
			return p, err
		}
	}
	// Recorded before the rename: a crash in between only makes the revert refuse.
	if err := h.Write(daemonWritten, []byte(sum(p.after)), 0o600); err != nil {
		return p, err
	}
	if err := h.Rename(daemonCandidate, daemonFile); err != nil {
		return p, err
	}
	err = reloadDocker(ctx, h)
	if err == nil && c.LiveRestore != nil {
		err = waitLiveRestore(ctx, h, *c.LiveRestore)
	}
	if err != nil {
		if rerr := restoreDaemon(ctx, h, []byte(p.before)); rerr != nil {
			return p, refuse("docker reload failed (%v) and the old file could not be restored: %v", err, rerr)
		}
		if ours {
			_ = h.Write(daemonWritten, []byte(sum(p.before)), 0o600)
		}
		return p, refuse("docker reload failed, the old file is back: %v", err)
	}
	return p, nil
}

func reloadDocker(ctx context.Context, h Host) error {
	if _, err := h.Run(ctx, binSystemctl, "reload", "docker"); err != nil {
		return err
	}
	_, err := h.Run(ctx, binSystemctl, "is-active", "docker")
	return err
}

// waitLiveRestore proves the running daemon took the setting, since the reload signal always succeeds.
func waitLiveRestore(ctx context.Context, h Host, want bool) error {
	got := "unknown"
	for i := range reloadChecks {
		if i > 0 {
			time.Sleep(reloadCheckEvery)
		}
		if _, on, err := h.DockerInfo(ctx); err == nil {
			if on == want {
				return nil
			}
			got = strconv.FormatBool(on)
		}
	}
	return refuse("docker still reports live-restore as %q", got)
}

func restoreDaemon(ctx context.Context, h Host, old []byte) error {
	if len(old) == 0 {
		if err := h.Remove(daemonFile); err != nil {
			return err
		}
		return reloadDocker(ctx, h)
	}
	if err := h.WriteLike(daemonCandidate, old, daemonFile); err != nil {
		return err
	}
	if err := h.Rename(daemonCandidate, daemonFile); err != nil {
		return err
	}
	return reloadDocker(ctx, h)
}

// RevertDocker puts back the file from before Levelrail's changes, unless someone edited it since.
func RevertDocker(ctx context.Context, h Host) error {
	if err := available(h); err != nil {
		return err
	}
	dockerMu.Lock()
	defer dockerMu.Unlock()
	old, err := h.Read(daemonBackup)
	if errors.Is(err, fs.ErrNotExist) {
		return refuse("there is no earlier Docker configuration to restore")
	}
	if err != nil {
		return err
	}
	current, err := h.Read(daemonFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	ours, err := canRevert(h, string(current))
	if err != nil {
		return err
	}
	if !ours {
		return refuse("%s was changed after Levelrail wrote it; compare it with %s and edit it by hand", daemonFile, daemonBackup)
	}
	if err := restoreDaemon(ctx, h, old); err != nil {
		return err
	}
	return errors.Join(h.Remove(daemonBackup), h.Remove(daemonWritten))
}
