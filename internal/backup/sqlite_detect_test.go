package backup

import (
	"context"
	"io"
	"path"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/volumefiles"
)

type fakeSqliteVolume map[string]string

func (f fakeSqliteVolume) VolumeList(_ context.Context, _, dir string, _ int) ([]volumefiles.Entry, bool, error) {
	seen := map[string]bool{}
	var out []volumefiles.Entry
	for p, body := range f {
		rel := p
		if dir != "" {
			if !strings.HasPrefix(p, dir+"/") {
				continue
			}
			rel = strings.TrimPrefix(p, dir+"/")
		}
		name, rest, nested := strings.Cut(rel, "/")
		if seen[name] {
			continue
		}
		seen[name] = true
		e := volumefiles.Entry{Name: name, Path: path.Join(dir, name), Type: "file", Size: int64(len(body))}
		if nested && rest != "" {
			e.Type = "dir"
		}
		out = append(out, e)
	}
	return out, false, nil
}

func (f fakeSqliteVolume) VolumeRead(_ context.Context, _, p string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(f[p])), nil
}

func TestDetectSqlite_ChecksHeader(t *testing.T) {
	db := string(sqliteMagic) + "rest"
	v := fakeSqliteVolume{
		"data/app.bin":   db,
		"fake.db":        "not a database at all",
		"secret/keys.db": db,
	}
	got, _, err := DetectSqlite(context.Background(), v, "vol", func(rel string) bool { return rel == "secret" })
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Path != "data/app.bin" {
		t.Fatalf("found = %+v, want data/app.bin only", got)
	}
}
