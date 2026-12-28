package backup

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/volumefiles"
)

// Bounds of one scan: every list and read may start a helper container.
const (
	sqliteScanDepth = 3
	sqliteScanDirs  = 40
	sqliteScanReads = 40
	sqliteScanFound = 10
)

// SqliteVolume is the read access a scan needs.
type SqliteVolume interface {
	VolumeList(ctx context.Context, volume, dir string, limit int) ([]volumefiles.Entry, bool, error)
	VolumeRead(ctx context.Context, volume, path string) (io.ReadCloser, error)
}

// SqliteFile is a file whose header says it is a SQLite database.
type SqliteFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// IsSqlite reports whether the file starts with the SQLite header.
func IsSqlite(ctx context.Context, v SqliteVolume, volume, p string) (bool, error) {
	// ref: fb215146d924
	rc, err := v.VolumeRead(ctx, volume, p)
	if err != nil {
		return false, fmt.Errorf("backup: read %q: %w", p, err)
	}
	defer func() { _ = rc.Close() }()
	head := make([]byte, len(sqliteMagic))
	if _, err := io.ReadFull(rc, head); err != nil {
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return false, nil
		}
		return false, fmt.Errorf("backup: read %q: %w", p, err)
	}
	return bytes.Equal(head, sqliteMagic), nil
}

func likelySqliteName(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".db", ".sqlite", ".sqlite3", ".db3":
		return true
	}
	return false
}

// DetectSqlite walks a volume within fixed bounds and returns the databases it
// finds. skip names paths that must not be read. truncated means the scan stopped early.
func DetectSqlite(ctx context.Context, v SqliteVolume, volume string, skip func(rel string) bool) (found []SqliteFile, truncated bool, err error) {
	type dir struct {
		path  string
		depth int
	}
	queue := []dir{{path: ""}}
	var candidates []volumefiles.Entry
	for listed := 0; len(queue) > 0; listed++ {
		if listed >= sqliteScanDirs {
			truncated = true
			break
		}
		d := queue[0]
		queue = queue[1:]
		entries, more, err := v.VolumeList(ctx, volume, d.path, 0)
		if err != nil {
			return nil, false, fmt.Errorf("backup: list volume: %w", err)
		}
		truncated = truncated || more
		for _, e := range entries {
			rel := path.Join(d.path, e.Name)
			if skip != nil && skip(rel) {
				continue
			}
			switch e.Type {
			case "dir":
				if d.depth+1 < sqliteScanDepth {
					queue = append(queue, dir{path: rel, depth: d.depth + 1})
				} else {
					truncated = true
				}
			case "file":
				if e.Size >= int64(len(sqliteMagic)) {
					e.Path = rel
					candidates = append(candidates, e)
				}
			}
		}
	}
	// Database-looking names are read first so the read bound rarely costs a hit.
	sort.SliceStable(candidates, func(i, j int) bool {
		return likelySqliteName(candidates[i].Name) && !likelySqliteName(candidates[j].Name)
	})
	for i, c := range candidates {
		if i >= sqliteScanReads || len(found) >= sqliteScanFound {
			truncated = true
			break
		}
		ok, err := IsSqlite(ctx, v, volume, c.Path)
		if err != nil {
			return nil, false, err
		}
		if ok {
			found = append(found, SqliteFile{Path: c.Path, Size: c.Size})
		}
	}
	return found, truncated, nil
}
