-- Projects an invite lands the new member on, comma separated project ids in the order the inviter chose; empty means the whole team.
ALTER TABLE team_invites ADD COLUMN project_ids TEXT NOT NULL DEFAULT '';
