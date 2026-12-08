-- The last release of each app that passed the stability gate, so a wake of it can skip the window.
CREATE TABLE app_proven_releases (
    service_name TEXT PRIMARY KEY,
    fingerprint TEXT NOT NULL,
    proven_at TEXT NOT NULL
);
