package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/ai"
	"github.com/glincker/levelrail/internal/nlquery"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// setupDatabaseAsk builds the question to SQL service; nil without a master key,
// since provider keys can only be read through the secrets manager.
func setupDatabaseAsk(db *store.DB, secretsManager *secrets.Manager, settings *runtimesettings.Service, brandName string, logger *slog.Logger) *nlquery.Service {
	if secretsManager == nil {
		return nil
	}
	read := func(ctx context.Context) nlquery.Settings {
		return nlquery.Settings{
			Enabled:          settings.Bool(ctx, runtimesettings.KeyDatabaseAskEnabled),
			MaxTables:        settings.Int(ctx, runtimesettings.KeyDatabaseAskMaxTables),
			MaxColumns:       settings.Int(ctx, runtimesettings.KeyDatabaseAskMaxColumns),
			MaxQuestionChars: settings.Int(ctx, runtimesettings.KeyDatabaseAskMaxQuestionChars),
			Timeout:          time.Duration(settings.Int(ctx, runtimesettings.KeyDatabaseAskTimeout)) * time.Second,
			PerUserPerMinute: settings.Int(ctx, runtimesettings.KeyDatabaseAskPerUserPerMinute),
		}
	}
	return nlquery.New(db, ai.NewVault(db, secretsManager, logger), read, brandName, logger).
		WithUsage(db, ai.LimitsFromEnv().MonthlyTokenBudget)
}
