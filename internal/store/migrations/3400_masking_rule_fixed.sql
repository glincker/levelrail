-- Masking rules gain the fixed value transform; SQLite needs a table rebuild to widen the CHECK.
CREATE TABLE database_masking_rules_new (
    id            TEXT PRIMARY KEY,
    ruleset_id    TEXT NOT NULL REFERENCES database_masking_rulesets(id) ON DELETE CASCADE,
    target        TEXT NOT NULL CHECK (target != ''),
    kind          TEXT NOT NULL CHECK (kind IN ('null', 'hash', 'partial', 'fake', 'keep', 'fixed')),
    params        TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(params)),
    deterministic INTEGER NOT NULL DEFAULT 0 CHECK (deterministic IN (0, 1)),
    salt_ref      TEXT NOT NULL DEFAULT '',
    position      INTEGER NOT NULL DEFAULT 0,
    CHECK (deterministic = 0 OR kind NOT IN ('hash', 'fake') OR salt_ref != '')
);

INSERT INTO database_masking_rules_new SELECT id, ruleset_id, target, kind, params, deterministic, salt_ref, position FROM database_masking_rules;
DROP TABLE database_masking_rules;
ALTER TABLE database_masking_rules_new RENAME TO database_masking_rules;
CREATE INDEX idx_database_masking_rules_ruleset ON database_masking_rules(ruleset_id, position);
