package backup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

type memDrillStorage struct {
	objs    map[string][]byte
	corrupt bool
	failPut bool
	failGet bool
	deleted int
}

func (m *memDrillStorage) Upload(_ context.Context, _ Destination, key string, r io.Reader, _ int64) error {
	if m.failPut {
		return errors.New("denied")
	}
	b, _ := io.ReadAll(r)
	if m.corrupt {
		// Flip the byte: overwriting with a constant is a no-op when the random sample already holds it.
		b = append([]byte{b[0] ^ 0xff}, b[1:]...)
	}
	m.objs[key] = b
	return nil
}

func (m *memDrillStorage) Download(_ context.Context, _ Destination, key string) (io.ReadCloser, error) {
	if m.failGet {
		return nil, errors.New("missing")
	}
	return io.NopCloser(bytes.NewReader(m.objs[key])), nil
}

func (m *memDrillStorage) Delete(_ context.Context, _ Destination, key string) error {
	delete(m.objs, key)
	m.deleted++
	return nil
}

func TestRunDrill(t *testing.T) {
	cases := []struct {
		name      string
		st        *memDrillStorage
		wantOK    bool
		wantStage string
	}{
		{"round trip passes and cleans up", &memDrillStorage{objs: map[string][]byte{}}, true, ""},
		{"upload failure is reported", &memDrillStorage{objs: map[string][]byte{}, failPut: true}, false, "upload"},
		{"download failure still cleans up", &memDrillStorage{objs: map[string][]byte{}, failGet: true}, false, "download"},
		{"corrupt readback fails the compare", &memDrillStorage{objs: map[string][]byte{}, corrupt: true}, false, "compare"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := runDrill(context.Background(), tc.st, Destination{}, 64)
			if rep.OK != tc.wantOK || rep.Stage != tc.wantStage {
				t.Fatalf("report = %+v, want ok=%v stage=%q", rep, tc.wantOK, tc.wantStage)
			}
			if tc.wantStage != "upload" && (!rep.CleanedUp || len(tc.st.objs) != 0) {
				t.Errorf("sample object left behind: %+v", rep)
			}
			for k := range tc.st.objs {
				if !strings.HasPrefix(k, DrillObjectPrefix) {
					t.Errorf("key %q outside the drill prefix", k)
				}
			}
		})
	}
}

type lockedDrillStorage struct{ memDrillStorage }

func (l *lockedDrillStorage) Delete(context.Context, Destination, string) error {
	return errors.New("object lock: delete refused")
}

func TestRunDrill_DeleteProbeWarnsOnlyWhenSampleCouldBeDeleted(t *testing.T) {
	open := &memDrillStorage{objs: map[string][]byte{}}
	rep := runDrill(context.Background(), open, Destination{}, 64)
	if !rep.OK || !rep.DeleteAllowed || rep.Warning == "" {
		t.Fatalf("open bucket report = %+v, want ok with delete_allowed and a warning", rep)
	}
	locked := &lockedDrillStorage{memDrillStorage{objs: map[string][]byte{}}}
	rep = runDrill(context.Background(), locked, Destination{}, 64)
	if !rep.OK || rep.DeleteAllowed || rep.Warning != "" || rep.CleanedUp {
		t.Fatalf("locked bucket report = %+v, want ok, delete refused, no warning", rep)
	}
}
