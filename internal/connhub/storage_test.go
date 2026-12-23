package connhub

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func allow(Connection) bool { return true }

func srcConn(kind, provider string, caps ...string) Connection {
	return Connection{Ref: kind + ":" + provider, Kind: kind, Provider: provider, Label: provider, ScopeType: "instance", Capabilities: caps}
}

// One case per table row: what a consumer of each storage provider is offered.
func TestCompatibleCompatibilityTableRows(t *testing.T) {
	t.Parallel()
	cases := []struct {
		storage     string
		conn        Connection
		wantMode    string
		wantMatch   bool
		wantFull    bool
		wantDerive  bool
		wantDeepURL bool
	}{
		{"aws", srcConn(KindCloudAccount, "aws", CapObjectStorage), ReuseAsIs, true, true, false, false},
		{"scaleway", srcConn(KindNodeProvider, "scaleway", CapObjectStorage), ReuseAsIs, true, true, false, false},
		{"r2", srcConn(KindCloudflareHub, "cloudflare", CapObjectStorageDerive), ReuseDerive, true, false, true, false},
		{"spaces", srcConn(KindNodeProvider, "digitalocean", CapObjectStorageDerive), ReuseDerive, true, false, true, false},
		{"gcs", srcConn(KindCloudAccount, "gcp", CapObjectStorageDerive), ReuseDerive, true, false, true, false},
		{"vultr", srcConn(KindNodeProvider, "vultr", CapObjectStorageDerive), ReuseDerive, true, false, true, false},
		{"hetzner", srcConn(KindNodeProvider, "hetzner"), ReuseNone, false, false, false, true},
		{"ovh", srcConn(KindNodeProvider, "ovh", CapObjectStorage), ReuseBackupOnly, false, false, false, false},
		{"backblaze", srcConn(KindNodeProvider, "backblaze", CapObjectStorage), ReuseBackupOnly, false, false, false, false},
		{"wasabi", srcConn(KindNodeProvider, "wasabi", CapObjectStorage), ReuseBackupOnly, false, false, false, false},
		{"minio", srcConn(KindNodeProvider, "minio", CapObjectStorage), ReuseBackupOnly, false, false, false, false},
	}
	if len(cases) != len(StorageRules()) {
		t.Fatalf("table has %d rows, test covers %d", len(StorageRules()), len(cases))
	}
	for _, tc := range cases {
		m := Compatible(Consumer{Storage: tc.storage}, []Connection{tc.conn}, Target{}, allow)
		if m.Mode != tc.wantMode || (len(m.Candidates) == 1) != tc.wantMatch || (m.DeepLink != "") != tc.wantDeepURL {
			t.Errorf("%s: mode=%s candidates=%d link=%q", tc.storage, m.Mode, len(m.Candidates), m.DeepLink)
			continue
		}
		if tc.wantMatch && (m.Candidates[0].FullAccountKey != tc.wantFull || m.Candidates[0].NeedsDerive != tc.wantDerive) {
			t.Errorf("%s: flags full=%v derive=%v", tc.storage, m.Candidates[0].FullAccountKey, m.Candidates[0].NeedsDerive)
		}
	}
}

func TestCompatibleBackupOnlyReusesSavedTargets(t *testing.T) {
	t.Parallel()
	b := srcConn(KindBackup, "custom", CapObjectStorage)
	b.Host = "s3.us-west-000.backblazeb2.com"
	m := Compatible(Consumer{Storage: "backblaze"}, []Connection{b}, Target{}, allow)
	if len(m.Candidates) != 1 || m.Candidates[0].Kind != KindBackup {
		t.Fatalf("candidates = %+v", m.Candidates)
	}
	if m := Compatible(Consumer{Storage: "wasabi"}, []Connection{b}, Target{}, allow); len(m.Candidates) != 0 {
		t.Errorf("other host matched: %+v", m.Candidates)
	}
}

func TestCompatibleNeverReturnsAnotherTeamsConnection(t *testing.T) {
	t.Parallel()
	mine := srcConn(KindCloudAccount, "aws", CapObjectStorage)
	mine.Ref, mine.ScopeType, mine.ScopeID = "cloudaccount:mine", "org", "team_a"
	theirs := mine
	theirs.Ref, theirs.ScopeID = "cloudaccount:theirs", "team_b"
	denied := mine
	denied.Ref = "cloudaccount:denied"
	grant := func(c Connection) bool { return c.Ref != denied.Ref }
	m := Compatible(Consumer{Storage: "aws"}, []Connection{mine, theirs, denied}, Target{Type: "org", ID: "team_a", TeamID: "team_a"}, grant)
	if len(m.Candidates) != 1 || m.Candidates[0].Ref != "cloudaccount:mine" {
		t.Fatalf("candidates = %+v, want only the caller's own team", m.Candidates)
	}
	if m := Compatible(Consumer{Storage: "aws"}, []Connection{mine}, Target{TeamID: "team_a"}, nil); len(m.Candidates) != 0 {
		t.Errorf("nil grant check must return nothing, got %+v", m.Candidates)
	}
}

type fakeNodeProviders struct{}

func (fakeNodeProviders) ListNodeProviderConnections(context.Context) ([]store.NodeProviderConnection, error) {
	at := time.Now()
	return []store.NodeProviderConnection{{Provider: "scaleway", Label: "ops", ConnectedBy: "ana", ConnectedAt: at, LastTestedAt: &at, LastTestOK: true, Notes: "SECRETNOTE"}}, nil
}

