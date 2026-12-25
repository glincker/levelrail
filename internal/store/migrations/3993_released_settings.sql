-- The settings each service's live release really runs with. sealed holds every value under the app's own data key.
-- release_key and restart_nonce tie the row to one release: a deploy or a restart changes them, a start or a crash does not.
-- A candidate row belongs to a container that is not proven ready yet. It becomes the live row then and is never used before.
-- volumes names the mounted volumes in the clear, so cleanup sees them even when sealed cannot be opened.
CREATE TABLE released_settings (
    service_name  TEXT NOT NULL,
    state         TEXT NOT NULL CHECK (state IN ('live', 'candidate')),
    release       TEXT NOT NULL,
    release_key   TEXT NOT NULL,
    restart_nonce TEXT NOT NULL DEFAULT '',
    image         TEXT NOT NULL,
    port          INTEGER NOT NULL DEFAULT 0,
    volumes       TEXT NOT NULL DEFAULT '[]',
    env_hashes    TEXT NOT NULL DEFAULT '{}',
    fields        TEXT NOT NULL DEFAULT '{}',
    settings_hash TEXT NOT NULL,
    sealed        BLOB NOT NULL,
    superseded    INTEGER NOT NULL DEFAULT 0,
    released_at   TEXT NOT NULL,
    PRIMARY KEY (service_name, state)
);
