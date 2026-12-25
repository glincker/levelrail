-- Post-backup hooks that still have to run: written before the pre-hook and removed once the
-- post-hook ran, so a restart or a replaced container never leaves an app with writes frozen.
CREATE TABLE backup_owed_post_hooks (
    service_name TEXT NOT NULL,
    volume_name  TEXT NOT NULL,
    post_hook    TEXT NOT NULL,
    attempts     INTEGER NOT NULL DEFAULT 0,
    owed_at      TEXT NOT NULL,
    PRIMARY KEY (service_name, volume_name, post_hook)
);

-- The post-hook a volume backup was taken with, run again after that backup is restored.
-- NULL is a backup older than this column.
ALTER TABLE backup_history ADD COLUMN post_hook TEXT;
