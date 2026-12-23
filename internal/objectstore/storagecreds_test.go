package objectstore

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

type fakeCredSecrets map[string]string

func (f fakeCredSecrets) Resolve(_ context.Context, svc, key string) (string, error) {
	if v, ok := f[svc+"/"+key]; ok {
		return v, nil
	}
	return "", fmt.Errorf("resolve: %w", secrets.ErrValueNotFound)
}

type fakeConnStore struct {
	targets  map[string]store.BackupTarget
	accounts map[string]store.CloudAccount
	meta     map[string]store.ConnectionMeta
}

func (f fakeConnStore) GetBackupTarget(_ context.Context, id string) (store.BackupTarget, error) {
	if t, ok := f.targets[id]; ok {
		return t, nil
	}
	return store.BackupTarget{}, store.ErrBackupTargetNotFound
}

func (f fakeConnStore) GetCloudAccount(_ context.Context, id string) (store.CloudAccount, error) {
	if a, ok := f.accounts[id]; ok {
		return a, nil
	}
	return store.CloudAccount{}, store.ErrCloudAccountNotFound
}

func (f fakeConnStore) GetConnectionMeta(_ context.Context, ref string) (store.ConnectionMeta, error) {
	if m, ok := f.meta[ref]; ok {
		return m, nil
	}
	return store.ConnectionMeta{}, store.ErrConnectionMetaNotFound
}

func TestStorageCredsFollowsTheReference(t *testing.T) {
	const ns = "backup-target/t1/"
	const key = `{"access_key_id":"AK","secret_access_key":"SK"}`
	aws := store.BackupTarget{ID: "t1", Provider: "aws", Bucket: "b"}
	at := func(endpoint string) store.BackupTarget {
		return store.BackupTarget{ID: "t1", Provider: "custom", Endpoint: endpoint, Bucket: "b"}
	}
	minio := store.BackupTarget{ID: "src", Provider: "custom", Endpoint: "https://minio.example.com"}
	acct := store.CloudAccount{ID: "prod", Provider: "aws", CredentialRef: "cloud-account/prod", Status: store.CloudAccountStatusActive}
	with := func(mut func(*store.CloudAccount)) store.CloudAccount { a := acct; mut(&a); return a }

	tests := []struct {
		name    string
		target  store.BackupTarget
		ref     string
		account store.CloudAccount
		source  store.BackupTarget
		meta    map[string]store.ConnectionMeta
		secrets map[string]string
		want    string
	}{
		{name: "account key", target: aws, ref: "cloudaccount:prod", want: "SK"},
		{name: "account key on a regional host", target: at("https://s3.eu-central-1.amazonaws.com"), ref: "cloudaccount:prod", want: "SK"},
		{name: "own key wins", target: aws, ref: "cloudaccount:prod", secrets: map[string]string{ns + accessKeyIDKey: "own", ns + secretAccessKeyKey: "ownsecret"}, want: "ownsecret"},
		{name: "foreign host", target: at("https://s3.amazonaws.com.evil.example"), ref: "cloudaccount:prod"},
		{name: "customer machine on the provider domain", target: at("https://ec2-1-2-3-4.compute-1.amazonaws.com"), ref: "cloudaccount:prod"},
		{name: "plain http", target: at("http://s3.amazonaws.com"), ref: "cloudaccount:prod"},
		{name: "account of one team, even with an instance sidecar", target: aws, ref: "cloudaccount:prod", account: with(func(a *store.CloudAccount) { a.TeamID = "org_x" }),
			meta: map[string]store.ConnectionMeta{"cloudaccount:prod": {ScopeType: store.ConnectionScopeInstance}}},
		{name: "narrowed later", target: aws, ref: "cloudaccount:prod", meta: map[string]store.ConnectionMeta{"cloudaccount:prod": {ScopeType: store.ConnectionScopeApp, ScopeID: "web"}}},
		{name: "disabled account", target: aws, ref: "cloudaccount:prod", account: with(func(a *store.CloudAccount) { a.Status = store.CloudAccountStatusDisabled })},
		{name: "role only", target: aws, ref: "cloudaccount:prod", secrets: map[string]string{"cloud-account/prod/token": `{"access_key_id":"AK","secret_access_key":"SK","role_arn":"arn:x"}`}}, //nolint:gosec // test fixture
		{name: "deleted account", target: aws, ref: "cloudaccount:gone"},
		{name: "provider ref obeys its default account", target: aws, ref: "nodeprovider:aws", account: with(func(a *store.CloudAccount) { a.ID, a.TeamID = "aws-default", "org_x" })},
		{name: "other target same endpoint", target: at("https://minio.example.com"), ref: "backup:src", source: minio, want: "SRC"},
		{name: "other target other port", target: at("https://minio.example.com:9000"), ref: "backup:src", source: minio},
		{name: "peer target", target: at("https://minio.example.com"), ref: "backup:src", source: store.BackupTarget{ID: "src", Endpoint: minio.Endpoint, Peer: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.account.ID == "" {
				tt.account = acct
			}
			secrets := fakeCredSecrets{ns + ConnectionRefKey: tt.ref, "cloud-account/prod/token": key,
				"backup-target/src/" + accessKeyIDKey: "SRCID", "backup-target/src/" + secretAccessKeyKey: "SRC"}
			for k, v := range tt.secrets {
				secrets[k] = v
			}
			creds := &StorageCreds{Secrets: secrets, Store: fakeConnStore{
				targets:  map[string]store.BackupTarget{"t1": tt.target, "src": tt.source},
				accounts: map[string]store.CloudAccount{tt.account.ID: tt.account}, meta: tt.meta,
			}}
			got, err := creds.Resolve(context.Background(), store.BackupTargetSecretsKey("t1"), secretAccessKeyKey)
			if tt.want != "" {
				if err != nil || got != tt.want {
					t.Fatalf("Resolve = %q, %v, want %q", got, err, tt.want)
				}
				return
			}
			if !errors.Is(err, ErrConnectionUnusable) || got != "" {
				t.Fatalf("Resolve = %q, %v, want ErrConnectionUnusable", got, err)
			}
		})
	}
}

