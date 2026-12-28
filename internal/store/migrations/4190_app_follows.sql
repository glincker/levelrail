-- One row per account and followed app; a follower gets browser pushes for its deploys.
CREATE TABLE app_follows (
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    app_name   TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (user_id, app_name)
);

CREATE INDEX app_follows_app ON app_follows (app_name);
