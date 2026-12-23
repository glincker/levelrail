-- Per user Canvas card positions for one project and view; each row is the user's own UI state.
CREATE TABLE canvas_layouts (
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    view       TEXT NOT NULL,
    -- JSON object of node id to {x, y}.
    positions  TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (user_id, project_id, view)
);
CREATE INDEX idx_canvas_layouts_project ON canvas_layouts (project_id);
