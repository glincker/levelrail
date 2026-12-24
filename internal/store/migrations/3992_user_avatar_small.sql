-- The list-size copy of a profile photo. NULL on photos stored before this column, which serve the large one.
ALTER TABLE user_avatars ADD COLUMN small BLOB;
