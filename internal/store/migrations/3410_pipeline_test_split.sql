-- One shard plan per run and job, shared by the shards of a parallel job.
CREATE TABLE pipeline_test_splits (
    run_id     TEXT NOT NULL REFERENCES pipeline_runs(id) ON DELETE CASCADE,
    split_key  TEXT NOT NULL,
    plan_json  TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (run_id, split_key)
);
