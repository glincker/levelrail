-- Named, ordered folders of apps and databases inside one project, shared by everyone on it.
CREATE TABLE project_groups (
    id         TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name       TEXT NOT NULL COLLATE NOCASE,
    position   INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    -- NOCASE makes the name unique per project whatever its case.
    UNIQUE (project_id, name),
    -- Target of the member foreign key below, so a member can only point at a group of its own project.
    UNIQUE (id, project_id)
);
CREATE INDEX idx_project_groups_project_position ON project_groups (project_id, position);

-- The primary key keeps a resource in at most one folder per project.
CREATE TABLE project_group_members (
    group_id      TEXT NOT NULL,
    project_id    TEXT NOT NULL,
    resource_kind TEXT NOT NULL CHECK (resource_kind IN ('app', 'database')),
    resource_name TEXT NOT NULL,
    position      INTEGER NOT NULL,
    PRIMARY KEY (project_id, resource_kind, resource_name),
    FOREIGN KEY (group_id, project_id) REFERENCES project_groups (id, project_id) ON DELETE CASCADE
);
CREATE INDEX idx_project_group_members_group_position ON project_group_members (group_id, position);
