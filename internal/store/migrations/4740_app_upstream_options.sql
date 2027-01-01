-- How the ingress talks to one app's replicas: protocol and a per replica cap on requests in flight.
CREATE TABLE app_upstream_options (
    app_name      TEXT PRIMARY KEY REFERENCES desired_services(name) ON DELETE CASCADE,
    protocol      TEXT NOT NULL DEFAULT '' CHECK (protocol IN ('', 'h2c')),
    max_in_flight INTEGER NOT NULL DEFAULT 0 CHECK (max_in_flight >= 0),
    updated_at    TEXT NOT NULL
);
