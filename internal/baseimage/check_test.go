package baseimage

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imageupdate"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

type memStore struct{ rows []store.BaseImage }

func (m *memStore) ListBaseImages(context.Context, string) ([]store.BaseImage, error) {
	return append([]store.BaseImage(nil), m.rows...), nil
}

func (m *memStore) SaveBaseImageCheck(_ context.Context, r store.BaseImage) error {
	for i := range m.rows {
		if m.rows[i].App == r.App && m.rows[i].Ref == r.Ref {
			m.rows[i] = r
		}
	}
	return nil
}

type fakeResolver struct {
	calls   []string
	digests map[string]string
}

func (f *fakeResolver) ManifestDigest(_ context.Context, ref string, auth *docker.RegistryAuth) (string, error) {
	f.calls = append(f.calls, ref)
	if auth != nil {
		panic("credentials must never be sent")
	}
	if d, ok := f.digests[ref]; ok {
		return d, nil
	}
	return "", imageupdate.ErrRateLimited
}

type fakeComparer struct {
	before, after supplychain.Counts
	calls         int
}

func (f *fakeComparer) CompareImages(context.Context, string, string, string) (supplychain.Counts, supplychain.Counts, error) {
	f.calls++
	return f.before, f.after, nil
}

type fixedSettings map[string]int

func (f fixedSettings) Int(_ context.Context, k string) int { return f[k] }

func TestPassSharesLookupsStopsOnRateLimitAndClaimsFixFromFindings(t *testing.T) {
	st := &memStore{rows: []store.BaseImage{
		{App: "a", Ref: "docker.io/library/alpine:3", Digest: "sha256:old", Image: "a:1"},
		{App: "b", Ref: "docker.io/library/alpine:3", Digest: "sha256:old", Image: "b:1"},
		{App: "a", Ref: "ghcr.io/x/one:1", Digest: "sha256:old", Image: "a:1"},
		{App: "a", Ref: "ghcr.io/x/two:1", Digest: "sha256:old", Image: "a:1"},
	}}
	res := &fakeResolver{digests: map[string]string{"docker.io/library/alpine:3": "sha256:new"}}
	cmp := &fakeComparer{before: supplychain.Counts{High: 3}, after: supplychain.Counts{High: 1}}
	c := &Checker{Store: st, Resolver: res, Comparer: cmp, Settings: fixedSettings{
		runtimesettings.KeyBaseImageCheckHours: 24, runtimesettings.KeyBaseImageMaxChecksPerPass: 10,
		runtimesettings.KeyBaseImageMaxScansPerPass: 1,
	}, Now: func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }}
	if err := c.Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(res.calls) != 2 || cmp.calls != 1 {
		t.Fatalf("lookups = %v, scans = %d", res.calls, cmp.calls)
	}
	rep := Describe(st.rows, "a:1")
	if !rep.UpdateAvailable || !rep.SecurityFix || rep.Images[1].Error != CheckRateLimited || rep.Images[2].CheckedAt != nil {
		t.Fatalf("report = %+v", rep)
	}
	if got := Describe(st.rows, "a:2"); len(got.Images) != 0 {
		t.Fatalf("other build reported: %+v", got)
	}
}

func TestDescribeOnlyClaimsFixWhenFindingsDrop(t *testing.T) {
	row := store.BaseImage{Ref: "r", Digest: "o", LatestDigest: "n", ScannedDigest: "n", Image: "i"}
	for name, tc := range map[string]struct {
		before, after supplychain.Counts
		want          bool
	}{
		"fewer":         {supplychain.Counts{High: 2}, supplychain.Counts{High: 1}, true},
		"same":          {supplychain.Counts{High: 2}, supplychain.Counts{High: 2}, false},
		"more critical": {supplychain.Counts{Low: 9}, supplychain.Counts{Critical: 1}, false},
	} {
		row.OldCounts, row.NewCounts = encodeCounts(tc.before), encodeCounts(tc.after)
		got := Describe([]store.BaseImage{row}, "i")
		if got.SecurityFix != tc.want || !got.UpdateAvailable {
			t.Errorf("%s: %+v", name, got)
		}
	}
	row.OldCounts, row.NewCounts = "", ""
	if got := Describe([]store.BaseImage{row}, "i"); got.SecurityFix {
		t.Error("claimed a fix without scan data")
	}
}
