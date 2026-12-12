-- Coverage summary of a pipeline job, as JSON counts; empty when the job declared no coverage report.
ALTER TABLE pipeline_test_reports ADD COLUMN coverage_json TEXT NOT NULL DEFAULT '';
