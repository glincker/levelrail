-- Extra status pages served at /public/status/p/<slug>. The row in status_page_settings stays the default page.
CREATE TABLE status_pages (
    id              TEXT PRIMARY KEY,
    slug            TEXT NOT NULL UNIQUE,
    enabled         INTEGER NOT NULL DEFAULT 0,
    title           TEXT NOT NULL DEFAULT '',
    description     TEXT NOT NULL DEFAULT '',
    accent          TEXT NOT NULL DEFAULT '',
    logo_url        TEXT NOT NULL DEFAULT '',
    about           TEXT NOT NULL DEFAULT '',
    website         TEXT NOT NULL DEFAULT '',
    noindex         INTEGER NOT NULL DEFAULT 0,
    show_powered_by INTEGER NOT NULL DEFAULT 1,
    password_hash   TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);
-- A component with a row here is shown only on that page. No foreign key: the row outlives a
-- deleted component so its past incidents never move to the default page.
CREATE TABLE status_page_components (
    component_id TEXT PRIMARY KEY,
    page_id      TEXT NOT NULL
);
