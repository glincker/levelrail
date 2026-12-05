-- Why a run is a rerun of an earlier one, shown on the run page.
ALTER TABLE pipeline_runs ADD COLUMN rerun_note TEXT NOT NULL DEFAULT '';
