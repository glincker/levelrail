package cpbackup

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// InstallBackups is the complete backups one install left at a destination, newest first.
type InstallBackups struct {
	InstallID string
	Backups   []Remote
}

// ListInstalls finds every install with a complete backup, most recently backed up first.
func ListInstalls(ctx context.Context, b Bucket) ([]InstallBackups, error) {
	remotes, err := listRemotes(ctx, b, Prefix+"/")
	if err != nil {
		return nil, err
	}
	var out []InstallBackups
	index := map[string]int{}
	for _, r := range remotes {
		id, _, err := ParseKey(r.Key)
		if err != nil || !r.Complete {
			continue
		}
		i, ok := index[id]
		if !ok {
			i, index[id] = len(out), len(out)
			out = append(out, InstallBackups{InstallID: id})
		}
		out[i].Backups = append(out[i].Backups, r)
	}
	return out, nil
}

// LatestEscrowKey returns the newest escrow bundle of one install, or "" when the bucket holds none.
func LatestEscrowKey(ctx context.Context, b Bucket, installID string) (string, error) {
	var keys []string
	token := ""
	for {
		page, err := b.List(ctx, EscrowPrefix+"/"+installID+"/", token, listPageSize)
		if err != nil {
			return "", fmt.Errorf("list escrow bundles: %w", err)
		}
		for _, o := range page.Objects {
			if strings.HasSuffix(o.Key, ".escrow.age") {
				keys = append(keys, o.Key)
			}
		}
		if token = page.Next; token == "" {
			break
		}
	}
	if len(keys) == 0 {
		return "", nil
	}
	sort.Strings(keys)
	return keys[len(keys)-1], nil
}
