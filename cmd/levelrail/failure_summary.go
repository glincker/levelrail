package main

import (
	"context"
	"log/slog"

	"github.com/glincker/levelrail/internal/ai"
	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/failsummary"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// setupFailureSummaries builds the failed deploy summarizer; nil without a master key,
// since provider keys can only be read through the secrets manager.
func setupFailureSummaries(db *store.DB, secretsManager *secrets.Manager, settings *runtimesettings.Service, brandName string, logger *slog.Logger) *failsummary.Service {
	if secretsManager == nil {
		return nil
	}
	read := func(ctx context.Context) failsummary.Settings {
		return failsummary.Settings{
			Enabled:  settings.Bool(ctx, runtimesettings.KeyDeployAIFailureSummary),
			Timeout:  settings.Duration(ctx, runtimesettings.KeyDeployAIFailureSummaryTimeout),
			MaxLines: settings.Int(ctx, runtimesettings.KeyDeployAIFailureSummaryMaxLines),
		}
	}
	return failsummary.New(db, ai.NewVault(db, secretsManager, logger), read, brandName, logger).
		WithUsage(db, ai.LimitsFromEnv().MonthlyTokenBudget)
}

// failureSummaryHook summarizes a failed deploy for its notification, from the log tail the dispatcher attached.
func failureSummaryHook(svc *failsummary.Service, logger *slog.Logger) alerting.FailureSummarizer {
	return func(ctx context.Context, ev alerting.DeployOutcome) string {
		res, err := svc.Summarize(ctx, failsummary.Input{
			DeployID: ev.AttemptID, AppName: ev.AppName, Error: ev.Error, Failed: !ev.Succeeded, LogLines: ev.LogLines,
		})
		if err != nil {
			logger.Warn("failsummary: summarize failed deploy", slog.String("deploy_id", ev.AttemptID), slog.String("error", err.Error()))
			return ""
		}
		return failsummary.NotificationLine(res.Summary)
	}
}
