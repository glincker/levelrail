-- Saved templates belong to the team of the project they were saved from. NULL means the default
-- (instance) team, the same fallback internal/store/team_ownership.go uses (COALESCE to DefaultTeamID),
-- so old rows stay visible to instance members only and hidden from other teams.
ALTER TABLE custom_templates ADD COLUMN team_id TEXT;
ALTER TABLE custom_templates ADD COLUMN source_project_id TEXT;
CREATE INDEX idx_custom_templates_team ON custom_templates (team_id);
-- Old rows are backfilled once from Go (custom_template_backfill.go) right after this runs, because
-- the source lookup needs the apps table, which migration tests apply last.
