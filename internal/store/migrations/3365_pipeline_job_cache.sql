-- Step cache outcome of a pipeline job as JSON; empty means the job used no step cache.
ALTER TABLE pipeline_jobs ADD COLUMN cache_json TEXT NOT NULL DEFAULT '';
