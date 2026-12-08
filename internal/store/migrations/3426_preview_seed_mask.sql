-- A preview seed can require masking: the profile names which masking rules apply, empty keeps the older behavior.
ALTER TABLE preview_app_settings ADD COLUMN seed_mask_profile TEXT NOT NULL DEFAULT '';
