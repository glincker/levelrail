-- A team invite made by an ownerless token records that token, so acceptance can check it.
ALTER TABLE team_invites ADD COLUMN issuer_token_id TEXT NOT NULL DEFAULT '';

-- Pending invites with no recorded sender cannot be checked, so they are closed once.
UPDATE invites SET revoked_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE created_by IS NULL AND accepted_at IS NULL AND revoked_at IS NULL;

UPDATE team_invites SET revoked_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE created_by = '' AND accepted_at IS NULL AND revoked_at IS NULL;
