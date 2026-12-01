-- Uploaded organization banner and user profile photo. Bytes live in their own tables so
-- listing organizations or users never reads image data; the sha on organizations is the cache key.
ALTER TABLE organizations ADD COLUMN banner_sha TEXT NOT NULL DEFAULT '';

CREATE TABLE organization_banners (
    org_id     TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    mime       TEXT NOT NULL,
    bytes      BLOB NOT NULL,
    sha        TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE user_avatars (
    user_id    TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    mime       TEXT NOT NULL,
    bytes      BLOB NOT NULL,
    sha        TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
