-- Stacks shown as apps but run by another tool. Only this record belongs to the control plane, never the containers.
CREATE TABLE external_apps (
    name            TEXT PRIMARY KEY,
    compose_project TEXT NOT NULL DEFAULT '',
    container_name  TEXT NOT NULL DEFAULT '',
    project_id      TEXT REFERENCES projects(id) ON DELETE SET NULL,
    record          TEXT NOT NULL,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL,
    CHECK (compose_project != '' OR container_name != '')
);
CREATE INDEX idx_external_apps_project_id ON external_apps (project_id);

-- Stacks recorded in place before this table existed were kept as notes.
INSERT INTO external_apps (name, compose_project, container_name, record, created_at, updated_at)
SELECT name, project, CASE WHEN project = '' THEN container ELSE '' END, notes, updated_at, updated_at
FROM (
    SELECT name, notes, updated_at,
           COALESCE(json_extract(notes, '$.containers[0].compose_project'), '') AS project,
           LTRIM(COALESCE(json_extract(notes, '$.containers[0].name'), ''), '/') AS container
    FROM resource_notes
    WHERE kind = 'adopted' AND json_valid(notes)
)
WHERE project != '' OR container != '';
DELETE FROM resource_notes WHERE kind = 'adopted';
