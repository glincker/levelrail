-- Per-project image signature policy. An empty mode follows the global default; keys are PEM public keys as a JSON array.
CREATE TABLE project_image_signing (
    project_id TEXT NOT NULL PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    mode       TEXT NOT NULL DEFAULT '',
    keys_json  TEXT NOT NULL DEFAULT '[]',
    updated_at TEXT NOT NULL
);
