package backup

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/store"
)

const (
	// MaxVolumeExcludes and maxExcludeLength bound the argument list handed to tar and restic.
	MaxVolumeExcludes = 50
	maxExcludeLength  = 256
)

// excludeForbidden are characters with a meaning to a shell or to one engine's pattern
// syntax. Only * is a wildcard, because tar, restic and path.Match agree on it.
const excludeForbidden = "\\[]{}?!$`;|&<>\"'"

// NormalizeExcludes validates user exclude paths and returns them relative to the volume root.
func NormalizeExcludes(paths []string) ([]string, error) {
	// ref: f9068fda9ffa
	out := make([]string, 0, len(paths))
	for _, raw := range paths {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		p, err := normalizeExclude(p)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	if len(out) > MaxVolumeExcludes {
		return nil, fmt.Errorf("at most %d exclude paths are allowed", MaxVolumeExcludes)
	}
	return out, nil
}

func normalizeExclude(p string) (string, error) {
	if len(p) > maxExcludeLength {
		return "", fmt.Errorf("an exclude path is limited to %d characters", maxExcludeLength)
	}
	if !utf8.ValidString(p) || strings.ContainsFunc(p, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return "", errors.New("exclude paths must be printable text")
	}
	if strings.ContainsAny(p, excludeForbidden) {
		return "", fmt.Errorf("exclude path %q has a character that is not allowed, use a folder or file path with * as the only wildcard", p)
	}
	rel := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(p, "./"), "/"), "/")
	named := false
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("exclude path %q must stay inside the volume, without empty, . or .. parts", p)
		}
		if strings.Contains(seg, "**") {
			return "", fmt.Errorf("exclude path %q uses **, which is not supported", p)
		}
		named = named || seg != "*"
	}
	if !named {
		return "", fmt.Errorf("exclude path %q would leave out everything", p)
	}
	return rel, nil
}

// excludeMatch reports whether pattern covers rel or a folder above it.
func excludeMatch(pattern, rel string) bool {
	want, have := strings.Split(pattern, "/"), strings.Split(rel, "/")
	if len(have) < len(want) {
		return false
	}
	for i, seg := range want {
		if ok, err := path.Match(seg, have[i]); err != nil || !ok {
			return false
		}
	}
	return true
}

func excludedByAny(patterns []string, rel string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool { return excludeMatch(p, rel) })
}

// tarExcludes anchors user paths at the archive root: a bare pattern would match at any depth.
func tarExcludes(paths []string) []string { return prefixAll("./", paths) }

// resticExcludes anchors user paths at the mount the snapshot is taken from.
func resticExcludes(paths []string) []string { return prefixAll(volumeMountPath+"/", paths) }

func prefixAll(prefix string, paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, prefix+p)
	}
	return out
}

// ExcludeRecorder keeps the exclude list a backup was taken with.
type ExcludeRecorder interface {
	SetBackupExcludes(ctx context.Context, id string, paths []string) error
}

// volumePolicy reads a volume's policy; no saved policy is the zero value.
func (r *Runner) volumePolicy(ctx context.Context, serviceName, volumeName string) (store.VolumeBackupPolicy, error) {
	if r.Volume == nil || r.Volume.Policies == nil {
		return store.VolumeBackupPolicy{}, nil
	}
	p, err := r.Volume.Policies.GetVolumeBackupPolicy(ctx, serviceName, volumeName)
	if err != nil && !errors.Is(err, store.ErrVolumeBackupPolicyNotFound) {
		return store.VolumeBackupPolicy{}, fmt.Errorf("load volume backup policy: %w", err)
	}
	return p, nil
}

// PostHookRecorder keeps the post-hook a backup was taken with.
type PostHookRecorder interface {
	SetBackupPostHook(ctx context.Context, id, hook string) error
}

// recordPostHook saves the volume's post-hook on the backup, so a restore of it can run the hook.
func (r *Runner) recordPostHook(ctx context.Context, historyID, serviceName, volumeName string) error {
	hook := ""
	if r.Volume != nil && r.Volume.Quiesce != nil {
		policy, err := r.volumePolicy(ctx, serviceName, volumeName)
		if err != nil {
			return err
		}
		hook = policy.PostHook
	}
	rec, ok := r.Store.(PostHookRecorder)
	if !ok {
		if hook == "" {
			return nil
		}
		return errors.New("history store cannot record the post-backup hook")
	}
	if err := rec.SetBackupPostHook(ctx, historyID, hook); err != nil {
		return fmt.Errorf("record the post-backup hook: %w", err)
	}
	return nil
}

type fullVolumeKey struct{}

// WithoutUserExcludes makes volume backups under ctx ignore the user's exclude paths, for a
// snapshot that a rollback puts back over the live volume. Protected files still stay out.
func WithoutUserExcludes(ctx context.Context) context.Context {
	return context.WithValue(ctx, fullVolumeKey{}, true)
}

// userExcludes returns the volume's exclude paths and records them on the backup before it
// runs. They are checked again here, so a row edited by hand cannot reach the archiver.
func (r *Runner) userExcludes(ctx context.Context, historyID, serviceName, volumeName string) ([]string, error) {
	if full, _ := ctx.Value(fullVolumeKey{}).(bool); full {
		return nil, nil
	}
	policy, err := r.volumePolicy(ctx, serviceName, volumeName)
	if err != nil {
		return nil, err
	}
	paths, err := NormalizeExcludes(policy.Excludes)
	if err != nil {
		return nil, fmt.Errorf("saved exclude paths are not valid: %w", err)
	}
	if len(paths) == 0 {
		return nil, nil
	}
	rec, ok := r.Store.(ExcludeRecorder)
	if !ok {
		return nil, errors.New("history store cannot record what this backup leaves out")
	}
	if err := rec.SetBackupExcludes(ctx, historyID, paths); err != nil {
		return nil, fmt.Errorf("record what this backup leaves out: %w", err)
	}
	return paths, nil
}
