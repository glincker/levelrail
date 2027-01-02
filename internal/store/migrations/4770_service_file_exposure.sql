-- What a compose file itself asked for at the last save, the base a redeploy diffs against.
ALTER TABLE desired_services ADD COLUMN file_exposure TEXT;
