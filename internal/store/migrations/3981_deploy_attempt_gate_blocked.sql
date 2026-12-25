-- Set while a build, supply chain or secret scan gate has not passed this
-- attempt, so a debug copy never starts an image a gate refused.
ALTER TABLE deploy_attempts ADD COLUMN gate_blocked INTEGER NOT NULL DEFAULT 0;
UPDATE deploy_attempts SET gate_blocked = 1
WHERE status = 'failed' AND (error LIKE '%supply chain gate blocked this release: %'
    OR error LIKE '%secret scan blocked this release: %' OR error LIKE '%build record: %'
    OR error LIKE '%store: image not allowed for this app%');
