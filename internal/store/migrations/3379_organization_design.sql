-- Organization design: a banner and an accent picked from fixed presets, so there is no upload surface.
ALTER TABLE organizations ADD COLUMN banner TEXT NOT NULL DEFAULT 'default';
ALTER TABLE organizations ADD COLUMN accent TEXT NOT NULL DEFAULT 'blue';
