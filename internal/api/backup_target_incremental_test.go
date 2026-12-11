package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func TestIncrementalProblem(t *testing.T) {
	for _, tc := range []struct {
		provider, key, pass string
		ok                  bool
	}{
		{"aws", "", "", true},
		{"local", "", "", true},
		{"sftp", "KEY", "", true},
		{"sftp", "", "", false},
		{"sftp", "KEY", "p", false},
		{"webdav", "", "", false},
	} {
		if got := incrementalProblem(tc.provider, tc.key, tc.pass) == ""; got != tc.ok {
			t.Errorf("%s key=%q pass=%q: ok=%v", tc.provider, tc.key, tc.pass, got)
		}
	}
}

type memBackupSecrets map[string]string

func (m memBackupSecrets) SetValue(_ context.Context, service, key, value string) error {
	m[service+"/"+key] = value
	return nil
}

func (m memBackupSecrets) Resolve(_ context.Context, service, key string) (string, error) {
	v, ok := m[service+"/"+key]
	if !ok {
		return "", secrets.ErrValueNotFound
	}
	return v, nil
}

func TestEnsureResticPasswordIsNeverReplaced(t *testing.T) {
	mem := memBackupSecrets{}
	rt := &Router{backupSecrets: mem}
	if err := rt.ensureResticPassword(context.Background(), "t1"); err != nil {
		t.Fatal(err)
	}
	key := store.BackupTargetSecretsKey("t1") + "/" + backup.ResticPasswordKey
	first := mem[key]
	if len(first) < 40 {
		t.Fatalf("password too short: %d", len(first))
	}
	if err := rt.ensureResticPassword(context.Background(), "t1"); err != nil {
		t.Fatal(err)
	}
	if mem[key] != first {
		t.Fatal("repository password was replaced")
	}
}
