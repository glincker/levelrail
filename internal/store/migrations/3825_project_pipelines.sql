-- Pipeline definitions kept at project level. A definition is YAML only;
-- running it means applying it to one app of the project.
CREATE TABLE project_pipelines (
    project_id TEXT NOT NULL,
    name       TEXT NOT NULL,
    yaml       TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (project_id, name)
);
