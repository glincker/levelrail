-- Who owns a pipeline: an app, a project or the instance. Project and instance
-- rows keep a reserved owner key in app_name so names stay unique per owner.
ALTER TABLE pipelines ADD COLUMN scope TEXT NOT NULL DEFAULT 'app';
ALTER TABLE pipelines ADD COLUMN project_id TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_pipelines_scope ON pipelines (scope, project_id);
