-- What was last seen of each image an app depends on: its serving image and its rollback pins.
CREATE TABLE image_integrity (
    app              TEXT NOT NULL,
    node_id          TEXT NOT NULL DEFAULT '',
    ref              TEXT NOT NULL,
    image_id         TEXT NOT NULL DEFAULT '',
    deploy_id        TEXT NOT NULL DEFAULT '',
    state            TEXT NOT NULL,
    first_missing_at INTEGER NOT NULL DEFAULT 0,
    notified_at      INTEGER NOT NULL DEFAULT 0,
    checked_at       INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (app, node_id, ref)
);

CREATE TRIGGER image_integrity_cleanup AFTER DELETE ON desired_services
BEGIN
    DELETE FROM image_integrity WHERE app = OLD.name;
END;
