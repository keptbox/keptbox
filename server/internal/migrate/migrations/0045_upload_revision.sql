-- A resumed upload must still replace the same file at the same revision.
ALTER TABLE upload_sessions ADD COLUMN replaces TEXT;
ALTER TABLE upload_sessions ADD COLUMN replaces_rev INTEGER;
