-- Records how isolated a pipeline run is, so reruns and later steps keep the restriction.
ALTER TABLE pipeline_runs ADD COLUMN isolation TEXT NOT NULL DEFAULT '';
-- Earlier pull request runs did not record their source, so they get the strictest level.
UPDATE pipeline_runs SET isolation = 'fork' WHERE trigger_kind = 'pull_request';
