package runtimesettings

import "context"

// KeyExplorerSuperuserReads must match the dbviewer.SuperuserReads* values.
const KeyExplorerSuperuserReads = "explorer.external_superuser_reads"

func init() {
	Register(Definition{
		Key: KeyExplorerSuperuserReads, Category: CategorySecurity, Kind: KindString, Default: "warn",
		Apply: ApplyLive, Risk: RiskWeakensSecurity,
		StrengthOrder: []string{"warn", "refuse"},
		CheckValue:    oneOfCheck("warn", "refuse"),
		Title:         "Database explorer: privileged reads",
		Description:   "What an explorer read does when it can only run with full rights: an external Postgres login that is a superuser or has server file rights, or a managed Postgres where the read-only explorer role could not be created. warn runs the read behind the SQL guard and shows a warning, refuse blocks it.",
	})
}

// ExplorerSuperuserReads returns the live mode; a nil service serves the default.
func (s *Service) ExplorerSuperuserReads(ctx context.Context) string {
	if s == nil {
		return "warn"
	}
	return s.String(ctx, KeyExplorerSuperuserReads)
}