type fakeCloudAccounts struct{}

func (fakeCloudAccounts) ListCloudAccounts(context.Context, string) ([]store.CloudAccount, error) {
	return []store.CloudAccount{{ID: "ca1", Provider: "aws", DisplayName: "prod", TeamID: "team_a", CredentialRef: "SECRETREF", Config: json.RawMessage(`{"k":"SECRETCFG"}`), Status: "active"}}, nil
}

type fakeBackups struct{}

func (fakeBackups) ListBackupTargets(context.Context) ([]store.BackupTarget, error) {
	return []store.BackupTarget{{ID: "bt1", Name: "nightly", Provider: "r2", Endpoint: "https://x.r2.cloudflarestorage.com", Bucket: "SECRETBUCKET"}}, nil
}

type fakeHub struct{}

func (fakeHub) GetCloudflareHub(context.Context) (*store.CloudflareHub, error) {
	return &store.CloudflareHub{SecretRef: "SECRETHUB", AccountID: "ACCT", LastCheck: "SECRETJSON"}, nil
}

func TestStorageAdaptersExposeMetadataOnly(t *testing.T) {
	t.Parallel()
	s := New(Sources{NodeProviders: fakeNodeProviders{}, CloudAccounts: fakeCloudAccounts{}, BackupTargets: fakeBackups{}, CloudflareHub: fakeHub{}}, nil)
	list, err := s.List(context.Background(), Filter{})
	if err != nil || len(list) != 4 {
		t.Fatalf("list = %d, %v", len(list), err)
	}
	conns := map[string]Connection{}
	for _, c := range list {
		conns[c.Ref] = c
	}
	if c := conns["cloudaccount:ca1"]; c.ScopeType != "org" || c.ScopeID != "team_a" {
		t.Errorf("cloud account scope = %s/%s", c.ScopeType, c.ScopeID)
	}
	m := Compatible(Consumer{Storage: "aws"}, list, Target{TeamID: "team_a"}, allow)
	m2 := Compatible(Consumer{Storage: "r2"}, list, Target{}, allow)
	raw, _ := json.Marshal([]any{list, m, m2})
	for _, secret := range []string{"SECRETNOTE", "SECRETREF", "SECRETCFG", "SECRETBUCKET", "SECRETHUB", "SECRETJSON", "credential", "secret_ref", "token\":"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("serialized output contains %q", secret)
		}
	}
	if len(m.Candidates) != 1 || !m.Candidates[0].FullAccountKey {
		t.Errorf("aws candidates = %+v", m.Candidates)
	}
	if len(m2.Candidates) != 2 {
		t.Errorf("r2 candidates = %+v, want hub plus saved r2 target", m2.Candidates)
	}
}

type cloudRows []store.CloudAccount

func (r cloudRows) ListCloudAccounts(context.Context, string) ([]store.CloudAccount, error) {
	return r, nil
}

type providerRows []store.NodeProviderConnection

func (r providerRows) ListNodeProviderConnections(context.Context) ([]store.NodeProviderConnection, error) {
	return r, nil
}

// Only an enabled account holding a long lived key can feed object storage, and
// the provider row of a default account follows that account.
func TestObjectStorageNeedsAnEnabledStaticKey(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		method, status string
		want           bool
	}{
		{"access_key", store.CloudAccountStatusActive, true},
		{"api_key", store.CloudAccountStatusActive, true},
		{"access_key", store.CloudAccountStatusDisabled, false},
		{"role_assumption", store.CloudAccountStatusActive, false},
		{"assume_role", store.CloudAccountStatusActive, false},
		{"ambient", store.CloudAccountStatusActive, false},
		{"vault_aws", store.CloudAccountStatusActive, false},
		{"aws_sso", store.CloudAccountStatusActive, false},
	} {
		s := New(Sources{
			CloudAccounts: cloudRows{{ID: "aws-default", Provider: "aws", AuthMethod: tc.method, Status: tc.status}},
			NodeProviders: providerRows{{Provider: "aws", Method: "access_key"}},
		}, nil)
		list, err := s.List(context.Background(), Filter{})
		if err != nil || len(list) != 2 {
			t.Fatalf("list = %+v, %v", list, err)
		}
		got := ReusableFor(Consumer{Storage: "aws"}, list, Target{}, allow)
		if (len(got.Candidates) == 1) != tc.want {
			t.Errorf("%s/%s: candidates = %+v, want offered=%v", tc.method, tc.status, got.Candidates, tc.want)
		}
	}
	s := New(Sources{NodeProviders: providerRows{{Provider: "aws", Method: "assume_role"}}}, nil)
	list, _ := s.List(context.Background(), Filter{})
	if got := ReusableFor(Consumer{Storage: "aws"}, list, Target{}, allow); len(got.Candidates) != 0 {
		t.Errorf("role based provider offered: %+v", got.Candidates)
	}
}

func TestReusablePreselectsOnlyAWorkingKey(t *testing.T) {
	t.Parallel()
	for health, want := range map[string]bool{HealthOK: true, HealthUnknown: true, HealthExpired: false, HealthNeedsReconnect: false} {
		c := srcConn(KindBackup, "aws", CapObjectStorage)
		c.Health = health
		got := ReusableFor(Consumer{Storage: "aws"}, []Connection{c}, Target{}, allow)
		if len(got.Candidates) != 1 || got.Candidates[0].Preselected != want {
			t.Errorf("%s: candidates = %+v, want preselected=%v", health, got.Candidates, want)
		}
	}
}
