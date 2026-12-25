-- One image for several CPU types. platforms is a JSON array of os/arch values, empty for a single-type build.
ALTER TABLE app_build_settings ADD COLUMN platforms TEXT NOT NULL DEFAULT '[]';

-- What each multi-platform image tag holds: parts is a JSON object of os/arch to manifest digest.
CREATE TABLE image_parts (
	tag           TEXT PRIMARY KEY,
	app_name      TEXT NOT NULL,
	ref           TEXT NOT NULL,
	digest        TEXT NOT NULL,
	main_platform TEXT NOT NULL,
	parts         TEXT NOT NULL,
	created_at    TEXT NOT NULL
);
CREATE INDEX idx_image_parts_app ON image_parts (app_name);
