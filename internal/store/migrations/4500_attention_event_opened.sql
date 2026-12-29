-- When event webhooks were told a warning opened; cleared is sent only if this is set.
ALTER TABLE attention_episodes ADD COLUMN event_opened_at TEXT NOT NULL DEFAULT '';
-- Older rows were announced unless silenced at first sight, which a sent message rules out.
UPDATE attention_episodes SET event_opened_at = opened_at WHERE silenced = 0 OR notified_at <> '';
