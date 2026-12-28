-- Build arguments and build secret names of a connected repository. Secret values live in the secrets store.
CREATE TABLE git_source_build_inputs (
    service_name TEXT PRIMARY KEY REFERENCES service_git_sources(service_name) ON DELETE CASCADE,
    args         TEXT NOT NULL DEFAULT '{}',
    secrets      TEXT NOT NULL DEFAULT '[]'
);
