-- Adds storage for monthly transfer allowance per server and its daily usage.
CREATE TABLE node_transfer_plans (
    node_id      TEXT PRIMARY KEY,
    allowance_gb INTEGER NOT NULL,
    billing_day  INTEGER NOT NULL,
    direction    TEXT NOT NULL
);

CREATE TABLE node_transfer_state (
    node_id TEXT PRIMARY KEY,
    since   TEXT NOT NULL,
    last_at TEXT NOT NULL,
    last_rx INTEGER NOT NULL,
    last_tx INTEGER NOT NULL
);

CREATE TABLE node_transfer_days (
    node_id  TEXT NOT NULL,
    day      TEXT NOT NULL,
    rx_bytes INTEGER NOT NULL,
    tx_bytes INTEGER NOT NULL,
    PRIMARY KEY (node_id, day)
);
