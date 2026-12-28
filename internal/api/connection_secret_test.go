package api

import (
	"context"
	"testing"
)

type deletingConnSecrets struct {
	SecretSetter
	deleted string
}

func (d *deletingConnSecrets) DeleteValue(_ context.Context, service, _ string) error {
	d.deleted = service
	return nil
}

func TestDeleteConnectionSecretDeletes(t *testing.T) {
	s := &deletingConnSecrets{}
	rt := &Router{secrets: s}
	if err := rt.deleteConnectionSecret(context.Background(), proxmoxSecretsService); err != nil {
		t.Fatal(err)
	}
	if s.deleted != proxmoxSecretsService {
		t.Fatalf("deleted %q", s.deleted)
	}
}
