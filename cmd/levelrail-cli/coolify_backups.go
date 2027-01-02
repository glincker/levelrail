package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"

	"github.com/glincker/levelrail/internal/platformimport"
)

// coolifyS3Storage is the operator's connection detail for one Coolify S3 storage, which the
// importer cannot read from Coolify. The keys go only into the target create call.
type coolifyS3Storage struct {
	Name            string `json:"name"`
	Endpoint        string `json:"endpoint"`
	Region          string `json:"region"`
	Bucket          string `json:"bucket"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
}

type coolifyBackupRow struct {
	Frequency     string `json:"frequency"`
	Enabled       bool   `json:"enabled"`
	SaveS3        bool   `json:"save_s3"`
	S3StorageUUID string `json:"s3_storage_uuid"`
	S3Bucket      string `json:"s3_bucket"`
}

// readCoolifyS3Storages reads the file keyed by Coolify storage UUID. Errors never quote its content.
func readCoolifyS3Storages(path string) (map[string]coolifyS3Storage, error) {
	// ref: 3eaf2197ed25
	if path == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(path) //nolint:gosec // operator-named input file
	if err != nil {
		return nil, fmt.Errorf("read --s3-storages: %w", err)
	}
	var out map[string]coolifyS3Storage
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errors.New("--s3-storages is not a JSON object of storage UUID to settings")
	}
	return out, nil
}

// planCoolifyBackups maps the databases' scheduled backups onto the shared backup import plan.
// A storage with no entry is left for review with a manual command.
func planCoolifyBackups(ctx context.Context, coolify *CoolifyClient, dbs []platformimport.Database,
	storages map[string]coolifyS3Storage, opts backupPlanOptions, stderr io.Writer) *backupImport {
	disc := &platformimport.Discovery{}
	manual := map[string]string{}
	seen := map[string]bool{}
	for _, db := range dbs {
		var rows []coolifyBackupRow
		if err := coolify.do(ctx, "/databases/"+url.PathEscape(db.SourceID)+"/backups", &rows); err != nil {
			var apiErr *coolifyAPIError
			if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound {
				_, _ = fmt.Fprintf(stderr, "warning: could not read the backups of database %s, they are not included: %v\n", cleanDetail(db.Name), err)
			}
			continue
		}
		db.Backups = nil
		for _, r := range rows {
			b := platformimport.BackupSchedule{Schedule: platformimport.NormalizeSchedule(r.Frequency), Enabled: r.Enabled, Remote: r.SaveS3}
			if r.SaveS3 && r.S3StorageUUID != "" {
				b.DestinationID = r.S3StorageUUID
				if !seen[r.S3StorageUUID] {
					seen[r.S3StorageUUID] = true
					addCoolifyDestination(disc, manual, r, storages)
				}
			}
			db.Backups = append(db.Backups, b)
		}
		disc.Databases = append(disc.Databases, db)
	}
	imp := planDokployBackups(disc, opts)
	if imp == nil {
		return nil
	}
	for i := range imp.Targets {
		if hint, ok := manual[imp.Targets[i].SourceID]; ok {
			imp.Targets[i].State, imp.Targets[i].Detail = backupReview, hint
		}
	}
	return imp
}

func addCoolifyDestination(disc *platformimport.Discovery, manual map[string]string, r coolifyBackupRow, storages map[string]coolifyS3Storage) {
	s, ok := storages[r.S3StorageUUID]
	d := platformimport.BackupDestination{SourceID: r.S3StorageUUID, Name: s.Name, Endpoint: s.Endpoint, Region: s.Region, Bucket: s.Bucket,
		HasCredentials: s.AccessKeyID != "" && s.SecretAccessKey != ""}
	if d.Name == "" {
		d.Name = r.S3StorageUUID
	}
	if d.Bucket == "" {
		d.Bucket = r.S3Bucket
	}
	if !ok {
		bucket := d.Bucket
		if bucket == "" {
			bucket = "<BUCKET>"
		}
		manual[d.SourceID] = "no --s3-storages entry for Coolify storage " + cleanDetail(d.SourceID) + "; add one, or run: backup-targets create --name " +
			shellQuote(d.Name) + " --provider custom --endpoint <S3_ENDPOINT> --region <REGION> --bucket " + shellQuote(bucket) + " --access-key-id <id> --secret-access-key <key>"
	}
	disc.Destinations = append(disc.Destinations, d)
}

// coolifyS3Credentials hands the shared apply step the keys of one storage.
func coolifyS3Credentials(storages map[string]coolifyS3Storage) func(context.Context, string) (string, string, error) {
	return func(_ context.Context, id string) (string, string, error) {
		s, ok := storages[id]
		if !ok || s.AccessKeyID == "" || s.SecretAccessKey == "" {
			return "", "", platformimport.ErrNoCredentials
		}
		return s.AccessKeyID, s.SecretAccessKey, nil
	}
}
