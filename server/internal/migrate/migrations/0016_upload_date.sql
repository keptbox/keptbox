-- The date a file should keep, when the client knows a better one than now:
-- a file coming out of the vault goes back to its own date.
ALTER TABLE upload_sessions ADD COLUMN mtime INTEGER;
