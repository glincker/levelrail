-- Who vouched for privileged pipeline steps, and a job's main phase result while finally runs.
ALTER TABLE pipelines ADD COLUMN grant_type TEXT NOT NULL DEFAULT '';
ALTER TABLE pipelines ADD COLUMN grant_id TEXT NOT NULL DEFAULT '';
ALTER TABLE pipelines ADD COLUMN grant_pins TEXT NOT NULL DEFAULT '';
ALTER TABLE pipeline_jobs ADD COLUMN main_status TEXT NOT NULL DEFAULT '';
ALTER TABLE pipeline_jobs ADD COLUMN main_reason TEXT NOT NULL DEFAULT '';
