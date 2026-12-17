-- Marks login links made on the server host; minted_by still names the admin whose authority they carry.
ALTER TABLE login_links ADD COLUMN minted_on_host INTEGER NOT NULL DEFAULT 0;
ALTER TABLE login_links ADD COLUMN host_os_user TEXT NOT NULL DEFAULT '';
