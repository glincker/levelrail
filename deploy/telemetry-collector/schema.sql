CREATE TABLE IF NOT EXISTS instances (
  instance_id    TEXT PRIMARY KEY,
  last_event     TEXT NOT NULL,
  version        TEXT NOT NULL,
  os             TEXT NOT NULL,
  arch           TEXT NOT NULL,
  install_method TEXT NOT NULL,
  first_seen     TEXT NOT NULL,
  last_seen      TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS instances_first_seen ON instances (first_seen);
CREATE INDEX IF NOT EXISTS instances_last_seen ON instances (last_seen);
