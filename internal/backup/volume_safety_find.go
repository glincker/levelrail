package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const (
	safetyVolumeInfix   = "-safety-"
	safetyHelperPrefix  = "volsafety-"
	restoreHelperPrefix = "volrestore-"
	putBackHelperPrefix = "volputback-"
	wipeHelperPrefix    = "volwipe-"
	pitrHelperName      = "pitrrestore"

	safetyStartedFile  = "copy-started.json"
	safetyCompleteFile = "copy-complete.json"
)

var safetySuffix = regexp.MustCompile(`^[0-9a-f]{12}$`)

type restoreRunKey struct{}

// withRestoreRun names the restore run a safety copy under ctx belongs to.
func withRestoreRun(ctx context.Context, id string) context.Context {
	// ref: b4be1f84e3c0
	return context.WithValue(ctx, restoreRunKey{}, id)
}

// safetyMark is written beside a safety copy, once before the copy starts and once when it is whole.
type safetyMark struct {
	Volume string `json:"volume"`
	Run    string `json:"run,omitempty"`
	// Helper is the container that replaces the files. It can outlive the control plane.
	Helper string `json:"helper,omitempty"`
	At     string `json:"at"`
}

func newSafetyMark(ctx context.Context, volume, helper string) (string, error) {
	run, _ := ctx.Value(restoreRunKey{}).(string)
	raw, err := json.Marshal(safetyMark{Volume: volume, Run: run, Helper: helper, At: time.Now().UTC().Format(time.RFC3339)})
	if err != nil {
		return "", fmt.Errorf("describe safety copy: %w", err)
	}
	return string(raw), nil
}

// writeSafetyMark renames the finished file into place, so a cut off write never reads as a mark.
func writeSafetyMark(ctx context.Context, rt docker.Runtime, id, file, mark string) error {
	target := safetyRootPath + "/" + file
	script := "mkdir -p " + safetyMountPath + " && printf %s \"$1\" > " + target + ".tmp && sync -f " + safetyRootPath + " && mv -f " + target + ".tmp " + target
	if _, err := (&VolumeTransfer{Runtime: rt}).execOutput(ctx, id, []string{"sh", "-c", script, "sh", mark}); err != nil {
		return fmt.Errorf("mark safety copy: %w", err)
	}
	return nil
}

func safetyHelperSpec(name, volume, safety string) docker.ContainerSpec {
	return docker.ContainerSpec{
		Name:    name,
		Image:   volumeHelperImage,
		Command: []string{"sleep", "86400"},
		Volumes: []docker.VolumeMount{
			{Name: volume, ContainerPath: volumeMountPath},
			{Name: safety, ContainerPath: safetyRootPath},
		},
	}
}

// SafetyCopy is a volume that holds the files another volume had before a restore.
type SafetyCopy struct {
	Volume string
	// Run is the restore run that took it, "" when the copy has no mark.
	Run string
	// Started without Complete means the restore ended before it changed the original volume.
	Started  bool
	Complete bool
	TakenAt  string
	helper   string
}

// IsSafetyCopyOf reports whether name is a safety copy of volume.
func IsSafetyCopyOf(name, volume string) bool {
	suffix, ok := strings.CutPrefix(name, volume+safetyVolumeInfix)
	return ok && safetySuffix.MatchString(suffix)
}

// SafetyCopyPattern covers every safety copy of volume, in the form store.VolumeListed reads.
func SafetyCopyPattern(volume string) string { return volume + safetyVolumeInfix + "*" }

// FindSafetyCopies reads the marks of every safety copy of volume among names, the volumes that exist on the server.
func FindSafetyCopies(ctx context.Context, rt docker.Runtime, volume string, names []string) ([]SafetyCopy, error) {
	var out []SafetyCopy
	for _, name := range names {
		if !IsSafetyCopyOf(name, volume) {
			continue
		}
		c, err := readSafetyCopy(ctx, rt, volume, name)
		if err != nil {
			return nil, fmt.Errorf("backup: read safety copy %q: %w", name, err)
		}
		out = append(out, c)
	}
	return out, nil
}

func readSafetyCopy(ctx context.Context, rt docker.Runtime, volume, name string) (SafetyCopy, error) {
	t := &VolumeTransfer{Runtime: rt}
	id, err := t.helper(ctx, name, "volsafetyread", true)
	if err != nil {
		return SafetyCopy{}, err
	}
	defer func() { _ = docker.RemoveDetached(ctx, rt, id) }()
	read := func(file string) (safetyMark, bool, error) {
		var m safetyMark
		out, err := t.execOutput(ctx, id, []string{"sh", "-c", "cat " + volumeMountPath + "/" + file + " 2>/dev/null || true"})
		if err != nil {
			return m, false, err
		}
		// A copy from before the marks existed has the app's own files here, so anything else is no mark.
		if json.Unmarshal([]byte(out), &m) != nil || m.Volume != volume {
			return safetyMark{}, false, nil
		}
		return m, true, nil
	}
	c := SafetyCopy{Volume: name}
	started, ok, err := read(safetyStartedFile)
	if err != nil {
		return c, err
	}
	c.Started = ok
	done, ok, err := read(safetyCompleteFile)
	if err != nil {
		return c, err
	}
	c.Complete = ok && c.Started && done.Run == started.Run
	c.Run, c.TakenAt, c.helper = started.Run, started.At, started.Helper
	return c, nil
}

