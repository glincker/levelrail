package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

// sbomOnly serves stored SBOM documents; every other SupplyChainService call would panic.
type sbomOnly struct {
	SupplyChainService
	docs map[string]string
}

func (s sbomOnly) OpenSBOM(_ context.Context, _, id string) ([]byte, supplychain.Record, error) {
	d, ok := s.docs[id]
	if !ok {
		return nil, supplychain.Record{}, supplychain.ErrNoSBOM
	}
	return []byte(d), supplychain.Record{}, nil
}

const (
	sbomBefore = `{"bomFormat":"CycloneDX","components":[{"name":"openssl","version":"3.0.1","purl":"pkg:deb/openssl@3.0.1"},{"name":"left-pad","version":"1.0.0","purl":"pkg:npm/left-pad@1.0.0"}]}`
	sbomAfter  = `{"bomFormat":"CycloneDX","components":[{"name":"openssl","version":"3.0.2","purl":"pkg:deb/openssl@3.0.2"},{"name":"zlib","version":"1.3","purl":"pkg:deb/zlib@1.3"}]}`
)

func TestCompareListsPackageChangesOfTwoSeededSBOMs(t *testing.T) {
	rt, db, _, _ := newWebhookQueueRouter(t)
	ctx := context.Background()
	rt.supplyChain = sbomOnly{docs: map[string]string{"da_a": sbomBefore, "da_b": sbomAfter}}
	from := seedFailedAttempt(t, db, "da_a", store.DeployAttemptSourceWebhook, "sha1", "", "")
	to := seedFailedAttempt(t, db, "da_b", store.DeployAttemptSourceWebhook, "sha2", "", "")

	c := rt.compareChanges(ctx, "web", &from, &to, nil)
	p := c.Packages
	if p.State != comparePackagesOK || len(p.Added) != 1 || p.Added[0].Name != "zlib" || len(p.Removed) != 1 || p.Removed[0].Name != "left-pad" || len(p.Changed) != 1 || p.Changed[0].From != "3.0.1" || p.Changed[0].To != "3.0.2" {
		t.Fatalf("packages = %+v", p)
	}
	if c.Migrations == nil {
		t.Fatal("migrations must be [] not null")
	}
}

func TestCompareSaysWhyThereIsNoPackageDiff(t *testing.T) {
	rt, db, _, _ := newWebhookQueueRouter(t)
	from := seedFailedAttempt(t, db, "da_a", store.DeployAttemptSourceWebhook, "sha1", "", "")
	to := seedFailedAttempt(t, db, "da_b", store.DeployAttemptSourceWebhook, "sha2", "", "")
	if got := rt.comparePackages(context.Background(), "web", &from, &to); got.State != comparePackagesOff {
		t.Fatalf("no supply chain: state = %q", got.State)
	}
	rt.supplyChain = sbomOnly{docs: map[string]string{"da_a": sbomBefore}}
	got := rt.comparePackages(context.Background(), "web", &from, &to)
	if got.State != comparePackagesNotScanned || !strings.Contains(got.Note, "newer deploy") {
		t.Fatalf("one side unscanned: %+v", got)
	}
}

func TestChangeSummaryNamesEnvKeysNeverValues(t *testing.T) {
	rt, db, _, _ := newWebhookQueueRouter(t)
	ctx := context.Background()
	mk := func(id, sha string, at time.Time, env []store.DeployAttemptEnvKey) {
		a := store.DeployAttempt{ID: id, ServiceName: "web", Image: "web:" + sha, CommitSHA: sha, Source: store.DeployAttemptSourceWebhook, Status: store.DeployAttemptStatusSucceeded, StartedAt: at, Snapshot: store.DeployAttemptSnapshot{Env: env}}
		if err := db.SaveDeployAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	mk("da_1", "sha1", now.Add(-time.Hour), []store.DeployAttemptEnvKey{{Key: "A", Kind: store.DeployAttemptEnvKindLiteral, Value: "one"}})
	mk("da_2", "sha2", now, []store.DeployAttemptEnvKey{{Key: "A", Kind: store.DeployAttemptEnvKindLiteral, Value: "SECRET-VALUE"}, {Key: "NEW_KEY", Kind: store.DeployAttemptEnvKindSecret}})
	got := rt.changeSummaryFor(ctx, "web", "da_2")
	if !strings.Contains(got, "NEW_KEY added") || !strings.Contains(got, "A changed") || strings.Contains(got, "SECRET-VALUE") || strings.Contains(got, "one") {
		t.Fatalf("summary = %q", got)
	}
}
