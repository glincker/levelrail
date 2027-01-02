-- Recent incoming deploy hook calls. No headers, bodies, tokens, signatures or source addresses.
CREATE TABLE build_hook_requests (
    id           TEXT PRIMARY KEY,
    hook_id      TEXT NOT NULL,
    service_name TEXT NOT NULL,
    received_at  TEXT NOT NULL,
    outcome      TEXT NOT NULL,
    reason       TEXT NOT NULL DEFAULT '',
    result       TEXT NOT NULL DEFAULT '',
    ref          TEXT NOT NULL DEFAULT '',
    sha          TEXT NOT NULL DEFAULT '',
    replay_of    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX build_hook_requests_hook ON build_hook_requests (hook_id, received_at);
CREATE INDEX build_hook_requests_service ON build_hook_requests (service_name);