type failingCredSecrets struct {
	fakeCredSecrets
	failKey string
}

var errSecretsDown = errors.New("secrets store is down")

func (f failingCredSecrets) Resolve(ctx context.Context, svc, key string) (string, error) {
	if key == f.failKey {
		return "", errSecretsDown
	}
	return f.fakeCredSecrets.Resolve(ctx, svc, key)
}

func TestConnectionRefReportsUnreadableSecrets(t *testing.T) {
	const ns = "backup-target/t1/"
	borrowed := fakeCredSecrets{ns + ConnectionRefKey: "cloudaccount:prod"}
	for name, tc := range map[string]struct {
		secrets fakeCredSecrets
		failKey string
		want    string
		wantErr error
	}{
		"borrowed":             {secrets: borrowed, want: "cloudaccount:prod"},
		"nothing stored":       {secrets: fakeCredSecrets{}},
		"own key wins":         {secrets: fakeCredSecrets{ns + accessKeyIDKey: "own", ns + ConnectionRefKey: "cloudaccount:prod"}},
		"own key unreadable":   {secrets: borrowed, failKey: accessKeyIDKey, wantErr: errSecretsDown},
		"reference unreadable": {secrets: borrowed, failKey: ConnectionRefKey, wantErr: errSecretsDown},
	} {
		t.Run(name, func(t *testing.T) {
			creds := &StorageCreds{Secrets: failingCredSecrets{fakeCredSecrets: tc.secrets, failKey: tc.failKey}}
			got, err := creds.ConnectionRef(context.Background(), "t1")
			if got != tc.want || !errors.Is(err, tc.wantErr) {
				t.Fatalf("ConnectionRef = %q, %v, want %q, %v", got, err, tc.want, tc.wantErr)
			}
			if tc.wantErr == nil {
				return
			}
			if v, err := creds.Resolve(context.Background(), store.BackupTargetSecretsKey("t1"), accessKeyIDKey); v != "" || !errors.Is(err, tc.wantErr) {
				t.Fatalf("Resolve = %q, %v, want %v", v, err, tc.wantErr)
			}
		})
	}
}
