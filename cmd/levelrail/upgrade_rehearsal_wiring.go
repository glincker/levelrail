package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// newUpgradeRehearsals shares the drill runner, so rehearsals and drills count against one cap.
func newUpgradeRehearsals(db *store.DB, prot *backup.Protection, logger *slog.Logger) *backup.UpgradeRehearsals {
	// ref: 47ccf5df4558
	rs := runtimesettings.New(db, os.LookupEnv)
	u := &backup.UpgradeRehearsals{
		Store:  db,
		Drills: prot.Drills,
		MaxBackupAge: func(ctx context.Context) time.Duration {
			return time.Duration(rs.Int(ctx, runtimesettings.KeyMajorUpgradeRestorePointMaxAgeHours)) * time.Hour
		},
		Expansion: func(ctx context.Context) int { return rs.Int(ctx, runtimesettings.KeyUpgradeRehearsalDataExpansion) },
		Logger:    logger,
	}
	u.SweepLeftovers()
	return u
}
