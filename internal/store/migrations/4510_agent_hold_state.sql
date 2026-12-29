-- A held agent action is released only while the app still matches what was held.
ALTER TABLE deploy_approvals ADD COLUMN held_state TEXT NOT NULL DEFAULT '';