// PutSafetyCopyBack replaces the files of volume with those of use. It deletes no volume, so it can be repeated after
// it was cut off. all are the known copies of the volume, their restore containers are ended first. before runs last,
// right before the first file is removed.
func PutSafetyCopyBack(ctx context.Context, rt docker.Runtime, volume string, use SafetyCopy, all []SafetyCopy, before func(context.Context) error) error {
	if !use.Complete || !IsSafetyCopyOf(use.Volume, volume) {
		return errors.New("backup: this safety copy is not known to be complete, nothing was changed")
	}
	name := writerName(putBackHelperPrefix, volume, strings.TrimPrefix(use.Volume, volume+safetyVolumeInfix))
	var ids []string
	for _, c := range all {
		if c.helper != "" {
			ids = append(ids, c.helper)
		}
	}
	if err := EndVolumeWriters(ctx, rt, []string{volume}, ids...); err != nil {
		return fmt.Errorf("backup: put files back into %q: end the old restore, nothing was changed: %w", volume, err)
	}
	id, err := rt.Create(ctx, safetyHelperSpec(name, volume, use.Volume))
	if err != nil {
		return fmt.Errorf("backup: put files back into %q: create helper: %w", volume, err)
	}
	defer func() { _ = docker.RemoveDetached(ctx, rt, id) }()
	if err := rt.Start(ctx, id); err != nil {
		return fmt.Errorf("backup: put files back into %q: start helper: %w", volume, err)
	}
	// Mounting a volume that is gone creates an empty one, so the mark is looked for once more in this container.
	if _, err := helperOutput(ctx, rt, id, "test -s "+safetyRootPath+"/"+safetyCompleteFile+" && test -d "+safetyMountPath); err != nil {
		return fmt.Errorf("backup: the safety copy %q is no longer complete, nothing was changed: %w", use.Volume, err)
	}
	want, err := countEntries(ctx, rt, id, safetyMountPath)
	if err != nil {
		return fmt.Errorf("backup: read safety copy %q, nothing was changed: %w", use.Volume, err)
	}
	if before != nil {
		if err := before(ctx); err != nil {
			return err
		}
	}
	if _, err := helperOutput(ctx, rt, id, putBackScript); err != nil {
		return fmt.Errorf("backup: put files back into %q: %w; they are still in docker volume %q", volume, err, use.Volume)
	}
	got, err := countEntries(ctx, rt, id, volumeMountPath)
	if err == nil && got != want {
		err = fmt.Errorf("expected %s files and folders, found %s", want, got)
	}
	if err != nil {
		return fmt.Errorf("backup: check the files put back into %q: %w; they are still in docker volume %q", volume, err, use.Volume)
	}
	return nil
}

func countEntries(ctx context.Context, rt docker.Runtime, id, dir string) (string, error) {
	out, err := helperOutput(ctx, rt, id, "find "+dir+" | wc -l")
	return strings.TrimSpace(out), err
}

// writerName names a helper that writes into volume after it, so that it can be found again after a restart.
func writerName(prefix, volume, suffix string) string {
	return prefix + writerKey(volume) + "-" + suffix
}

func writerKey(volume string) string {
	sum := sha256.Sum256([]byte(volume))
	return hex.EncodeToString(sum[:8])
}

// EndVolumeWriters removes the containers that a process which is gone left writing into volumes: they live on without
// it. Only call it while no restore or move of these volumes runs. ids are further containers known to belong to them.
func EndVolumeWriters(ctx context.Context, rt docker.Runtime, volumes []string, ids ...string) error {
	for _, prefix := range []string{restoreHelperPrefix, safetyHelperPrefix, putBackHelperPrefix, wipeHelperPrefix, pitrHelperName + "-"} {
		states, err := rt.ListByPrefix(ctx, prefix)
		if err != nil {
			return fmt.Errorf("list helper containers: %w", err)
		}
		for _, s := range states {
			rest := strings.TrimPrefix(strings.TrimPrefix(s.Name, "/"), prefix)
			ours := slices.ContainsFunc(volumes, func(v string) bool { return strings.HasPrefix(rest, writerKey(v)+"-") })
			// A name without the key comes from an earlier version, whose process no longer runs.
			if !ours && !safetySuffix.MatchString(rest) && !slices.Contains(ids, s.ID) {
				continue
			}
			if err := rt.Remove(ctx, s.ID, true); err != nil {
				return fmt.Errorf("remove helper container %s: %w", s.Name, err)
			}
		}
	}
	return nil
}

// UnfinishedRestoreLister lists the volumes whose restore runs or waits for a decision.
type UnfinishedRestoreLister interface {
	ListUnfinishedVolumeRestores(ctx context.Context) ([]store.UnfinishedVolumeRestore, error)
}

// UnsettledRestoreLister also lists the point-in-time restores of databases that are not settled.
type UnsettledRestoreLister interface {
	UnfinishedRestoreLister
	ListHeldPITRRestores(ctx context.Context) ([]store.PITRRestoreHistory, error)
}

// UnfinishedRestorePatterns returns the name patterns of the safety copies that no cleanup may take, in the form
// store.VolumeListed reads: a restore that runs or waits for a decision may still need them.
func UnfinishedRestorePatterns(ctx context.Context, st UnsettledRestoreLister) ([]string, error) {
	open, err := st.ListUnfinishedVolumeRestores(ctx)
	if err != nil {
		return nil, err
	}
	held, err := st.ListHeldPITRRestores(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(open)+len(held))
	for _, h := range held {
		out = append(out, SafetyCopyPattern(h.HeldVolume))
	}
	for _, u := range open {
		out = append(out, SafetyCopyPattern(store.ServiceVolumeName(u.App, u.VolumeName)))
	}
	return out, nil
}

// HoldVolumeRestore keeps volume restores of an app from starting until release is called. ok is false while one runs.
func (r *RestoreRunner) HoldVolumeRestore(serviceName string) (release func(), ok bool) {
	return r.volumeRestores.tryLock(serviceName, "")
}
