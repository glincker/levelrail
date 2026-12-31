package cpbackup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var slotKeyPattern = regexp.MustCompile(`^(?:` + StandbyPrefix + `|` + ReplicaPrefix + `)/([^/]+)/slot-[ab]` + regexp.QuoteMeta(dataSuffix) + `$`)

// ErrManyInstalls means a prefix holds copies of more than one install, so none is picked.
var ErrManyInstalls = errors.New("the prefix holds copies from more than one install")

// SlotCopy is one standby or replica copy at the destination.
type SlotCopy struct {
	Key       string
	InstallID string
	// CreatedAt is what the manifest claims.
	CreatedAt time.Time
	// Skipped says why other copies were passed over.
	Skipped []string
	// Authenticated is true when the manifest signature matched the master key.
	Authenticated bool
	// Pin is the manifest that passed the checks.
	Pin *ManifestPin
}

// IsSlotPrefix reports whether prefix holds standby or replica copies rather than scheduled backups.
func IsSlotPrefix(prefix string) bool {
	// ref: 8830f696411e
	return strings.HasPrefix(prefix, StandbyPrefix+"/") || strings.HasPrefix(prefix, ReplicaPrefix+"/")
}

// ListSlots returns the copies under prefix newest first, and why any others were left out.
// The times come from manifests and are not verified.
func ListSlots(ctx context.Context, b Bucket, prefix string) (copies []SlotCopy, skipped []string, err error) {
	var keys []string
	installs := map[string]bool{}
	for token := ""; ; {
		page, err := b.List(ctx, prefix, token, listPageSize)
		if err != nil {
			return nil, nil, fmt.Errorf("list copies: %w", err)
		}
		for _, o := range page.Objects {
			if m := slotKeyPattern.FindStringSubmatch(o.Key); m != nil {
				keys = append(keys, o.Key)
				installs[m[1]] = true
			}
		}
		if token = page.Next; token == "" {
			break
		}
	}
	if len(installs) > 1 {
		names := make([]string, 0, len(installs))
		for id := range installs {
			names = append(names, id)
		}
		sort.Strings(names)
		return nil, nil, fmt.Errorf("%w: %s; add the install id to the prefix", ErrManyInstalls, strings.Join(names, ", "))
	}
	for _, key := range keys {
		m, err := FetchManifest(ctx, b, key)
		id := slotKeyPattern.FindStringSubmatch(key)[1]
		switch {
		case isNotFound(err):
			skipped = append(skipped, key+": it has no manifest")
		case errors.Is(err, ErrBadManifest):
			skipped = append(skipped, fmt.Sprintf("%s: %v", key, err))
		case err != nil:
			return nil, nil, fmt.Errorf("read the manifest of %s: %w", key, err)
		case m.Key != key || m.InstallID != id:
			skipped = append(skipped, key+": its manifest describes another object")
		default:
			copies = append(copies, SlotCopy{Key: key, InstallID: id, CreatedAt: m.CreatedAt})
		}
	}
	sort.Slice(copies, func(i, j int) bool { return copies[i].CreatedAt.After(copies[j].CreatedAt) })
	return copies, skipped, nil
}

// LatestSlot returns the newest copy under prefix that passes every restore check. With the
// master key at hand a signed copy wins over a newer unsigned one. On error only Skipped is set.
func LatestSlot(ctx context.Context, b Bucket, prefix string, opts RestoreOptions) (SlotCopy, error) {
	copies, skipped, err := ListSlots(ctx, b, prefix)
	if err != nil {
		return SlotCopy{}, err
	}
	canAuthenticate := opts.MasterKey != nil && opts.MasterKey.MAC != nil
	var unsigned []SlotCopy
	var last error
	for _, c := range copies {
		m, authenticated, err := verifySlot(ctx, b, c.Key, opts)
		if err == nil {
			c.CreatedAt, c.Authenticated, c.Pin = m.CreatedAt, authenticated, PinOf(m)
		}
		switch {
		case ctx.Err() != nil:
			return SlotCopy{}, ctx.Err()
		case err != nil:
			last = err
			skipped = append(skipped, fmt.Sprintf("%s: %v", c.Key, err))
		case canAuthenticate && !authenticated:
			unsigned = append(unsigned, c)
		default:
			for _, u := range unsigned {
				skipped = append(skipped, u.Key+": newer but not signed by this master key")
			}
			c.Skipped = skipped
			return c, nil
		}
	}
	if len(unsigned) > 0 {
		c := unsigned[0]
		c.Skipped = skipped
		return c, nil
	}
	if last != nil {
		return SlotCopy{Skipped: skipped}, fmt.Errorf("no copy under %s verifies: %w", prefix, last)
	}
	return SlotCopy{Skipped: skipped}, ErrNoReplica
}

func verifySlot(ctx context.Context, b Bucket, key string, opts RestoreOptions) (Manifest, bool, error) {
	src := NewBucketSource(b, key)
	m, err := src.ReadManifest(ctx)
	if err != nil {
		return Manifest{}, false, err
	}
	dir := filepath.Dir(opts.LivePath)
	if err := os.MkdirAll(dir, 0o750); err != nil { //nolint:gosec // operator-controlled data dir
		return Manifest{}, false, fmt.Errorf("create data dir: %w", err)
	}
	work, err := os.MkdirTemp(dir, restoreWorkPrefix+"*")
	if err != nil {
		return Manifest{}, false, fmt.Errorf("create work dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(work) }()
	var rep RestoreReport
	if _, _, err := verifyBackup(ctx, src, m, work, opts, &rep); err != nil {
		return Manifest{}, false, err
	}
	return m, rep.Authenticated, nil
}
