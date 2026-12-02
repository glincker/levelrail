-- One running grant per user: end any older duplicates, then enforce it.
UPDATE role_grants SET ended_at = created_at, end_reason = 'superseded'
WHERE ended_at IS NULL AND EXISTS (
    SELECT 1 FROM role_grants n WHERE n.user_id = role_grants.user_id AND n.ended_at IS NULL
      AND (n.created_at > role_grants.created_at OR (n.created_at = role_grants.created_at AND n.id > role_grants.id)));
DROP INDEX IF EXISTS role_grants_active;
CREATE UNIQUE INDEX role_grants_one_active ON role_grants(user_id) WHERE ended_at IS NULL;
