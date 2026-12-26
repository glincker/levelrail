package store

import (
	"context"
	"errors"
	"testing"
)

func TestDeleteRegistryCredentialInUseAndSecrets(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	cred := newTestRegistryCredential()
	if err := db.SaveRegistryCredential(ctx, cred); err != nil {
		t.Fatalf("save credential: %v", err)
	}
	key := RegistryCredentialSecretsKey(cred.ID)
	if _, err := db.ExecContext(ctx, `INSERT INTO service_secrets (service_name, wrapped_dek, created_at) VALUES (?, x'00', ?)`, key, cred.CreatedAt); err != nil {
		t.Fatalf("seed secret key: %v", err)
	}
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "ghcr.io/a/b", RegistryCredentialID: cred.ID}); err != nil {
		t.Fatalf("save service: %v", err)
	}
	secretRows := func() (n int) {
		t.Helper()
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM service_secrets WHERE service_name = ?`, key).Scan(&n); err != nil {
			t.Fatalf("count secrets: %v", err)
		}
		return n
	}

	var inUse *RegistryCredentialInUseError
	if err := db.DeleteRegistryCredential(ctx, cred.ID); !errors.As(err, &inUse) || len(inUse.Services) != 1 || inUse.Services[0] != "web" {
		t.Fatalf("delete in use error = %v, want in use by web", err)
	}
	if _, err := db.GetRegistryCredential(ctx, cred.ID); err != nil || secretRows() != 1 {
		t.Fatalf("refused delete changed state: err = %v, secrets = %d", err, secretRows())
	}

	if _, err := db.ExecContext(ctx, `UPDATE desired_services SET registry_credential_id = ''`); err != nil {
		t.Fatalf("detach: %v", err)
	}
	if err := db.DeleteRegistryCredential(ctx, cred.ID); err != nil {
		t.Fatalf("delete unused: %v", err)
	}
	if n := secretRows(); n != 0 {
		t.Fatalf("secret rows after delete = %d, want 0", n)
	}
}
