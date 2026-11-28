-- Separate replay counter for the advisory and critical tiers, so a feed that
-- only the low tier key signed can never move it.
ALTER TABLE announcement_feed_state ADD COLUMN security_sequence INTEGER NOT NULL DEFAULT 0;
UPDATE announcement_feed_state SET security_sequence = last_sequence WHERE id = 1;
