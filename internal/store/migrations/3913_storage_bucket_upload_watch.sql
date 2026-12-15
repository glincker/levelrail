-- Presigned uploads bypass the control plane, so each issued PUT URL is watched until it expires to raise the object created event.
CREATE TABLE storage_bucket_upload_watch (
    id                 TEXT PRIMARY KEY,
    bucket_id          TEXT NOT NULL,
    object_key         TEXT NOT NULL,
    issued_at          INTEGER NOT NULL,
    expires_at         INTEGER NOT NULL,
    last_checked_at    INTEGER NOT NULL DEFAULT 0,
    last_seen_modified TEXT,
    last_seen_etag     TEXT,
    UNIQUE (bucket_id, object_key)
);
CREATE INDEX storage_bucket_upload_watch_expires ON storage_bucket_upload_watch (expires_at);
CREATE INDEX storage_bucket_upload_watch_bucket ON storage_bucket_upload_watch (bucket_id, expires_at);
CREATE INDEX storage_bucket_upload_watch_queue ON storage_bucket_upload_watch (last_checked_at, expires_at);
