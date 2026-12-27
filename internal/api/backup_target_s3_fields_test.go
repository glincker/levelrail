package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestBackupTargetS3Fields(t *testing.T) {
	check := func(endpoint, bucket string) error {
		return validateBackupTargetFields("n", store.BackupProviderCustom, endpoint, "r", bucket)
	}
	if err := check("https://s3.example.com", "backups"); err != nil {
		t.Errorf("valid target refused: %v", err)
	}
	if check("s3.example.com", "backups") == nil || check("https://s3.example.com", "s3://backups") == nil {
		t.Error("bad endpoint or bucket accepted")
	}
}
