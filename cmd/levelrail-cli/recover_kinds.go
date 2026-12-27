package main

import (
	"context"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Ids the server gives the two control plane backups.
const (
	recoverLocalSnapshotID = "local"
	recoverOffboxID        = "offbox"
)

func (r *recoverRunner) sendComposeBackup(ctx context.Context, row *recoverRow) (recoverWatch, error) {
	// ref: 6359561fe23e
	it := row.item
	run, err := r.client.TriggerComposeDBBackup(ctx, it.App, it.Service, it.TargetID)
	row.NewID = sanitizeServerText(run.ID)
	return func(ctx context.Context) (string, string, error) {
		runs, err := r.client.ListComposeDBBackupRuns(ctx, it.App, it.Service)
		for _, got := range runs {
			if got.ID == run.ID {
				return got.Status, got.Error, err
			}
		}
		return "", "", err
	}, err
}

func (r *recoverRunner) sendMail(ctx context.Context, row *recoverRow) (recoverWatch, error) {
	app := row.item.App
	job, err := r.client.RunMailBackup(ctx, app)
	row.NewID = sanitizeServerText(job.ID)
	return func(ctx context.Context) (string, string, error) {
		res, err := r.client.MailBackups(ctx, app)
		if res.Job == nil || res.Job.ID != job.ID {
			return "", "", err
		}
		return res.Job.State, res.Job.Error, err
	}, err
}

func (r *recoverRunner) sendControlPlane(ctx context.Context, row *recoverRow) (recoverWatch, error) {
	switch row.item.ID {
	case recoverLocalSnapshotID:
		// The server answers only once the snapshot is written.
		b, err := r.client.CreateControlPlaneBackup(ctx)
		row.NewID = sanitizeServerText(b.Name)
		return func(context.Context) (string, string, error) { return jobRFSucceeded, "", nil }, err
	case recoverOffboxID:
		return r.watchOffbox(row.item), r.client.RunControlPlaneOffboxBackup(ctx)
	}
	return nil, newValidationError("unknown control plane backup %q, update this command", row.ID)
}

func (r *recoverRunner) watchOffbox(it apiclient.RecoveryItem) recoverWatch {
	return func(ctx context.Context) (string, string, error) {
		st, err := r.client.GetControlPlaneDR(ctx)
		if err != nil || st.BackupRunning {
			return "", "", err
		}
		// An attempt no newer than the listed failure is the old one.
		at, perr := time.Parse(time.RFC3339Nano, st.LastAttemptAt)
		if perr != nil || !at.After(it.FailedAt) {
			return "", "", nil
		}
		if st.LastBackupError != "" {
			return jobRFFailed, st.LastBackupError, nil
		}
		return jobRFSucceeded, "", nil
	}
}
